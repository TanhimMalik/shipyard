//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"shipyard/apps/api/migrations"
)

func TestManagedAppsMigrationPreservesReleaseAndRuntimeHistory(t *testing.T) {
	db, _ := newMigrationTestDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	old := createActivationMigrationCandidate(t, ctx, db, "managed")
	managedMigrationConfirm(t, ctx, db, old, nil)
	current := managedMigrationCandidate(t, ctx, db, old.projectID)
	managedMigrationConfirm(t, ctx, db, current, &old)
	failed := managedMigrationCandidate(t, ctx, db, old.projectID)
	managedMigrationIntent(t, ctx, db, failed, &current)
	if _, err := db.ExecContext(ctx, `UPDATE deployments SET status = 'FAILED', failure_stage = 'ACTIVATING',
		failure_reason = 'Replacement was interrupted.', finished_at = now(), claim_token = NULL WHERE id = $1`, failed.deploymentID); err != nil {
		t.Fatal(err)
	}
	pending := managedMigrationCandidate(t, ctx, db, old.projectID)
	managedMigrationIntent(t, ctx, db, pending, &current)
	if _, err := db.ExecContext(ctx, `UPDATE deployments SET status = 'ACTIVATING' WHERE id = $1`, pending.deploymentID); err != nil {
		t.Fatal(err)
	}
	unrouted := createActivationMigrationCandidate(t, ctx, db, "unrouted")
	before := managedMigrationHistory(t, ctx, db)
	if results, err := provider.UpTo(ctx, 7); err != nil || len(results) != 1 {
		t.Fatalf("managed apps upgrade: %d migrations, %v", len(results), err)
	}
	if after := managedMigrationHistory(t, ctx, db); after != before {
		t.Fatal("managed apps upgrade changed deployment, observation, or activation history")
	}
	var desiredProject, desiredDeployment string
	var running bool
	var count, generation int
	if err := db.QueryRowContext(ctx, `SELECT project_id::text, deployment_id::text, running, instance_count, generation FROM desired_apps`).
		Scan(&desiredProject, &desiredDeployment, &running, &count, &generation); err != nil || desiredProject != current.projectID ||
		desiredDeployment != current.deploymentID || !running || count != 1 || generation != 1 {
		t.Fatalf("desired state was not backfilled from the active route: project=%s deployment=%s running=%t count=%d generation=%d error=%v", desiredProject, desiredDeployment, running, count, generation, err)
	}
	var desiredCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM desired_apps`).Scan(&desiredCount); err != nil || desiredCount != 1 {
		t.Fatalf("upgrade inferred desired state for an unrouted or failed attempt: count=%d error=%v", desiredCount, err)
	}
	var retiredOnlySuperseded bool
	if err := db.QueryRowContext(ctx, `SELECT count(*) = 1 AND bool_and(id = $1::uuid AND absent_at IS NULL)
		FROM runtime_instances WHERE retire_after IS NOT NULL`, old.instanceID).Scan(&retiredOnlySuperseded); err != nil || !retiredOnlySuperseded {
		t.Fatalf("upgrade did not schedule only the superseded instance for retirement: %v", err)
	}
	var instanceID, containerID string
	var hostPort int
	if err := db.QueryRowContext(ctx, `SELECT instance_id::text, container_id, host_port FROM active_routes WHERE project_id = $1`, current.projectID).
		Scan(&instanceID, &containerID, &hostPort); err != nil || instanceID != current.instanceID || containerID != current.containerID || hostPort != 32123 {
		t.Fatalf("upgrade changed the current route binding: instance=%s container=%s port=%d error=%v", instanceID, containerID, hostPort, err)
	}
	for _, pair := range []struct{ next, previous activationMigrationCandidate }{{current, old}, {failed, current}, {pending, current}} {
		if err := db.QueryRowContext(ctx, `SELECT previous_instance_id::text, previous_container_id, previous_host_port
			FROM activation_intents WHERE deployment_id = $1`, pair.next.deploymentID).
			Scan(&instanceID, &containerID, &hostPort); err != nil || instanceID != pair.previous.instanceID || containerID != pair.previous.containerID || hostPort != 32123 {
			t.Fatalf("upgrade lost a previous binding snapshot: instance=%s container=%s port=%d error=%v", instanceID, containerID, hostPort, err)
		}
	}
	var firstHasNoPrevious, unroutedHasNoDesired bool
	if err := db.QueryRowContext(ctx, `SELECT previous_instance_id IS NULL AND previous_container_id IS NULL AND previous_host_port IS NULL
		FROM activation_intents WHERE deployment_id = $1`, old.deploymentID).Scan(&firstHasNoPrevious); err != nil || !firstHasNoPrevious {
		t.Fatalf("first release gained a fictional previous route: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM desired_apps WHERE project_id = $1)`, unrouted.projectID).Scan(&unroutedHasNoDesired); err != nil || !unroutedHasNoDesired {
		t.Fatalf("upgrade activated an unfinished deployment: %v", err)
	}
	if results, err := provider.UpTo(ctx, 7); err != nil || len(results) != 0 {
		t.Fatalf("managed apps rerun: %d migrations, %v", len(results), err)
	}
	if managedMigrationHistory(t, ctx, db) != before {
		t.Fatal("managed apps rerun changed history")
	}
	if _, err := provider.DownTo(ctx, 6); err == nil {
		t.Fatal("downgrade discarded backfilled desired state")
	} else {
		assertSourceMigrationConstraint(t, err, "55000", "")
	}
	if version, err := provider.GetDBVersion(ctx); err != nil || version != 7 {
		t.Fatalf("refused downgrade version=%d error=%v", version, err)
	}
	if managedMigrationHistory(t, ctx, db) != before {
		t.Fatal("refused downgrade changed history")
	}
}

