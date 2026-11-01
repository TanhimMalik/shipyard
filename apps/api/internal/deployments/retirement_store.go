package deployments

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const retirementEligible = `i.retire_after <= now() AND i.container_id IS NOT NULL
	AND d.status IN ('RUNNING', 'SUPERSEDED')
	AND NOT EXISTS (SELECT 1 FROM active_routes r WHERE r.instance_id = i.id)
	AND NOT EXISTS (SELECT 1 FROM activation_intents a JOIN deployments pending ON pending.id = a.deployment_id
	    WHERE pending.status = 'ACTIVATING' AND (a.instance_id = i.id OR a.previous_instance_id = i.id))
	AND NOT EXISTS (SELECT 1 FROM recovery_attempts recovery WHERE recovery.project_id = d.project_id
	    AND recovery.status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING'))`

func (s *PostgresStore) ListRetirements(ctx context.Context) ([]Retirement, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT i.id::text, d.id::text, d.project_id::text FROM runtime_instances i
		JOIN deployments d ON d.id = i.deployment_id WHERE i.absent_at IS NULL AND `+retirementEligible+`
		ORDER BY i.retire_after, i.id`)
	if err != nil {
		return nil, fmt.Errorf("list retiring instances: %w", err)
	}
	type identity struct{ instance, deployment, project string }
	identities := make([]identity, 0)
	for rows.Next() {
		var id identity
		if err := rows.Scan(&id.instance, &id.deployment, &id.project); err != nil {
			rows.Close()
			return nil, err
		}
		identities = append(identities, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	retirements := make([]Retirement, 0, len(identities))
	for _, id := range identities {
		app, err := readManagedApp(ctx, tx, id.project)
		if err != nil {
			return nil, err
		}
		if !app.Desired.Running || app.Desired.InstanceCount != 1 {
			continue
		}
		deployment, err := scanDeployment(tx.QueryRow(ctx, `SELECT `+deploymentColumns+` FROM deployments WHERE id = $1`, id.deployment))
		if err != nil {
			return nil, err
		}
		instance, err := scanInstance(tx.QueryRow(ctx, `SELECT `+instanceColumns+` FROM runtime_instances WHERE id = $1`, id.instance))
		if err != nil {
			return nil, err
		}
		retirements = append(retirements, Retirement{Deployment: deployment, Instance: instance, Active: app.Active, Generation: app.Desired.Generation})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("finish retirement list: %w", err)
	}
	return retirements, nil
}

// The caller verifies the current route before stopping a retired container.
// Writes recheck its generation and every pending reference while holding the
// project lock; nil records verified absence after removal or inspection.
func (s *PostgresStore) RecordRetirementInstance(ctx context.Context, expected Retirement, observed *Observation) (RuntimeInstance, error) {
	if !validRouteBinding(expected.Active) || expected.Generation < 1 || expected.Instance.ContainerID == nil ||
		expected.Deployment.ProjectID != expected.Active.ProjectID || expected.Instance.DeploymentID != expected.Deployment.ID ||
		observed != nil && (!validObservation(*observed) || observed.ContainerID != *expected.Instance.ContainerID) {
		return RuntimeInstance{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RuntimeInstance{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, expected.Active.ProjectID); err != nil {
		return RuntimeInstance{}, err
	}
	app, err := readManagedApp(ctx, tx, expected.Active.ProjectID)
	if err != nil {
		return RuntimeInstance{}, err
	}
	if !app.Desired.Running || app.Desired.InstanceCount != 1 || app.Desired.Generation != expected.Generation || app.Active != expected.Active {
		return RuntimeInstance{}, ErrInvalidTransition
	}
	var eligible bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runtime_instances i JOIN deployments d ON d.id = i.deployment_id
		WHERE i.id = $1 AND i.deployment_id = $2 AND i.container_id = $3 AND d.project_id = $4 AND `+retirementEligible+`)`,
		expected.Instance.ID, expected.Deployment.ID, *expected.Instance.ContainerID, expected.Active.ProjectID).Scan(&eligible); err != nil {
		return RuntimeInstance{}, fmt.Errorf("check retirement ownership: %w", err)
	}
	if !eligible {
		return RuntimeInstance{}, ErrInvalidTransition
	}
	instance, err := writeMaintenanceObservation(ctx, tx, expected.Instance.ID, expected.Deployment.ID, observed)
	if err != nil {
		return RuntimeInstance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeInstance{}, fmt.Errorf("commit retirement observation: %w", err)
	}
	return instance, nil
}
