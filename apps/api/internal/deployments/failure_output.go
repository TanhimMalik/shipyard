package deployments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const maxFailureOutput = 64 << 10

// SaveFailureOutput must run while the claim is still held, before cleanup
// removes the build or container that produced the output.
func (s *PostgresStore) SaveFailureOutput(ctx context.Context, claim Claim, output string) error {
	output = failureOutputTail(output)
	if output == "" {
		return nil
	}
	result, err := s.pool.Exec(ctx, `UPDATE deployments SET failure_output = $3, updated_at = now()
		WHERE id = $1 AND claim_token = $2
		  AND status IN ('BUILDING', 'STARTING', 'HEALTH_CHECKING', 'ACTIVATING')`, claim.ID, claim.Token, output)
	if err != nil {
		return fmt.Errorf("save failure output: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrInvalidTransition
	}
	return nil
}

// FailureOutput is separate from the deployment record because history lists
// and polling do not need it. Nil means no output was saved.
func (s *PostgresStore) FailureOutput(ctx context.Context, id string) (*string, error) {
	var output *string
	err := s.pool.QueryRow(ctx, `SELECT failure_output FROM deployments WHERE id = $1`, id).Scan(&output)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get failure output: %w", err)
	}
	return output, nil
}

// PostgreSQL text accepts neither NUL bytes nor invalid UTF-8.
func failureOutputTail(output string) string {
	output = strings.ReplaceAll(strings.ToValidUTF8(output, "\uFFFD"), "\x00", "")
	output = strings.TrimSpace(output)
	if len(output) <= maxFailureOutput {
		return output
	}
	output = output[len(output)-maxFailureOutput:]
	if _, rest, found := strings.Cut(output, "\n"); found {
		return rest
	}
	return strings.ToValidUTF8(output, "")
}