func TestManagedAppsMigrationEmptyStateSupportsDown(t *testing.T) {
	db, _ := newMigrationTestDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	createActivationMigrationCandidate(t, ctx, db, "not-activated")
	before := managedMigrationHistory(t, ctx, db)
	if _, err := provider.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if results, err := provider.DownTo(ctx, 6); err != nil || len(results) != 1 {
		t.Fatalf("safe managed apps downgrade: %d migrations, %v", len(results), err)
	}
	if managedMigrationHistory(t, ctx, db) != before {
		t.Fatal("safe downgrade changed existing deployment or runtime data")
	}
	var removed bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('desired_apps') IS NULL AND to_regclass('recovery_attempts') IS NULL`).Scan(&removed); err != nil || !removed {
		t.Fatalf("safe downgrade retained managed app tables: %v", err)
	}
}

func TestManagedAppsMigrationRefusesToDiscardRecoveredBinding(t *testing.T) {
	db, _ := newMigrationTestDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	active := createActivationMigrationCandidate(t, ctx, db, "recovered")
	managedMigrationConfirm(t, ctx, db, active, nil)
	if _, err := provider.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var recoveredInstance string
	if err := db.QueryRowContext(ctx, `INSERT INTO runtime_instances (deployment_id, container_id, observed_status,
		running, exit_code, oom_killed, host_port, observed_at)
		VALUES ($1, repeat('f',64), 'running', true, 0, false, 32124, now()) RETURNING id::text`, active.deploymentID).Scan(&recoveredInstance); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO recovery_attempts (project_id, deployment_id, generation, instance_id,
		previous_instance_id, previous_container_id, previous_host_port, target_container_id, target_host_port,
		status, readiness_passed, readiness_attempts, readiness_status_code, readiness_checked_at, finished_at)
		VALUES ($1,$2,1,$3,$4,$5,32123,repeat('f',64),32124,'COMPLETE',true,1,200,now(),now())`,
		active.projectID, active.deploymentID, recoveredInstance, active.instanceID, active.containerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE active_routes SET instance_id = $2, container_id = repeat('f',64), host_port = 32124
		WHERE project_id = $1`, active.projectID, recoveredInstance); err != nil {
		t.Fatal(err)
	}
	// Recovery history independently protects the new binding even if desired
	// state is absent; dropping the added columns would restore the old instance.
	if _, err := db.ExecContext(ctx, `DELETE FROM desired_apps`); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := db.QueryRowContext(ctx, `SELECT to_jsonb(r)::text FROM active_routes r WHERE project_id = $1`, active.projectID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, withoutHistory := range []bool{false, true} {
		if withoutHistory {
			if _, err := db.ExecContext(ctx, `DELETE FROM recovery_attempts`); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := provider.DownTo(ctx, 6); err == nil {
			t.Fatalf("downgrade discarded a recovered binding (without history=%t)", withoutHistory)
		} else {
			assertSourceMigrationConstraint(t, err, "55000", "")
		}
		var after string
		if err := db.QueryRowContext(ctx, `SELECT to_jsonb(r)::text FROM active_routes r WHERE project_id = $1`, active.projectID).Scan(&after); err != nil || after != before {
			t.Fatalf("refused downgrade changed the recovered binding: %v", err)
		}
		if version, err := provider.GetDBVersion(ctx); err != nil || version != 7 {
			t.Fatalf("refused recovered-binding downgrade version=%d error=%v", version, err)
		}
	}
}

func TestManagedAppsMigrationRefusesToDiscardPreviousSnapshot(t *testing.T) {
	db, _ := newMigrationTestDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	old := createActivationMigrationCandidate(t, ctx, db, "previous-snapshot")
	managedMigrationConfirm(t, ctx, db, old, nil)
	current := managedMigrationCandidate(t, ctx, db, old.projectID)
	managedMigrationConfirm(t, ctx, db, current, &old)
	if _, err := provider.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var recoveredInstance string
	if err := db.QueryRowContext(ctx, `INSERT INTO runtime_instances (deployment_id, container_id, observed_status,
		running, exit_code, oom_killed, host_port, observed_at)
		VALUES ($1, repeat('f',64), 'running', true, 0, false, 32124, now()) RETURNING id::text`, old.deploymentID).Scan(&recoveredInstance); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE activation_intents SET previous_instance_id = $2,
		previous_container_id = repeat('f',64), previous_host_port = 32124 WHERE deployment_id = $1`, current.deploymentID, recoveredInstance); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM desired_apps`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE runtime_instances SET retire_after = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 6); err == nil {
		t.Fatal("downgrade discarded a previous binding snapshot that differs from the original intent")
	} else {
		assertSourceMigrationConstraint(t, err, "55000", "")
	}
	var preserved bool
	if err := db.QueryRowContext(ctx, `SELECT previous_instance_id = $2::uuid AND previous_container_id = repeat('f',64)
		AND previous_host_port = 32124 FROM activation_intents WHERE deployment_id = $1`, current.deploymentID, recoveredInstance).Scan(&preserved); err != nil || !preserved {
		t.Fatalf("refused downgrade changed the previous binding snapshot: %v", err)
	}
}

func managedMigrationCandidate(t *testing.T, ctx context.Context, db *sql.DB, projectID string) activationMigrationCandidate {
	t.Helper()
	candidate := activationMigrationCandidate{projectID: projectID}
	if err := db.QueryRowContext(ctx, `INSERT INTO deployments (project_id, git_url, branch, app_port, health_path)
		SELECT id, git_url, branch, app_port, health_path FROM projects WHERE id = $1 RETURNING id::text`, projectID).Scan(&candidate.deploymentID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO runtime_instances (deployment_id, container_id, observed_status,
		running, exit_code, oom_killed, host_port, observed_at)
		VALUES ($1::uuid, replace($1::uuid::text,'-','') || replace($1::uuid::text,'-',''), 'running', true, 0, false, 32123, now())
		RETURNING id::text, container_id`, candidate.deploymentID).Scan(&candidate.instanceID, &candidate.containerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE deployments SET status = 'HEALTH_CHECKING', started_at = now(),
		claim_token = gen_random_uuid(), commit_sha = repeat('a',40), image_id = 'sha256:' || repeat('a',64),
		image_reference = 'shipyard/deployments:' || id::text || '-' || repeat('a',32), instance_id = $2,
		readiness_passed = true, readiness_attempts = 1, readiness_status_code = 200, readiness_checked_at = now()
		WHERE id = $1`, candidate.deploymentID, candidate.instanceID); err != nil {
		t.Fatal(err)
	}
	return candidate
}

func managedMigrationIntent(t *testing.T, ctx context.Context, db *sql.DB, target activationMigrationCandidate, previous *activationMigrationCandidate) {
	t.Helper()
	var previousID any
	if previous != nil {
		previousID = previous.deploymentID
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO activation_intents
		(deployment_id, project_id, instance_id, container_id, host_port, previous_deployment_id)
		VALUES ($1,$2,$3,$4,32123,$5)`, target.deploymentID, target.projectID, target.instanceID, target.containerID, previousID); err != nil {
		t.Fatal(err)
	}
}

