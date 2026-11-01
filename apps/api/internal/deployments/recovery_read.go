package deployments

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const recoveryColumns = `id::text, project_id::text, deployment_id::text, generation, instance_id::text,
	status, claim_token::text, previous_instance_id::text, previous_container_id, previous_host_port,
	target_container_id, target_host_port, readiness_passed, readiness_attempts, readiness_status_code,
	readiness_checked_at, failure_reason, created_at, updated_at, finished_at`

func (s *PostgresStore) NextRecovery(ctx context.Context) (Recovery, error) {
	recovery, err := scanRecovery(s.pool.QueryRow(ctx, `SELECT `+recoveryColumns+` FROM recovery_attempts
		WHERE status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING') ORDER BY created_at, id LIMIT 1`))
	if errors.Is(err, ErrRecoveryNotFound) {
		return Recovery{}, ErrNoRecovery
	}
	return recovery, err
}

func (s *PostgresStore) GetRecovery(ctx context.Context, id string) (Recovery, error) {
	return scanRecovery(s.pool.QueryRow(ctx, `SELECT `+recoveryColumns+` FROM recovery_attempts WHERE id = $1`, id))
}

func scanRecovery(row pgx.Row) (Recovery, error) {
	var recovery Recovery
	var token, targetContainer *string
	var targetPort *int
	err := row.Scan(&recovery.ID, &recovery.ProjectID, &recovery.DeploymentID, &recovery.Generation, &recovery.InstanceID,
		&recovery.Status, &token, &recovery.Previous.InstanceID, &recovery.Previous.ContainerID, &recovery.Previous.HostPort,
		&targetContainer, &targetPort, &recovery.ReadinessPassed, &recovery.ReadinessAttempts, &recovery.ReadinessStatusCode,
		&recovery.ReadinessCheckedAt, &recovery.FailureReason, &recovery.CreatedAt, &recovery.UpdatedAt, &recovery.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Recovery{}, ErrRecoveryNotFound
	}
	if err != nil {
		return Recovery{}, fmt.Errorf("read recovery attempt: %w", err)
	}
	if token != nil {
		recovery.Token = *token
	}
	recovery.Previous.ProjectID, recovery.Previous.DeploymentID = recovery.ProjectID, recovery.DeploymentID
	if targetContainer != nil {
		if targetPort == nil {
			return Recovery{}, errors.New("recovery has incomplete target identity")
		}
		recovery.Target = &RouteBinding{ProjectID: recovery.ProjectID, DeploymentID: recovery.DeploymentID,
			InstanceID: recovery.InstanceID, ContainerID: *targetContainer, HostPort: *targetPort}
	}
	recovery.CreatedAt, recovery.UpdatedAt = recovery.CreatedAt.UTC(), recovery.UpdatedAt.UTC()
	return recovery, nil
}

func recoveryStage(stage string) bool {
	return stage == RecoveryStarting || stage == RecoveryHealthChecking || stage == RecoveryActivating
}

func lockRecovery(ctx context.Context, tx pgx.Tx, claim Recovery, stages ...string) (Recovery, ManagedApp, error) {
	if err := lockProject(ctx, tx, claim.ProjectID); err != nil {
		return Recovery{}, ManagedApp{}, err
	}
	recovery, err := scanRecovery(tx.QueryRow(ctx, `SELECT `+recoveryColumns+` FROM recovery_attempts
		WHERE id = $1 AND project_id = $2 AND claim_token = $3 AND status = ANY($4::text[]) FOR UPDATE`,
		claim.ID, claim.ProjectID, claim.Token, stages))
	if errors.Is(err, ErrRecoveryNotFound) {
		return Recovery{}, ManagedApp{}, ErrInvalidTransition
	}
	if err != nil {
		return Recovery{}, ManagedApp{}, err
	}
	app, err := readManagedApp(ctx, tx, recovery.ProjectID)
	if err != nil {
		return Recovery{}, ManagedApp{}, err
	}
	if !app.Desired.Running || app.Desired.InstanceCount != 1 || app.Desired.Generation != recovery.Generation ||
		app.Desired.DeploymentID != recovery.DeploymentID || app.Active != recovery.Previous {
		return Recovery{}, ManagedApp{}, ErrInvalidTransition
	}
	return recovery, app, nil
}
