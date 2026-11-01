//go:build integration

package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRecoveryChangesCurrentBindingWithoutRewritingDeploymentHistory(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	app := recoveryStoreTestApp(t, ctx, pool)
	original := app.Deployment
	originalIntent, err := store.GetActivation(ctx, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginRecovery(ctx, app); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("recovered an observed healthy instance: %v", err)
	}
	if _, err := store.RecordManagedInstance(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, app)
	if err != nil || recovery.InstanceID == app.Active.InstanceID || recovery.Previous != app.Active || recovery.Generation != app.Desired.Generation {
		t.Fatalf("wrong persisted replacement identity: %+v, %v", recovery, err)
	}
	encoded, err := json.Marshal(recovery)
	if err != nil || strings.Contains(string(encoded), recovery.Token) {
		t.Fatalf("recovery leaked its claim: %v", err)
	}
	if _, err := store.Create(ctx, app.Desired.ProjectID); !errors.Is(err, ErrAlreadyQueued) {
		t.Fatalf("deployment entered a recovering project's slot: %v", err)
	}
	recovery, target := recoveryStoreTestReady(t, ctx, store, recovery)
	changed := target
	changed.HostPort++
	if _, err := store.BeginRecoveryActivation(ctx, recovery, changed.ContainerID, changed.HostPort); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("activation retry replaced its saved target: %v", err)
	}
	taken, err := store.TakeRecovery(ctx, recovery)
	if err != nil || taken.Token == recovery.Token {
		t.Fatalf("recovery takeover did not fence the old claim: %v", err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("old owner modified taken recovery: %v", err)
	}
	complete, err := store.ConfirmRecovery(ctx, taken, target)
	if err != nil || complete.Status != RecoveryComplete || complete.Token != "" || complete.FinishedAt == nil {
		t.Fatalf("recovery confirmation: %+v, %v", complete, err)
	}
	if _, err := store.ConfirmRecovery(ctx, taken, target); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("released recovery claim confirmed again: %v", err)
	}
	if _, err := store.NextRecovery(ctx); !errors.Is(err, ErrNoRecovery) {
		t.Fatalf("completed recovery retained the pending slot: %v", err)
	}
	current, err := store.GetManagedApp(ctx, app.Desired.ProjectID)
	if err != nil || current.Active != target || current.Desired.Generation != app.Desired.Generation || current.Instance.ID != recovery.InstanceID {
		t.Fatalf("recovered current app: %+v, %v", current, err)
	}
	assertDeploymentEqual(t, current.Deployment, original)
	intent, err := store.GetActivation(ctx, original.ID)
	if err != nil || !reflect.DeepEqual(intent, originalIntent) {
		t.Fatalf("recovery rewrote deployment activation history: %+v, %v", intent, err)
	}
	if _, err := store.RecordManagedInstance(ctx, app, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("stale route observation survived recovery: %v", err)
	}
	claim, _, next := activationStoreTestCandidate(t, ctx, pool, app.Desired.ProjectID, 'c', 32103, true)
	nextIntent, err := store.BeginActivation(ctx, claim, next.ContainerID, next.HostPort)
	if err != nil || nextIntent.Previous == nil || *nextIntent.Previous != target {
		t.Fatalf("new deployment forgot the recovered previous binding: %+v, %v", nextIntent, err)
	}
	if _, err := store.AbortActivation(ctx, claim, &target, "Previous route was restored."); err != nil {
		t.Fatal(err)
	}
	activationStoreTestActive(t, ctx, store, app.Desired.ProjectID, target)
	if failedReplacement, err := store.GetManagedApp(ctx, app.Desired.ProjectID); err != nil || failedReplacement.Desired.DeploymentID != original.ID ||
		failedReplacement.Desired.Generation != app.Desired.Generation {
		t.Fatalf("failed replacement changed desired release: %+v, %v", failedReplacement, err)
	}
}

