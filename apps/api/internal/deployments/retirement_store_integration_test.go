//go:build integration

package deployments

import (
	"errors"
	"strings"
	"testing"
)

func TestRetirementPreservesActiveAndPendingRecoveryInstances(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	old := recoveryStoreTestApp(t, ctx, pool)
	claim, _, target := activationStoreTestCandidate(t, ctx, pool, old.Desired.ProjectID, 'c', 32103, true)
	if _, err := store.BeginActivation(ctx, claim, target.ContainerID, target.HostPort); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmActivation(ctx, claim, target); err != nil {
		t.Fatal(err)
	}
	current, err := store.GetManagedApp(ctx, old.Desired.ProjectID)
	if err != nil || current.Desired.Generation != 2 {
		t.Fatalf("replacement did not advance desired generation: %+v, %v", current, err)
	}
	if _, err := store.RecordManagedInstance(ctx, old, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("old generation wrote current runtime: %v", err)
	}
	if due, err := store.ListRetirements(ctx); err != nil || len(due) != 0 {
		t.Fatalf("ignored retirement grace period: count=%d error=%v", len(due), err)
	}
	if _, err := pool.Exec(ctx, `UPDATE runtime_instances SET retire_after = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	due, err := store.ListRetirements(ctx)
	if err != nil || len(due) != 1 || due[0].Instance.ID != old.Active.InstanceID || due[0].Active != target {
		t.Fatalf("wrong retirement candidates: %+v, %v", due, err)
	}
	retirement := due[0]
	observed := Observation{ContainerID: old.Active.ContainerID, Status: "running", Running: true, HostPort: old.Active.HostPort}
	if _, err := store.RecordRetirementInstance(ctx, retirement, &observed); err != nil {
		t.Fatalf("running preflight observation failed: %v", err)
	}
	otherProject := createDeploymentTestProject(t, ctx, pool, "retirement-other-project")
	otherClaim, _, otherTarget := activationStoreTestCandidate(t, ctx, pool, otherProject.ID, 'd', 32104, true)
	if _, err := store.BeginActivation(ctx, otherClaim, otherTarget.ContainerID, otherTarget.HostPort); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmActivation(ctx, otherClaim, otherTarget); err != nil {
		t.Fatal(err)
	}
	forged := retirement
	forged.Deployment.ProjectID, forged.Active, forged.Generation = otherProject.ID, otherTarget, 1
	if _, err := store.RecordRetirementInstance(ctx, forged, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("retirement used another project's lock: %v", err)
	}
	wrong := retirement
	wrong.Generation++
	if _, err := store.RecordRetirementInstance(ctx, wrong, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("retirement ignored changed generation: %v", err)
	}
	wrong = Retirement{Deployment: current.Deployment, Instance: current.Instance, Active: current.Active, Generation: current.Desired.Generation}
	if _, err := store.RecordRetirementInstance(ctx, wrong, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("retired the currently active instance: %v", err)
	}
	if _, err := store.RecordManagedInstance(ctx, current, nil); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, current)
	if err != nil {
		t.Fatal(err)
	}
	if due, err := store.ListRetirements(ctx); err != nil || len(due) != 0 {
		t.Fatalf("retirement ignored pending recovery: count=%d error=%v", len(due), err)
	}
	if _, err := store.RecordRetirementInstance(ctx, retirement, nil); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("stale retirement snapshot ignored recovery: %v", err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AbortRecovery(ctx, recovery, current.Active, "Recovery was interrupted."); err != nil {
		t.Fatal(err)
	}
	observed.Status, observed.Running, observed.HostPort = "exited", false, 0
	stopped, err := store.RecordRetirementInstance(ctx, retirement, &observed)
	if err != nil || stopped.Running == nil || *stopped.Running || stopped.AbsentAt != nil {
		t.Fatalf("wrong stopped retirement observation: %+v, %v", stopped, err)
	}
	absent, err := store.RecordRetirementInstance(ctx, retirement, nil)
	if err != nil || absent.AbsentAt == nil || absent.ContainerID == nil || *absent.ContainerID != old.Active.ContainerID {
		t.Fatalf("retirement lost pinned history: %+v, %v", absent, err)
	}
	if due, err := store.ListRetirements(ctx); err != nil || len(due) != 0 {
		t.Fatalf("retired instance remained eligible: count=%d error=%v", len(due), err)
	}
	oldHistory, err := store.Get(ctx, old.Deployment.ID)
	if err != nil || oldHistory.Status != StatusSuperseded || oldHistory.FinishedAt == nil || !oldHistory.FinishedAt.Equal(*old.Deployment.FinishedAt) {
		t.Fatalf("retirement rewrote deployment history: %+v, %v", oldHistory, err)
	}
}

func TestRecoveryCannotBeginActivationAfterObservedAbsence(t *testing.T) {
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
	ready := recoveryStoreTestHealthReady(t, ctx, store, recovery)
	if _, err := store.RecordRecoveryInstance(ctx, ready, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginRecoveryActivation(ctx, ready, strings.Repeat("b", 64), 32102); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("began activation after a previously ready candidate disappeared: %v", err)
	}
}

func TestRecoveryReadinessRequiresItsPinnedObservedContainer(t *testing.T) {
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
	if _, err := store.BeginRecoveryHealthCheck(ctx, recovery); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("health checking began without observed running container: %v", err)
	}
	activating, target := recoveryStoreTestReady(t, ctx, store, recovery)
	if _, err := store.RecordRecoveryInstance(ctx, activating, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmRecovery(ctx, activating, target); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("confirmed a missing recovery target: %v", err)
	}
	if _, err := store.AbortRecovery(ctx, activating, app.Active, "Recovery target disappeared."); err != nil {
		t.Fatal(err)
	}
	failed, err := store.GetRecovery(ctx, recovery.ID)
	if err != nil || failed.Status != RecoveryFailed || failed.Target == nil || *failed.Target != target ||
		failed.ReadinessPassed == nil || !*failed.ReadinessPassed || failed.ReadinessStatusCode == nil || *failed.ReadinessStatusCode != 200 {
		t.Fatalf("failed recovery lost its point-in-time readiness and target: %+v, %v", failed, err)
	}
}
