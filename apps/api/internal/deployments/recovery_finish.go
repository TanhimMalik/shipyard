package deployments

import (
	"context"
	"fmt"
)

// ConfirmRecovery records a freshly verified proxy switch. It changes current
// runtime identity without rewriting the deployment attempt or its activation.
func (s *PostgresStore) ConfirmRecovery(ctx context.Context, claim Recovery, target RouteBinding) (Recovery, error) {
	if !validRouteBinding(target) {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryActivating)
	if err != nil {
		return Recovery{}, err
	}
	if recovery.Target == nil || *recovery.Target != target {
		return Recovery{}, ErrInvalidTransition
	}
	if err := runningActivationTarget(ctx, tx, target); err != nil {
		return Recovery{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE active_routes SET instance_id = $2, container_id = $3, host_port = $4
		WHERE project_id = $1`, recovery.ProjectID, target.InstanceID, target.ContainerID, target.HostPort); err != nil {
		return Recovery{}, fmt.Errorf("save recovered route: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE runtime_instances SET retire_after = COALESCE(retire_after, now() + interval '5 seconds')
		WHERE id = $1 AND deployment_id = $2`, recovery.Previous.InstanceID, recovery.DeploymentID); err != nil {
		return Recovery{}, fmt.Errorf("schedule recovered previous instance: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE desired_apps SET retry_after = NULL, updated_at = now() WHERE project_id = $1`, recovery.ProjectID); err != nil {
		return Recovery{}, fmt.Errorf("clear recovery backoff: %w", err)
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts SET status = 'COMPLETE', claim_token = NULL,
		finished_at = now(), updated_at = now() WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovered route: %w", err)
	}
	return recovery, nil
}

// AbortRecovery requires verified restoration and candidate absence. Failed
// recovery preserves the desired release and delays another automatic attempt.
func (s *PostgresStore) AbortRecovery(ctx context.Context, claim Recovery, restored RouteBinding, reason string) (Recovery, error) {
	if !validRouteBinding(restored) || !validFailureReason(reason) {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryStarting, RecoveryHealthChecking, RecoveryActivating)
	if err != nil {
		return Recovery{}, err
	}
	if recovery.Previous != restored {
		return Recovery{}, ErrInvalidTransition
	}
	var absent bool
	if err := tx.QueryRow(ctx, `SELECT absent_at IS NOT NULL FROM runtime_instances WHERE id = $1 AND deployment_id = $2`,
		recovery.InstanceID, recovery.DeploymentID).Scan(&absent); err != nil {
		return Recovery{}, fmt.Errorf("check failed recovery cleanup: %w", err)
	}
	if !absent {
		return Recovery{}, ErrInvalidTransition
	}
	if _, err := tx.Exec(ctx, `UPDATE desired_apps SET retry_after = now() + interval '30 seconds', updated_at = now()
		WHERE project_id = $1`, recovery.ProjectID); err != nil {
		return Recovery{}, fmt.Errorf("save recovery backoff: %w", err)
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts SET status = 'FAILED', failure_reason = $2,
		claim_token = NULL, finished_at = now(), updated_at = now() WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID, reason))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery failure: %w", err)
	}
	return recovery, nil
}
