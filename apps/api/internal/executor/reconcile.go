package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
)

type maintenanceStore interface {
	ListManagedApps(context.Context) ([]deployments.ManagedApp, error)
	GetManagedApp(context.Context, string) (deployments.ManagedApp, error)
	BeginRecovery(context.Context, deployments.ManagedApp) (deployments.Recovery, error)
	NextRecovery(context.Context) (deployments.Recovery, error)
	TakeRecovery(context.Context, deployments.Recovery) (deployments.Recovery, error)
	GetRecovery(context.Context, string) (deployments.Recovery, error)
	RecordManagedInstance(context.Context, deployments.ManagedApp, *deployments.Observation) (deployments.RuntimeInstance, error)
	RecordRecoveryInstance(context.Context, deployments.Recovery, *deployments.Observation) (deployments.RuntimeInstance, error)
	BeginRecoveryHealthCheck(context.Context, deployments.Recovery) (deployments.Recovery, error)
	RecordRecoveryReadiness(context.Context, deployments.Recovery, deployments.ReadinessObservation) (deployments.Recovery, error)
	BeginRecoveryActivation(context.Context, deployments.Recovery, string, int) (deployments.Recovery, error)
	ConfirmRecovery(context.Context, deployments.Recovery, deployments.RouteBinding) (deployments.Recovery, error)
	AbortRecovery(context.Context, deployments.Recovery, deployments.RouteBinding, string) (deployments.Recovery, error)
	ListRetirements(context.Context) ([]deployments.Retirement, error)
	RecordRetirementInstance(context.Context, deployments.Retirement, *deployments.Observation) (deployments.RuntimeInstance, error)
}

// Maintenance shares the serial worker and its lease. A build can delay a pass;
// there is no second coordinator racing a deployment against crash recovery.
func (w *Worker) maintain(ctx context.Context) error {
	if w.maintenance == nil {
		return nil
	}
	if err := w.recoverInstances(ctx); err != nil {
		return err
	}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	apps, err := w.maintenance.ListManagedApps(readCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("list desired applications: %w", err)
	}
	for _, app := range apps {
		attemptCtx, stop := context.WithTimeout(ctx, 2*time.Minute)
		err := w.routes.WithActivation(attemptCtx, func(owned context.Context) error {
			return w.reconcileApp(owned, app.Desired.ProjectID)
		})
		stop()
		if err != nil {
			return err
		}
	}
	return w.retireInstances(ctx)
}

func (w *Worker) reconcileApp(ctx context.Context, projectID string) error {
	app, err := w.managedApp(ctx, projectID)
	if err != nil {
		return err
	}
	if !app.Desired.Running {
		return nil
	}
	spec, err := managedSpec(app)
	if err != nil {
		return err
	}
	current, err := w.readRoute(ctx, projectID)
	if err != nil {
		return err
	}
	active := routing.Binding(app.Active)
	if current != nil && *current != active {
		return errors.New("desired application has an unexpected published route")
	}
	observed, err := w.inspectReadiness(ctx, spec)
	if err != nil && !errors.Is(err, runtime.ErrNotFound) {
		return err
	}
	var observation *deployments.Observation
	if err == nil {
		observation = runtimeObservation(observed)
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	_, err = w.maintenance.RecordManagedInstance(writeCtx, app, observation)
	cancel()
	if err != nil {
		return fmt.Errorf("record desired application observation: %w", err)
	}
	if current == nil {
		operationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := w.routes.Put(operationCtx, active, nil)
		cancel()
		if err != nil {
			return fmt.Errorf("restore saved active route: %w", err)
		}
		if err := w.verifier.Restored(ctx, projectID, &active); err != nil {
			return fmt.Errorf("saved active route restoration is uncertain: %w", err)
		}
	}
	if observation != nil && readyCandidate(observed, spec, active.HostPort) {
		return nil
	}
	writeCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	recovery, err := w.maintenance.BeginRecovery(writeCtx, app)
	cancel()
	if errors.Is(err, deployments.ErrInvalidTransition) {
		return nil // A queued deployment or a retry delay can postpone recovery.
	}
	if err != nil {
		return fmt.Errorf("save desired instance recovery: %w", err)
	}
	return w.startRecovery(ctx, app, recovery)
}

func (w *Worker) managedApp(ctx context.Context, projectID string) (deployments.ManagedApp, error) {
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	app, err := w.maintenance.GetManagedApp(readCtx, projectID)
	if err != nil {
		return deployments.ManagedApp{}, fmt.Errorf("read desired application: %w", err)
	}
	if app.Desired.ProjectID != projectID {
		return deployments.ManagedApp{}, errors.New("desired application changed project identity")
	}
	return app, nil
}

func managedSpec(app deployments.ManagedApp) (runtime.Spec, error) {
	d := app.Deployment
	if !app.Desired.Running || app.Desired.InstanceCount != 1 || app.Desired.Generation < 1 ||
		app.Desired.ProjectID != d.ProjectID || app.Desired.DeploymentID != d.ID || d.Status != deployments.StatusRunning ||
		app.Active.ProjectID != d.ProjectID || app.Active.DeploymentID != d.ID || app.Instance.ID != app.Active.InstanceID ||
		app.Instance.DeploymentID != d.ID || app.Instance.ContainerID == nil || *app.Instance.ContainerID != app.Active.ContainerID {
		return runtime.Spec{}, errors.New("desired application has inconsistent active identities")
	}
	if _, err := routing.Marker(routing.Binding(app.Active)); err != nil {
		return runtime.Spec{}, err
	}
	return instanceSpec(d, app.Instance.ID, app.Active.ContainerID)
}

func instanceSpec(d deployments.Deployment, instanceID, containerID string) (runtime.Spec, error) {
	if d.CommitSHA == nil || d.ImageID == nil || d.ImageReference == nil || instanceID == "" ||
		*d.ImageReference != "shipyard/deployments:"+d.ID+"-"+strings.ReplaceAll(d.ID, "-", "") {
		return runtime.Spec{}, errors.New("managed instance has incomplete persisted build identity")
	}
	return runtime.Spec{ProjectID: d.ProjectID, DeploymentID: d.ID, InstanceID: instanceID,
		ContainerID: containerID, ImageID: *d.ImageID, CommitSHA: *d.CommitSHA, AppPort: d.AppPort}, nil
}

func runtimeObservation(observed runtime.Instance) *deployments.Observation {
	return &deployments.Observation{ContainerID: observed.ID, Status: observed.Status, Running: observed.Running,
		ExitCode: observed.ExitCode, OOMKilled: observed.OOMKilled, HostPort: observed.HostPort}
}
