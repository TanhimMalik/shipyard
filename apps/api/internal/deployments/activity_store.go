package deployments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) ProjectStatus(ctx context.Context, projectID string) (ProjectStatus, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ProjectStatus{}, fmt.Errorf("begin project status: %w", err)
	}
	defer tx.Rollback(ctx)
	status := ProjectStatus{Instances: make([]RuntimeInstance, 0)}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id = $1)`, projectID).Scan(&exists); err != nil {
		return ProjectStatus{}, err
	}
	if !exists {
		return ProjectStatus{}, ErrProjectNotFound
	}
	active, err := scanActiveRoute(tx.QueryRow(ctx, activeRouteQuery, projectID))
	if err == nil {
		status.Active = &active
	} else if !errors.Is(err, ErrActiveRouteNotFound) {
		return ProjectStatus{}, err
	}
	var desired DesiredApp
	err = tx.QueryRow(ctx, `SELECT project_id::text, deployment_id::text, running, instance_count, generation, retry_after, updated_at
		FROM desired_apps WHERE project_id = $1`, projectID).Scan(&desired.ProjectID, &desired.DeploymentID,
		&desired.Running, &desired.InstanceCount, &desired.Generation, &desired.RetryAfter, &desired.UpdatedAt)
	if err == nil {
		status.Desired = &desired
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ProjectStatus{}, fmt.Errorf("read project desired state: %w", err)
	}
	var activeInstance *string
	if status.Active != nil {
		activeInstance = &status.Active.InstanceID
	}
	rows, err := tx.Query(ctx, `SELECT `+qualifiedColumns(instanceColumns, "i")+` FROM runtime_instances i
		JOIN deployments d ON d.id = i.deployment_id WHERE d.project_id = $1
		ORDER BY (i.id = $2::uuid) DESC NULLS LAST, i.created_at DESC, i.id DESC LIMIT 200`, projectID, activeInstance)
	if err != nil {
		return ProjectStatus{}, fmt.Errorf("list project instances: %w", err)
	}
	for rows.Next() {
		instance, err := scanInstance(rows)
		if err != nil {
			rows.Close()
			return ProjectStatus{}, err
		}
		status.Instances = append(status.Instances, instance)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ProjectStatus{}, err
	}
	recovery, err := scanRecovery(tx.QueryRow(ctx, `SELECT `+recoveryColumns+` FROM recovery_attempts
		WHERE project_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, projectID))
	if err == nil {
		status.Recovery = &recovery
	} else if !errors.Is(err, ErrRecoveryNotFound) {
		return ProjectStatus{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProjectStatus{}, fmt.Errorf("finish project status: %w", err)
	}
	return status, nil
}

func (s *PostgresStore) Overview(ctx context.Context) (Overview, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Overview{}, fmt.Errorf("begin overview: %w", err)
	}
	defer tx.Rollback(ctx)
	overview := Overview{RecentDeployments: make([]RecentDeployment, 0)}
	err = tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM projects),
		(SELECT count(*) FROM active_routes r JOIN runtime_instances i ON i.id = r.instance_id
		 WHERE i.absent_at IS NULL AND i.running IS TRUE AND i.observed_status = 'running'
		 AND i.observed_at >= now() - interval '15 seconds'),
		(SELECT count(*) FROM deployments WHERE status IN ('QUEUED','FETCHING_SOURCE','BUILDING','STARTING','HEALTH_CHECKING','ACTIVATING'))
		 + (SELECT count(*) FROM recovery_attempts WHERE status IN ('STARTING','HEALTH_CHECKING','ACTIVATING')),
		(SELECT count(*) FROM projects p
		 LEFT JOIN LATERAL (SELECT status FROM deployments WHERE project_id = p.id ORDER BY created_at DESC, id DESC LIMIT 1) latest ON true
		 LEFT JOIN desired_apps desired ON desired.project_id = p.id AND desired.running
		 LEFT JOIN active_routes route ON route.project_id = p.id
		 LEFT JOIN runtime_instances instance ON instance.id = route.instance_id
		 WHERE latest.status = 'FAILED' OR (desired.project_id IS NOT NULL AND
		     (instance.id IS NULL OR instance.absent_at IS NOT NULL OR instance.running IS NOT TRUE
		      OR instance.observed_status <> 'running' OR instance.observed_at IS NULL
		      OR instance.observed_at < now() - interval '15 seconds')))`).Scan(&overview.ProjectCount,
		&overview.ObservedRunningCount, &overview.UnfinishedCount, &overview.AttentionCount)
	if err != nil {
		return Overview{}, fmt.Errorf("read overview counts: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT `+qualifiedColumns(deploymentColumns, "d")+`, p.name
		FROM deployments d JOIN projects p ON p.id = d.project_id ORDER BY d.created_at DESC, d.id DESC LIMIT 20`)
	if err != nil {
		return Overview{}, fmt.Errorf("list recent deployments: %w", err)
	}
	for rows.Next() {
		var recent RecentDeployment
		recent.Deployment, err = scanDeployment(rows, &recent.ProjectName)
		if err != nil {
			rows.Close()
			return Overview{}, err
		}
		overview.RecentDeployments = append(overview.RecentDeployments, recent)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Overview{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Overview{}, fmt.Errorf("finish overview: %w", err)
	}
	return overview, nil
}

func qualifiedColumns(columns, alias string) string {
	parts := strings.Split(columns, ",")
	for i := range parts {
		parts[i] = alias + "." + strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, ", ")
}
