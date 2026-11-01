package deployments

import (
	"context"
	"fmt"
	"time"
)

// BeginRecovery requires a freshly observed stopped or absent current instance.
// The lease holder also holds the route coordinator while creating this intent.
func (s *PostgresStore) BeginRecovery(ctx context.Context, expected ManagedApp) (Recovery, error) {
	if !validManagedApp(expected) || !expected.Desired.Running {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	app, err := lockManagedApp(ctx, tx, expected)
	if err != nil {
		return Recovery{}, err
	}
	portDrift := app.Instance.Running != nil && *app.Instance.Running && app.Instance.ObservedStatus != nil &&
		*app.Instance.ObservedStatus == "running" && app.Instance.HostPort != nil && *app.Instance.HostPort != app.Active.HostPort
	if app.Instance.AbsentAt == nil && (app.Instance.Running == nil || *app.Instance.Running) && !portDrift {
		return Recovery{}, ErrInvalidTransition
	}
	if err := noUnfinishedRecovery(ctx, tx, app.Desired.ProjectID); err != nil {
		return Recovery{}, err
	}
	var blocked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deployments WHERE project_id = $1
		AND status IN ('QUEUED', 'FETCHING_SOURCE', 'BUILDING', 'STARTING', 'HEALTH_CHECKING', 'ACTIVATING'))
		OR EXISTS (SELECT 1 FROM desired_apps WHERE project_id = $1 AND retry_after > now())`, app.Desired.ProjectID).Scan(&blocked); err != nil {
		return Recovery{}, fmt.Errorf("check recovery eligibility: %w", err)
	}
	if blocked {
		return Recovery{}, ErrInvalidTransition
	}
	var instanceID string
	if err := tx.QueryRow(ctx, `INSERT INTO runtime_instances (deployment_id) VALUES ($1) RETURNING id::text`, app.Deployment.ID).Scan(&instanceID); err != nil {
		return Recovery{}, fmt.Errorf("save recovery instance: %w", err)
	}
	recovery, err := scanRecovery(tx.QueryRow(ctx, `INSERT INTO recovery_attempts
		(project_id, deployment_id, generation, instance_id, previous_instance_id, previous_container_id,
		 previous_host_port, status, claim_token)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'STARTING', gen_random_uuid()) RETURNING `+recoveryColumns,
		app.Desired.ProjectID, app.Deployment.ID, app.Desired.Generation, instanceID, app.Active.InstanceID,
		app.Active.ContainerID, app.Active.HostPort))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery intent: %w", err)
	}
	return recovery, nil
}

// TakeRecovery fences an interrupted owner's SQL writes. The caller waits for
// the route coordinator before taking ownership of its external operations.
func (s *PostgresStore) TakeRecovery(ctx context.Context, previous Recovery) (Recovery, error) {
	if !recoveryStage(previous.Status) {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, previous, previous.Status)
	if err != nil {
		return Recovery{}, err
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts SET claim_token = gen_random_uuid(), updated_at = now()
		WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery takeover: %w", err)
	}
	return recovery, nil
}

func (s *PostgresStore) RecordRecoveryInstance(ctx context.Context, claim Recovery, observed *Observation) (RuntimeInstance, error) {
	if observed != nil && !validObservation(*observed) {
		return RuntimeInstance{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RuntimeInstance{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryStarting, RecoveryHealthChecking, RecoveryActivating)
	if err != nil {
		return RuntimeInstance{}, err
	}
	instance, err := writeMaintenanceObservation(ctx, tx, recovery.InstanceID, recovery.DeploymentID, observed)
	if err != nil {
		return RuntimeInstance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeInstance{}, fmt.Errorf("commit recovery observation: %w", err)
	}
	return instance, nil
}

func (s *PostgresStore) BeginRecoveryHealthCheck(ctx context.Context, claim Recovery) (Recovery, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryStarting, RecoveryHealthChecking)
	if err != nil {
		return Recovery{}, err
	}
	instance, err := scanInstance(tx.QueryRow(ctx, `SELECT `+instanceColumns+` FROM runtime_instances WHERE id = $1`, recovery.InstanceID))
	if err != nil {
		return Recovery{}, err
	}
	if instance.ContainerID == nil || instance.Running == nil || !*instance.Running || instance.ObservedStatus == nil ||
		*instance.ObservedStatus != "running" || instance.HostPort == nil || instance.AbsentAt != nil {
		return Recovery{}, ErrInvalidTransition
	}
	if recovery.Status == RecoveryHealthChecking {
		return recovery, nil
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts SET status = 'HEALTH_CHECKING', updated_at = now()
		WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery health stage: %w", err)
	}
	return recovery, nil
}

func (s *PostgresStore) RecordRecoveryReadiness(ctx context.Context, claim Recovery, observed ReadinessObservation) (Recovery, error) {
	observed.CheckedAt = observed.CheckedAt.UTC().Truncate(time.Microsecond)
	if !validReadinessObservation(observed) {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryHealthChecking)
	if err != nil {
		return Recovery{}, err
	}
	instance, err := scanInstance(tx.QueryRow(ctx, `SELECT `+instanceColumns+` FROM runtime_instances WHERE id = $1`, recovery.InstanceID))
	if err != nil {
		return Recovery{}, err
	}
	if instance.ContainerID == nil || *instance.ContainerID != observed.ContainerID ||
		observed.Passed && (instance.Running == nil || !*instance.Running || instance.ObservedStatus == nil || *instance.ObservedStatus != "running" ||
			instance.HostPort == nil || *instance.HostPort != observed.HostPort || instance.AbsentAt != nil) {
		return Recovery{}, ErrInvalidTransition
	}
	if recovery.ReadinessPassed != nil {
		if *recovery.ReadinessPassed != observed.Passed || recovery.ReadinessAttempts == nil || *recovery.ReadinessAttempts != observed.Attempts ||
			recovery.ReadinessStatusCode == nil || *recovery.ReadinessStatusCode != observed.StatusCode || recovery.ReadinessCheckedAt == nil ||
			!recovery.ReadinessCheckedAt.Equal(observed.CheckedAt) {
			return Recovery{}, ErrInvalidTransition
		}
		return recovery, nil
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts
		SET readiness_passed = $2, readiness_attempts = $3, readiness_status_code = $4, readiness_checked_at = $5, updated_at = now()
		WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID, observed.Passed, observed.Attempts, observed.StatusCode, observed.CheckedAt))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery readiness: %w", err)
	}
	return recovery, nil
}

func (s *PostgresStore) BeginRecoveryActivation(ctx context.Context, claim Recovery, containerID string, hostPort int) (Recovery, error) {
	if !containerIDPattern.MatchString(containerID) || hostPort < 1 || hostPort > 65535 {
		return Recovery{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback(ctx)
	recovery, _, err := lockRecovery(ctx, tx, claim, RecoveryHealthChecking, RecoveryActivating)
	if err != nil {
		return Recovery{}, err
	}
	target := RouteBinding{ProjectID: recovery.ProjectID, DeploymentID: recovery.DeploymentID,
		InstanceID: recovery.InstanceID, ContainerID: containerID, HostPort: hostPort}
	if recovery.ReadinessPassed == nil || !*recovery.ReadinessPassed {
		return Recovery{}, ErrInvalidTransition
	}
	if recovery.Status == RecoveryActivating {
		if recovery.Target == nil || *recovery.Target != target {
			return Recovery{}, ErrInvalidTransition
		}
		return recovery, nil
	}
	if err := runningActivationTarget(ctx, tx, target); err != nil {
		return Recovery{}, err
	}
	recovery, err = scanRecovery(tx.QueryRow(ctx, `UPDATE recovery_attempts SET status = 'ACTIVATING', target_container_id = $2,
		target_host_port = $3, updated_at = now() WHERE id = $1 RETURNING `+recoveryColumns, recovery.ID, containerID, hostPort))
	if err != nil {
		return Recovery{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Recovery{}, fmt.Errorf("commit recovery activation: %w", err)
	}
	return recovery, nil
}