func managedMigrationConfirm(t *testing.T, ctx context.Context, db *sql.DB, target activationMigrationCandidate, previous *activationMigrationCandidate) {
	t.Helper()
	managedMigrationIntent(t, ctx, db, target, previous)
	if _, err := db.ExecContext(ctx, `UPDATE activation_intents SET confirmed_at = now() WHERE deployment_id = $1`, target.deploymentID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE deployments SET status = 'RUNNING', finished_at = now(), claim_token = NULL WHERE id = $1`, target.deploymentID); err != nil {
		t.Fatal(err)
	}
	if previous != nil {
		if _, err := db.ExecContext(ctx, `UPDATE deployments SET status = 'SUPERSEDED' WHERE id = $1`, previous.deploymentID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO active_routes (project_id, deployment_id, confirmed_at)
		SELECT project_id, deployment_id, confirmed_at FROM activation_intents WHERE deployment_id = $1
		ON CONFLICT (project_id) DO UPDATE SET deployment_id = EXCLUDED.deployment_id, confirmed_at = EXCLUDED.confirmed_at`, target.deploymentID); err != nil {
		t.Fatal(err)
	}
}

func managedMigrationHistory(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	var history string
	if err := db.QueryRowContext(ctx, `SELECT jsonb_build_object(
		'deployments', (SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM deployments d),
		'instances', (SELECT jsonb_agg(to_jsonb(i) - 'absent_at' - 'retire_after' ORDER BY i.id) FROM runtime_instances i),
		'intents', (SELECT jsonb_agg(to_jsonb(a) - 'previous_instance_id' - 'previous_container_id' - 'previous_host_port' ORDER BY a.deployment_id) FROM activation_intents a),
		'routes', (SELECT jsonb_agg(to_jsonb(r) - 'instance_id' - 'container_id' - 'host_port' ORDER BY r.project_id) FROM active_routes r)
	)::text`).Scan(&history); err != nil {
		t.Fatal(err)
	}
	return history
}
