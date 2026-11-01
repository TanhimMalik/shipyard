package deployments

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type rowReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *PostgresStore) ListManagedApps(ctx context.Context) ([]ManagedApp, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin managed app list: %w", err)
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT project_id::text FROM desired_apps ORDER BY project_id`)
	if err != nil {
		return nil, fmt.Errorf("list desired projects: %w", err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	apps := make([]ManagedApp, 0, len(ids))
	for _, id := range ids {
		app, err := readManagedApp(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("finish managed app list: %w", err)
	}
	return apps, nil
}

func (s *PostgresStore) GetManagedApp(ctx context.Context, projectID string) (ManagedApp, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ManagedApp{}, fmt.Errorf("begin managed app read: %w", err)
	}
	defer tx.Rollback(ctx)
	app, err := readManagedApp(ctx, tx, projectID)
	if err != nil {
		return ManagedApp{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ManagedApp{}, fmt.Errorf("finish managed app read: %w", err)
	}
	return app, nil
}

func readManagedApp(ctx context.Context, db rowReader, projectID string) (ManagedApp, error) {
	var app ManagedApp
	err := db.QueryRow(ctx, `SELECT project_id::text, deployment_id::text, running, instance_count, generation, retry_after, updated_at
		FROM desired_apps WHERE project_id = $1`, projectID).Scan(&app.Desired.ProjectID, &app.Desired.DeploymentID,
		&app.Desired.Running, &app.Desired.InstanceCount, &app.Desired.Generation, &app.Desired.RetryAfter, &app.Desired.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ManagedApp{}, ErrManagedAppNotFound
	}
	if err != nil {
		return ManagedApp{}, fmt.Errorf("read desired app: %w", err)
	}
	app.Desired.UpdatedAt = app.Desired.UpdatedAt.UTC()
	app.Deployment, err = scanDeployment(db.QueryRow(ctx, `SELECT `+deploymentColumns+` FROM deployments WHERE id = $1`, app.Desired.DeploymentID))
	if err != nil {
		return ManagedApp{}, fmt.Errorf("read desired deployment: %w", err)
	}
	app.Active, err = scanActiveRoute(db.QueryRow(ctx, activeRouteQuery, projectID))
	if err != nil {
		return ManagedApp{}, err
	}
	app.Instance, err = scanInstance(db.QueryRow(ctx, `SELECT `+instanceColumns+` FROM runtime_instances WHERE id = $1`, app.Active.InstanceID))
	if err != nil {
		return ManagedApp{}, fmt.Errorf("read active instance: %w", err)
	}
	if app.Deployment.Status != StatusRunning || app.Deployment.ProjectID != projectID ||
		app.Active.DeploymentID != app.Desired.DeploymentID || app.Instance.DeploymentID != app.Deployment.ID ||
		app.Instance.ContainerID == nil || *app.Instance.ContainerID != app.Active.ContainerID {
		return ManagedApp{}, errors.New("desired app has inconsistent release or runtime identity")
	}
	return app, nil
}

// RecordManagedInstance records actual state for the exact desired generation
// and route. A nil observation records verified absence, retaining Docker history.
func (s *PostgresStore) RecordManagedInstance(ctx context.Context, expected ManagedApp, observed *Observation) (RuntimeInstance, error) {
	if !validManagedApp(expected) || observed != nil && (!validObservation(*observed) || observed.ContainerID != expected.Active.ContainerID) {
		return RuntimeInstance{}, ErrInvalidExecution
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RuntimeInstance{}, err
	}
	defer tx.Rollback(ctx)
	app, err := lockManagedApp(ctx, tx, expected)
	if err != nil {
		return RuntimeInstance{}, err
	}
	instance, err := writeMaintenanceObservation(ctx, tx, app.Active.InstanceID, app.Deployment.ID, observed)
	if err != nil {
		return RuntimeInstance{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeInstance{}, fmt.Errorf("commit managed observation: %w", err)
	}
	return instance, nil
}

func lockProject(ctx context.Context, tx pgx.Tx, projectID string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM projects WHERE id = $1 FOR UPDATE`, projectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidTransition
	}
	if err != nil {
		return fmt.Errorf("lock managed project: %w", err)
	}
	return nil
}

func lockManagedApp(ctx context.Context, tx pgx.Tx, expected ManagedApp) (ManagedApp, error) {
	if err := lockProject(ctx, tx, expected.Desired.ProjectID); err != nil {
		return ManagedApp{}, err
	}
	app, err := readManagedApp(ctx, tx, expected.Desired.ProjectID)
	if err != nil {
		return ManagedApp{}, err
	}
	if app.Desired.DeploymentID != expected.Desired.DeploymentID || app.Desired.Generation != expected.Desired.Generation ||
		app.Desired.Running != expected.Desired.Running || app.Desired.InstanceCount != expected.Desired.InstanceCount || app.Active != expected.Active {
		return ManagedApp{}, ErrInvalidTransition
	}
	return app, nil
}

func validManagedApp(app ManagedApp) bool {
	return validRouteBinding(app.Active) && app.Desired.ProjectID == app.Active.ProjectID &&
		app.Desired.DeploymentID == app.Active.DeploymentID && app.Desired.Generation > 0 &&
		(app.Desired.Running && app.Desired.InstanceCount == 1 || !app.Desired.Running && app.Desired.InstanceCount == 0)
}

func noUnfinishedRecovery(ctx context.Context, tx pgx.Tx, projectID string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recovery_attempts WHERE project_id = $1
		AND status IN ('STARTING', 'HEALTH_CHECKING', 'ACTIVATING'))`, projectID).Scan(&exists); err != nil {
		return fmt.Errorf("check pending recovery: %w", err)
	}
	if exists {
		return ErrInvalidTransition
	}
	return nil
}

func writeMaintenanceObservation(ctx context.Context, tx pgx.Tx, instanceID, deploymentID string, observed *Observation) (RuntimeInstance, error) {
	if observed == nil {
		instance, err := scanInstance(tx.QueryRow(ctx, `UPDATE runtime_instances
			SET absent_at = COALESCE(absent_at, now()), updated_at = now()
			WHERE id = $1 AND deployment_id = $2 RETURNING `+instanceColumns, instanceID, deploymentID))
		if errors.Is(err, pgx.ErrNoRows) {
			return RuntimeInstance{}, ErrInvalidTransition
		}
		return instance, err
	}
	var port *int
	if observed.Running {
		port = &observed.HostPort
	}
	instance, err := scanInstance(tx.QueryRow(ctx, `UPDATE runtime_instances
		SET container_id = $3, observed_status = $4, running = $5, exit_code = $6, oom_killed = $7,
		    host_port = $8, observed_at = now(), updated_at = now(), absent_at = NULL
		WHERE id = $1 AND deployment_id = $2 AND (container_id IS NULL OR container_id = $3)
		RETURNING `+instanceColumns, instanceID, deploymentID, observed.ContainerID, observed.Status,
		observed.Running, observed.ExitCode, observed.OOMKilled, port))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeInstance{}, ErrInvalidTransition
	}
	if err != nil {
		return RuntimeInstance{}, fmt.Errorf("record maintenance observation: %w", err)
	}
	return instance, nil
}
