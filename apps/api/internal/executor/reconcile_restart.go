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

func (w *Worker) recoverInstances(ctx context.Context) error {
	if w.maintenance == nil {
		return nil
	}
	for {
		readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		recovery, err := w.maintenance.NextRecovery(readCtx)
		cancel()
		if errors.Is(err, deployments.ErrNoRecovery) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read interrupted instance recovery: %w", err)
		}
		attemptCtx, stop := context.WithTimeout(ctx, activationTimeout)
		err = w.routes.WithActivation(attemptCtx, func(owned context.Context) error {
			takeCtx, cancel := context.WithTimeout(owned, 3*time.Second)
			taken, err := w.maintenance.TakeRecovery(takeCtx, recovery)
			cancel()
			if errors.Is(err, deployments.ErrInvalidTransition) {
				readCtx, cancel := context.WithTimeout(owned, 3*time.Second)
				current, readErr := w.maintenance.GetRecovery(readCtx, recovery.ID)
				cancel()
				if readErr != nil {
					return fmt.Errorf("reread conflicting instance recovery: %w", readErr)
				}
				if current.ID != recovery.ID || current.Status == recovery.Status && current.Token == recovery.Token {
					return errors.New("interrupted instance recovery has inconsistent desired state")
				}
				return nil
			}
			if err != nil {
				return fmt.Errorf("take interrupted instance recovery: %w", err)
			}
			app, err := w.managedApp(owned, taken.ProjectID)
			if err != nil {
				return err
			}
			if _, err := recoverySpec(app, taken); err != nil {
				return err
			}
			if taken.Status == deployments.RecoveryStarting || taken.Status == deployments.RecoveryHealthChecking {
				return w.abortRecovery(owned, app, taken, "Instance recovery was interrupted before activation.")
			}
			if taken.Status != deployments.RecoveryActivating || taken.Target == nil {
				return errors.New("interrupted recovery has no activation target")
			}
			previous, target := routing.Binding(taken.Previous), routing.Binding(*taken.Target)
			current, err := w.readRoute(owned, taken.ProjectID)
			if err != nil {
				return err
			}
			if current == nil || *current == previous {
				return w.abortRecovery(owned, app, taken, "Instance recovery was interrupted before route activation completed.")
			}
			if *current != target {
				return errors.New("interrupted instance recovery has an unexpected published route")
			}
			operationCtx, cancel := context.WithTimeout(owned, 5*time.Second)
			err = w.routes.Put(operationCtx, target, &target)
			cancel()
			if err != nil {
				return fmt.Errorf("republish interrupted instance recovery: %w", err)
			}
			return w.finishRecovery(owned, app, taken)
		})
		stop()
		if err != nil {
			return err
		}
	}
}

func (w *Worker) abortRecovery(ctx context.Context, app deployments.ManagedApp, recovery deployments.Recovery, reason string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err := recoverySpec(app, recovery); err != nil {
		return err
	}
	previous := routing.Binding(recovery.Previous)
	current, err := w.readRoute(ctx, recovery.ProjectID)
	if err != nil {
		return err
	}
	if current != nil && *current != previous && (recovery.Target == nil || *current != routing.Binding(*recovery.Target)) {
		return errors.New("cannot restore an unexpected route during instance recovery")
	}
	operationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = w.routes.Put(operationCtx, previous, current)
	cancel()
	if err != nil {
		return fmt.Errorf("restore route after failed instance recovery: %w", err)
	}
	if err := w.verifier.Restored(ctx, recovery.ProjectID, &previous); err != nil {
		return fmt.Errorf("previous recovery route restoration is uncertain: %w", err)
	}
	current, err = w.readRoute(ctx, recovery.ProjectID)
	if err != nil {
		return err
	}
	if current == nil || *current != previous {
		return errors.New("previous recovery route changed after restoration")
	}
	if err := w.cleanRecovery(ctx, app, recovery); err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := w.maintenance.AbortRecovery(writeCtx, recovery, recovery.Previous, reason); err != nil {
		return fmt.Errorf("record aborted instance recovery: %w", err)
	}
	return nil
}

func (w *Worker) cleanRecovery(ctx context.Context, app deployments.ManagedApp, recovery deployments.Recovery) error {
	spec, err := recoverySpec(app, recovery)
	if err != nil {
		return err
	}
	instance, err := w.recoveryInstance(ctx, recovery)
	if err != nil {
		return err
	}
	if instance.ContainerID != nil {
		spec.ContainerID = *instance.ContainerID
	}
	found, err := w.inspectReadiness(ctx, spec)
	if errors.Is(err, runtime.ErrNotFound) {
		return w.recordRecovery(ctx, recovery, nil)
	}
	if err != nil {
		return err
	}
	spec.ContainerID = found.ID
	stopCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	stopped, err := w.runtime.Stop(stopCtx, spec)
	stop()
	if errors.Is(err, runtime.ErrNotFound) {
		return w.recordRecovery(ctx, recovery, nil)
	}
	if err != nil {
		return fmt.Errorf("stop failed recovery candidate: %w", err)
	}
	if stopped.Running {
		return errors.New("failed recovery candidate remained running after stop")
	}
	if err := w.recordRecovery(ctx, recovery, &stopped); err != nil {
		return err
	}
	removeCtx, remove := context.WithTimeout(ctx, 10*time.Second)
	err = w.runtime.Remove(removeCtx, spec)
	remove()
	if err != nil {
		return fmt.Errorf("remove failed recovery candidate: %w", err)
	}
	return w.recordRecovery(ctx, recovery, nil)
}

func (w *Worker) recoveryInstance(ctx context.Context, recovery deployments.Recovery) (deployments.RuntimeInstance, error) {
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	instance, err := w.store.GetInstance(readCtx, recovery.InstanceID)
	if err != nil {
		return deployments.RuntimeInstance{}, fmt.Errorf("read recovery instance identity: %w", err)
	}
	if instance.ID != recovery.InstanceID || instance.DeploymentID != recovery.DeploymentID ||
		recovery.Target != nil && (instance.ContainerID == nil || *instance.ContainerID != recovery.Target.ContainerID) {
		return deployments.RuntimeInstance{}, errors.New("recovery has an inconsistent pinned instance identity")
	}
	return instance, nil
}
