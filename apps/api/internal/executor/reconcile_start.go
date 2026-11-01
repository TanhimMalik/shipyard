package executor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containerd/errdefs"
	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/health"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
)

func (w *Worker) startRecovery(ctx context.Context, app deployments.ManagedApp, recovery deployments.Recovery) error {
	spec, err := recoverySpec(app, recovery)
	if err != nil {
		return err
	}
	if recovery.Status != deployments.RecoveryStarting {
		return errors.New("new recovery is not in its startup stage")
	}
	created, err := w.runtime.Create(ctx, spec)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, runtime.ErrInvalidInput) && !errors.Is(err, runtime.ErrUnsupportedImage) &&
			!errors.Is(err, runtime.ErrUnsupportedEngine) && !errdefs.IsInvalidArgument(err) && !errdefs.IsNotFound(err) {
			return fmt.Errorf("recovery container creation outcome is uncertain: %w", err)
		}
		return w.abortRecovery(ctx, app, recovery, "Recovery container creation failed.")
	}
	if err := w.recordRecovery(ctx, recovery, &created); err != nil {
		return err
	}
	spec.ContainerID = created.ID
	started, err := w.runtime.Start(ctx, spec)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.abortRecovery(ctx, app, recovery, "Recovery container startup failed.")
	}
	if err := w.recordRecovery(ctx, recovery, &started); err != nil {
		return err
	}
	if !readyCandidate(started, spec, started.HostPort) || started.HostPort == 0 {
		return w.abortRecovery(ctx, app, recovery, "Recovered application did not stay running.")
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	recovery, err = w.maintenance.BeginRecoveryHealthCheck(writeCtx, recovery)
	cancel()
	if err != nil {
		return fmt.Errorf("begin recovered instance readiness: %w", err)
	}
	port := started.HostPort
	result, probeErr := w.readiness.Wait(ctx, health.Target{HostPort: port, Path: app.Deployment.HealthPath})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if probeErr != nil && !errors.Is(probeErr, health.ErrNotReady) {
		return fmt.Errorf("recovered readiness outcome is uncertain: %w", probeErr)
	}
	after, err := w.inspectReadiness(ctx, spec)
	if err != nil && !errors.Is(err, runtime.ErrNotFound) {
		return err
	}
	if err == nil {
		if err := w.recordRecovery(ctx, recovery, &after); err != nil {
			return err
		}
	} else if err := w.recordRecovery(ctx, recovery, nil); err != nil {
		return err
	}
	passed := probeErr == nil && err == nil && readyCandidate(after, spec, port)
	if result.Attempts > 0 {
		writeCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
		recovery, err = w.maintenance.RecordRecoveryReadiness(writeCtx, recovery, deployments.ReadinessObservation{
			ContainerID: spec.ContainerID, HostPort: port, Passed: passed, Attempts: result.Attempts,
			StatusCode: result.StatusCode, CheckedAt: result.CheckedAt,
		})
		cancel()
		if err != nil {
			return fmt.Errorf("record recovered readiness: %w", err)
		}
	} else if probeErr == nil {
		return errors.New("recovered readiness success has no HTTP observation")
	}
	if !passed {
		return w.abortRecovery(ctx, app, recovery, "Recovered application did not pass readiness checks.")
	}
	target := routing.Binding{ProjectID: recovery.ProjectID, DeploymentID: recovery.DeploymentID,
		InstanceID: recovery.InstanceID, ContainerID: spec.ContainerID, HostPort: port}
	previous := routing.Binding(recovery.Previous)
	current, err := w.readRoute(ctx, recovery.ProjectID)
	if err != nil {
		return err
	}
	if current == nil || *current != previous {
		return errors.New("active route changed before recovery publication")
	}
	writeCtx, cancel = context.WithTimeout(ctx, 3*time.Second)
	recovery, err = w.maintenance.BeginRecoveryActivation(writeCtx, recovery, target.ContainerID, target.HostPort)
	cancel()
	if err != nil {
		return fmt.Errorf("save recovery route activation: %w", err)
	}
	if recovery.Target == nil || routing.Binding(*recovery.Target) != target || recovery.Previous != app.Active {
		return errors.New("saved recovery activation changed its verified binding")
	}
	operationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = w.routes.Put(operationCtx, target, &previous)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return w.abortRecovery(ctx, app, recovery, "Recovered application route publication failed.")
	}
	return w.finishRecovery(ctx, app, recovery)
}

