package deployments

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) ListEvents(ctx context.Context, deploymentID string, after int64, limit int) ([]Event, error) {
	if after < 0 || limit < 1 || limit > 101 {
		return nil, ErrInvalidExecution
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin deployment events read: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deployments WHERE id = $1)`, deploymentID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check event deployment: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT e.id::text, e.deployment_id::text, e.kind, e.message, e.metadata, e.created_at
		FROM deployment_events e WHERE e.deployment_id = $1 AND e.id > $2 ORDER BY e.id LIMIT $3`, deploymentID, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list deployment events: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.DeploymentID, &event.Kind, &event.Message, &event.Metadata, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("read deployment event: %w", err)
		}
		event.CreatedAt = event.CreatedAt.UTC()
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("finish deployment events read: %w", err)
	}
	return events, nil
}