func TestRecoveryFailureRequiresCleanupAndPersistsRetryBackoff(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	app := recoveryStoreTestApp(t, ctx, pool)
	if _, err := store.RecordManagedInstance(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AbortRecovery(ctx, recovery, app.Active, "Recovery was interrupted."); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("aborted without proving candidate absence: %v", err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, nil); err != nil {
		t.Fatal(err)
	}
	failed, err := store.AbortRecovery(ctx, recovery, app.Active, "Recovery was interrupted.")
	if err != nil || failed.Status != RecoveryFailed || failed.FailureReason == nil || failed.Token != "" {
		t.Fatalf("failed recovery not retained: %+v, %v", failed, err)
	}
	current, err := store.GetManagedApp(ctx, app.Desired.ProjectID)
	if err != nil || current.Desired.RetryAfter == nil || !current.Desired.RetryAfter.After(time.Now()) || current.Active != app.Active {
		t.Fatalf("recovery failed without persistent backoff: %+v, %v", current, err)
	}
	assertDeploymentEqual(t, current.Deployment, app.Deployment)
	if _, err := store.BeginRecovery(ctx, current); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("ignored recovery backoff: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE desired_apps SET retry_after = now() - interval '1 second' WHERE project_id = $1`, app.Desired.ProjectID); err != nil {
		t.Fatal(err)
	}
	next, err := store.BeginRecovery(ctx, current)
	if err != nil || next.ID == recovery.ID || next.InstanceID == recovery.InstanceID {
		t.Fatalf("expired backoff did not permit a fresh attempt: %+v, %v", next, err)
	}
}

func TestRecoveryAcceptsObservedPortDriftAndRejectsIdentityOrGenerationDrift(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	app := recoveryStoreTestApp(t, ctx, pool)
	wrong := Observation{ContainerID: strings.Repeat("f", 64), Status: "running", Running: true, HostPort: app.Active.HostPort + 1}
	if _, err := store.RecordManagedInstance(ctx, app, &wrong); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("different CID replaced active observation: %v", err)
	}
	wrong.ContainerID = app.Active.ContainerID
	if _, err := store.RecordManagedInstance(ctx, app, &wrong); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, app)
	if err != nil {
		t.Fatalf("confirmed running-port drift did not permit recovery: %v", err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, &Observation{ContainerID: strings.Repeat("b", 64), Status: "created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, &Observation{ContainerID: strings.Repeat("c", 64), Status: "created"}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("recovery replaced pinned Docker identity: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE desired_apps SET generation = generation + 1 WHERE project_id = $1`, app.Desired.ProjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("old generation mutated recovery: %v", err)
	}
	if _, err := store.TakeRecovery(ctx, recovery); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("took recovery for an obsolete desired generation: %v", err)
	}
}

func TestDeploymentCreationAndRecoveryShareOneProjectSlot(t *testing.T) {
	for range 5 {
		pool, _ := newDeploymentStoreTestDatabase(t)
		store := NewStore(pool)
		ctx := t.Context()
		app := recoveryStoreTestApp(t, ctx, pool)
		if _, err := store.RecordManagedInstance(ctx, app, nil); err != nil {
			t.Fatal(err)
		}
		start, result := make(chan struct{}), make(chan error, 2)
		go func() { <-start; _, err := store.Create(ctx, app.Desired.ProjectID); result <- err }()
		go func() { <-start; _, err := store.BeginRecovery(ctx, app); result <- err }()
		close(start)
		wins, conflicts := 0, 0
		for range 2 {
			switch err := <-result; {
			case err == nil:
				wins++
			case errors.Is(err, ErrAlreadyQueued), errors.Is(err, ErrInvalidTransition):
				conflicts++
			default:
				t.Fatalf("unexpected competing-operation result: %v", err)
			}
		}
		if wins != 1 || conflicts != 1 {
			t.Fatalf("deployment and recovery winners=%d conflicts=%d", wins, conflicts)
		}
	}
}

func recoveryStoreTestApp(t *testing.T, ctx context.Context, pool *pgxpool.Pool) ManagedApp {
	t.Helper()
	store := NewStore(pool)
	claim, _, target := activationStoreTestCandidate(t, ctx, pool, "", 'a', 32101, true)
	if _, err := store.BeginActivation(ctx, claim, target.ContainerID, target.HostPort); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmActivation(ctx, claim, target); err != nil {
		t.Fatal(err)
	}
	app, err := store.GetManagedApp(ctx, claim.ProjectID)
	if err != nil || app.Desired.DeploymentID != claim.ID || !app.Desired.Running || app.Desired.InstanceCount != 1 || app.Desired.Generation != 1 {
		t.Fatalf("activation did not save desired state: %+v, %v", app, err)
	}
	return app
}

func recoveryStoreTestReady(t *testing.T, ctx context.Context, store *PostgresStore, recovery Recovery) (Recovery, RouteBinding) {
	t.Helper()
	ready := recoveryStoreTestHealthReady(t, ctx, store, recovery)
	containerID := strings.Repeat("b", 64)
	activating, err := store.BeginRecoveryActivation(ctx, ready, containerID, 32102)
	if err != nil || activating.Target == nil {
		t.Fatalf("recovery did not persist activation target: %+v, %v", activating, err)
	}
	return activating, *activating.Target
}

func recoveryStoreTestHealthReady(t *testing.T, ctx context.Context, store *PostgresStore, recovery Recovery) Recovery {
	t.Helper()
	containerID := strings.Repeat("b", 64)
	if _, err := store.RecordRecoveryInstance(ctx, recovery, &Observation{ContainerID: containerID, Status: "created"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, &Observation{ContainerID: containerID, Status: "running", Running: true, HostPort: 32102}); err != nil {
		t.Fatal(err)
	}
	health, err := store.BeginRecoveryHealthCheck(ctx, recovery)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := store.RecordRecoveryReadiness(ctx, health, ReadinessObservation{ContainerID: containerID, HostPort: 32102, Passed: true,
		Attempts: 1, StatusCode: 200, CheckedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	return ready
}