func (w *Worker) finishRecovery(ctx context.Context, app deployments.ManagedApp, recovery deployments.Recovery) error {
	spec, err := recoverySpec(app, recovery)
	if err != nil {
		return err
	}
	if recovery.Status != deployments.RecoveryActivating || recovery.Target == nil || recovery.ReadinessPassed == nil || !*recovery.ReadinessPassed {
		return errors.New("recovery has no persisted activation target")
	}
	if _, err := w.recoveryInstance(ctx, recovery); err != nil {
		return err
	}
	target := routing.Binding(*recovery.Target)
	spec.ContainerID = target.ContainerID
	if err := w.verifier.Ready(ctx, target, app.Deployment.HealthPath); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, routing.ErrNotObserved) {
			return fmt.Errorf("recovery proxy outcome is uncertain: %w", err)
		}
		return w.abortRecovery(ctx, app, recovery, "Recovered application route did not become ready.")
	}
	after, err := w.inspectReadiness(ctx, spec)
	if err != nil && !errors.Is(err, runtime.ErrNotFound) {
		return err
	}
	if err == nil {
		if err := w.recordRecovery(ctx, recovery, &after); err != nil {
			return err
		}
	} else if err := w.recordRecovery(ctx, recovery, nil); err != nil {
		return err
	}
	if err != nil || !readyCandidate(after, spec, target.HostPort) {
		return w.abortRecovery(ctx, app, recovery, "Application changed during recovery activation.")
	}
	current, err := w.readRoute(ctx, recovery.ProjectID)
	if err != nil {
		return err
	}
	if current == nil || *current != target {
		return errors.New("recovered route changed after verification")
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := w.maintenance.ConfirmRecovery(writeCtx, recovery, deployments.RouteBinding(target)); err != nil {
		// A lost response can conceal confirmation. Do not restore the old route.
		return fmt.Errorf("recovery confirmation outcome is uncertain: %w", err)
	}
	return nil
}

func recoverySpec(app deployments.ManagedApp, recovery deployments.Recovery) (runtime.Spec, error) {
	if _, err := managedSpec(app); err != nil {
		return runtime.Spec{}, err
	}
	if recovery.ProjectID != app.Desired.ProjectID || recovery.DeploymentID != app.Desired.DeploymentID ||
		recovery.Generation != app.Desired.Generation || recovery.Previous != app.Active || recovery.InstanceID == app.Active.InstanceID ||
		recovery.ID == "" || recovery.InstanceID == "" || recovery.Token == "" {
		return runtime.Spec{}, errors.New("recovery has inconsistent desired identities")
	}
	if recovery.Target != nil {
		target := *recovery.Target
		if target.ProjectID != recovery.ProjectID || target.DeploymentID != recovery.DeploymentID || target.InstanceID != recovery.InstanceID {
			return runtime.Spec{}, errors.New("recovery target changed its candidate identity")
		}
		if _, err := routing.Marker(routing.Binding(target)); err != nil {
			return runtime.Spec{}, err
		}
	}
	return instanceSpec(app.Deployment, recovery.InstanceID, "")
}

func (w *Worker) recordRecovery(ctx context.Context, recovery deployments.Recovery, observed *runtime.Instance) error {
	var observation *deployments.Observation
	if observed != nil {
		observation = runtimeObservation(*observed)
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := w.maintenance.RecordRecoveryInstance(writeCtx, recovery, observation); err != nil {
		return fmt.Errorf("record recovered instance observation: %w", err)
	}
	return nil
}
