package executor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
)

func (w *Worker) retireInstances(ctx context.Context) error {
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	retirements, err := w.maintenance.ListRetirements(readCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("list retired instance candidates: %w", err)
	}
	for _, retirement := range retirements {
		attemptCtx, stop := context.WithTimeout(ctx, activationTimeout)
		err := w.routes.WithActivation(attemptCtx, func(owned context.Context) error {
			return w.retireInstance(owned, retirement)
		})
		stop()
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) retireInstance(ctx context.Context, retirement deployments.Retirement) error {
	app, err := w.managedApp(ctx, retirement.Active.ProjectID)
	if err != nil {
		return err
	}
	if app.Desired.Generation != retirement.Generation || app.Active != retirement.Active {
		return nil
	}
	activeSpec, err := managedSpec(app)
	if err != nil {
		return err
	}
	instance := retirement.Instance
	if instance.ID == app.Active.InstanceID || instance.DeploymentID != retirement.Deployment.ID ||
		retirement.Deployment.ProjectID != app.Desired.ProjectID || instance.ContainerID == nil ||
		*instance.ContainerID == app.Active.ContainerID || instance.RetireAfter == nil {
		return errors.New("retirement candidate has inconsistent or protected identities")
	}
	active := routing.Binding(app.Active)
	current, err := w.readRoute(ctx, active.ProjectID)
	if err != nil {
		return err
	}
	if current == nil || *current != active {
		return errors.New("cannot retire an instance before the active route is saved")
	}
	if err := w.verifier.Ready(ctx, active, app.Deployment.HealthPath); err != nil {
		if ctx.Err() == nil && errors.Is(err, routing.ErrNotObserved) {
			return nil
		}
		return fmt.Errorf("cannot verify active traffic before retirement: %w", err)
	}
	observed, err := w.inspectReadiness(ctx, activeSpec)
	if errors.Is(err, runtime.ErrNotFound) {
		return nil // The next pass restores this desired instance first.
	}
	if err != nil {
		return err
	}
	if !readyCandidate(observed, activeSpec, active.HostPort) {
		return nil
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	_, err = w.maintenance.RecordManagedInstance(writeCtx, app, runtimeObservation(observed))
	cancel()
	if err != nil {
		return fmt.Errorf("record active instance before retirement: %w", err)
	}
	current, err = w.readRoute(ctx, active.ProjectID)
	if err != nil {
		return err
	}
	if current == nil || *current != active {
		return errors.New("active route changed before instance retirement")
	}
	spec, err := instanceSpec(retirement.Deployment, instance.ID, *instance.ContainerID)
	if err != nil {
		return err
	}
	old, err := w.inspectReadiness(ctx, spec)
	if errors.Is(err, runtime.ErrNotFound) {
		return w.recordRetirement(ctx, retirement, nil)
	}
	if err != nil {
		return err
	}
	// This write rechecks the grace period using the database clock, current
	// desired binding, and protected references before Docker mutation.
	if err := w.recordRetirement(ctx, retirement, &old); err != nil {
		return err
	}
	stopCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	stopped, err := w.runtime.Stop(stopCtx, spec)
	stop()
	if errors.Is(err, runtime.ErrNotFound) {
		return w.recordRetirement(ctx, retirement, nil)
	}
	if err != nil {
		return fmt.Errorf("stop retired instance: %w", err)
	}
	if stopped.Running {
		return errors.New("retired instance remained running after stop")
	}
	if err := w.recordRetirement(ctx, retirement, &stopped); err != nil {
		return err
	}
	removeCtx, remove := context.WithTimeout(ctx, 10*time.Second)
	err = w.runtime.Remove(removeCtx, spec)
	remove()
	if err != nil {
		return fmt.Errorf("remove retired instance: %w", err)
	}
	return w.recordRetirement(ctx, retirement, nil)
}

func (w *Worker) recordRetirement(ctx context.Context, retirement deployments.Retirement, observed *runtime.Instance) error {
	var observation *deployments.Observation
	if observed != nil {
		observation = runtimeObservation(*observed)
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := w.maintenance.RecordRetirementInstance(writeCtx, retirement, observation); err != nil {
		return fmt.Errorf("record retired instance observation: %w", err)
	}
	return nil
}
