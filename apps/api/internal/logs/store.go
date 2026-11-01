package logs

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"shipyard/apps/api/internal/httpapi"
	"shipyard/apps/api/internal/runtime"
)

var (
	ErrNotFound = errors.New("deployment or instance not found")
	ErrNotReady = errors.New("container logs are not available yet")
	ErrGone     = errors.New("container logs are no longer available")
)

type Target struct {
	InstanceID string
	Spec       runtime.Spec
}

type Resolver interface {
	Resolve(context.Context, string, string) (Target, error)
}

type PostgresStore struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// Resolve selects an instance belonging to this deployment in one snapshot.
// The active binding takes precedence over historical or failed candidates.
func (s *PostgresStore) Resolve(ctx context.Context, deploymentID, instanceID string) (Target, error) {
	if !httpapi.ValidID(deploymentID) || instanceID != "" && !httpapi.ValidID(instanceID) {
		return Target{}, ErrNotFound
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Target{}, fmt.Errorf("begin log identity read: %w", err)
	}
	defer tx.Rollback(ctx)
	var target Target
	var imageID, commitSHA *string
	err = tx.QueryRow(ctx, `SELECT id::text, project_id::text, image_id, commit_sha, app_port
		FROM deployments WHERE id = $1`, deploymentID).Scan(&target.Spec.DeploymentID, &target.Spec.ProjectID,
		&imageID, &commitSHA, &target.Spec.AppPort)
	if errors.Is(err, pgx.ErrNoRows) {
		return Target{}, ErrNotFound
	}
	if err != nil {
		return Target{}, fmt.Errorf("read log deployment: %w", err)
	}
	if imageID == nil || commitSHA == nil {
		return Target{}, ErrNotReady
	}
	var containerID *string
	var absent bool
	err = tx.QueryRow(ctx, `SELECT i.id::text, i.container_id, i.absent_at IS NOT NULL
		FROM runtime_instances i WHERE i.deployment_id = $1 AND ($2 = '' OR i.id::text = $2)
		ORDER BY EXISTS (SELECT 1 FROM active_routes r WHERE r.deployment_id = $1 AND r.instance_id = i.id) DESC,
		    (i.container_id IS NOT NULL AND i.absent_at IS NULL) DESC, (i.container_id IS NOT NULL) DESC,
		    i.created_at DESC, i.id DESC LIMIT 1`, deploymentID, strings.ToLower(instanceID)).Scan(&target.InstanceID, &containerID, &absent)
	if errors.Is(err, pgx.ErrNoRows) {
		if instanceID != "" {
			return Target{}, ErrNotFound
		}
		return Target{}, ErrNotReady
	}
	if err != nil {
		return Target{}, fmt.Errorf("read log instance: %w", err)
	}
	if absent {
		return Target{}, ErrGone
	}
	if containerID == nil {
		return Target{}, ErrNotReady
	}
	target.Spec.InstanceID, target.Spec.ContainerID = target.InstanceID, *containerID
	target.Spec.ImageID, target.Spec.CommitSHA = *imageID, *commitSHA
	if err := tx.Commit(ctx); err != nil {
		return Target{}, fmt.Errorf("finish log identity read: %w", err)
	}
	return target, nil
}
