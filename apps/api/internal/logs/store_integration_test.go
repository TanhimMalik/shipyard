//go:build integration

package logs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/migrations"
)

func TestLogResolverUsesCurrentRecoveredInstanceAndScopesExplicitSelection(t *testing.T) {
	pool := logTestDatabase(t)
	deployment, original := logTestActivatedDeployment(t, pool, "")
	resolver := NewStore(pool)
	first, err := resolver.Resolve(t.Context(), deployment.ID, "")
	if err != nil || first.InstanceID != original.InstanceID || first.Spec.ContainerID != original.ContainerID {
		t.Fatalf("initial log identity: %+v, %v", first, err)
	}
	var recoveredID string
	if err := pool.QueryRow(t.Context(), `INSERT INTO runtime_instances
		(deployment_id,container_id,observed_status,running,exit_code,oom_killed,host_port,observed_at)
		VALUES ($1,repeat('b',64),'running',true,0,false,32124,now()) RETURNING id::text`, deployment.ID).Scan(&recoveredID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE active_routes SET instance_id=$2,container_id=repeat('b',64),host_port=32124
		WHERE project_id=$1`, deployment.ProjectID, recoveredID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE runtime_instances SET absent_at=now() WHERE id=$1`, original.InstanceID); err != nil {
		t.Fatal(err)
	}
	// An unobserved newer plan must not displace the actual active instance.
	if _, err := pool.Exec(t.Context(), `INSERT INTO runtime_instances(deployment_id) VALUES ($1)`, deployment.ID); err != nil {
		t.Fatal(err)
	}
	current, err := resolver.Resolve(t.Context(), strings.ToUpper(deployment.ID), "")
	if err != nil || current.InstanceID != recoveredID || current.Spec.ContainerID != strings.Repeat("b", 64) || current.Spec.ImageID != *deployment.ImageID || current.Spec.CommitSHA != *deployment.CommitSHA {
		t.Fatalf("logs fell back to the original deployment instance: %+v, %v", current, err)
	}
	if _, err := resolver.Resolve(t.Context(), deployment.ID, original.InstanceID); !errors.Is(err, ErrGone) {
		t.Fatalf("absent historical logs were invented: %v", err)
	}
	other, otherBinding := logTestActivatedDeployment(t, pool, "")
	if _, err := resolver.Resolve(t.Context(), deployment.ID, otherBinding.InstanceID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-deployment log selection accepted: %v", err)
	}
	if _, err := resolver.Resolve(t.Context(), other.ID, recoveredID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project log selection accepted: %v", err)
	}
	// Once superseded, the latest observed instance still takes precedence over
	// newer plans without a Docker identity.
	logTestActivatedDeployment(t, pool, deployment.ProjectID)
	historical, err := resolver.Resolve(t.Context(), deployment.ID, "")
	if err != nil || historical.InstanceID != recoveredID {
		t.Fatalf("historical logs chose an unobserved plan: %+v, %v", historical, err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE runtime_instances SET absent_at=now() WHERE id=$1`, recoveredID); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.Resolve(t.Context(), deployment.ID, ""); !errors.Is(err, ErrGone) {
		t.Fatalf("removed historical Docker logs remained available: %v", err)
	}
}

func TestLogResolverDistinguishesQueuedAndUnknownDeployments(t *testing.T) {
	pool := logTestDatabase(t)
	deployment, _ := logTestActivatedDeployment(t, pool, "")
	queued, err := deployments.NewStore(pool).Create(t.Context(), deployment.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	resolver := NewStore(pool)
	if _, err := resolver.Resolve(t.Context(), queued.ID, ""); !errors.Is(err, ErrNotReady) {
		t.Fatalf("queued attempt has container logs: %v", err)
	}
	if _, err := resolver.Resolve(t.Context(), "00000000-0000-4000-8000-000000000099", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown deployment error: %v", err)
	}
}

func logTestActivatedDeployment(t *testing.T, pool *pgxpool.Pool, projectID string) (deployments.Deployment, deployments.RouteBinding) {
	t.Helper()
	ctx := t.Context()
	if projectID == "" {
		if err := pool.QueryRow(ctx, `INSERT INTO projects (name,slug,git_url,branch,app_port,health_path)
			VALUES ('Log project','logs-'||substr(gen_random_uuid()::text,1,8),'https://example.com/logs.git','main',8080,'/ready') RETURNING id::text`).Scan(&projectID); err != nil {
			t.Fatal(err)
		}
	}
	store := deployments.NewStore(pool)
	if _, err := store.Create(ctx, projectID); err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimNext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordSourceCommit(ctx, claim, strings.Repeat("c", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginBuild(ctx, claim); err != nil {
		t.Fatal(err)
	}
	starting, err := store.BeginStart(ctx, claim, "shipyard/deployments:"+claim.ID+"-"+strings.ReplaceAll(claim.ID, "-", ""), "sha256:"+strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	// Unique pinned IDs keep independent fixture deployments distinguishable.
	containerID := strings.Repeat(strings.ReplaceAll(claim.ID, "-", ""), 2)
	target := deployments.RouteBinding{ProjectID: projectID, DeploymentID: claim.ID, InstanceID: *starting.InstanceID, ContainerID: containerID, HostPort: 32123}
	if _, err := store.RecordInstance(ctx, claim, target.InstanceID, deployments.Observation{ContainerID: target.ContainerID, Status: "running", Running: true, HostPort: target.HostPort}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginHealthCheck(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordReadiness(ctx, claim, target.InstanceID, deployments.ReadinessObservation{ContainerID: target.ContainerID, HostPort: target.HostPort, Passed: true, Attempts: 1, StatusCode: 200, CheckedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginActivation(ctx, claim, target.ContainerID, target.HostPort); err != nil {
		t.Fatal(err)
	}
	deployment, err := store.ConfirmActivation(ctx, claim, target)
	if err != nil {
		t.Fatal(err)
	}
	return deployment, target
}

func logTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("SHIPYARD_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("integration tests require SHIPYARD_TEST_DATABASE_URL")
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"shipyard_logs_test_" + hex.EncodeToString(random[:])}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 4
	db := stdlib.OpenDB(*config.ConnConfig.Copy())
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Up(ctx)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
