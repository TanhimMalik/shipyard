//go:build integration

package deployments

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEventsFollowActualTransitionsAndIdempotentRetries(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	claim, candidate, target := activationStoreTestCandidate(t, ctx, pool, "", 'a', 32101, true)
	if _, err := store.BeginActivation(ctx, claim, target.ContainerID, target.HostPort); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmActivation(ctx, claim, target); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEvents(ctx, claim.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"DEPLOYMENT_CREATED", "SOURCE_FETCH_STARTED", "SOURCE_FETCH_COMPLETED", "BUILD_STARTED", "BUILD_COMPLETED",
		"INSTANCE_STARTING", "INSTANCE_STARTED", "HEALTH_CHECK_STARTED", "HEALTH_CHECK_PASSED", "ACTIVATION_STARTED", "ROUTE_ACTIVATED"}
	if got := eventTestKinds(events); !slices.Equal(got, want) {
		t.Fatalf("wrong lifecycle events: %v", got)
	}
	last, _ := strconv.ParseInt(events[len(events)-1].ID, 10, 64)
	if after, err := store.ListEvents(ctx, claim.ID, last, 100); err != nil || len(after) != 0 {
		t.Fatalf("cursor replay repeated events: %v %v", after, err)
	}
	app, err := store.GetManagedApp(ctx, claim.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordManagedInstance(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	ready, recovered := recoveryStoreTestReady(t, ctx, store, recovery)
	if _, err := store.ConfirmRecovery(ctx, ready, recovered); err != nil {
		t.Fatal(err)
	}
	recoveryEvents, err := store.ListEvents(ctx, claim.ID, last, 100)
	if err != nil || !slices.Equal(eventTestKinds(recoveryEvents), []string{"INSTANCE_RECOVERY_STARTED", "INSTANCE_RECOVERED"}) {
		t.Fatalf("recovery events = %v, %v", eventTestKinds(recoveryEvents), err)
	}
	status, err := store.ProjectStatus(ctx, claim.ProjectID)
	if err != nil || status.Active == nil || *status.Active != recovered || status.Desired == nil || len(status.Instances) != 2 || status.Instances[0].ID != recovered.InstanceID || status.Recovery == nil || status.Recovery.Status != RecoveryComplete {
		t.Fatalf("project status lost runtime roles: %+v, %v", status, err)
	}
	encoded, err := json.Marshal(status)
	if err != nil || strings.Contains(string(encoded), recovery.Token) {
		t.Fatalf("status leaked private recovery claim: %v", err)
	}
	preserved, err := store.Get(ctx, claim.ID)
	if err != nil || preserved.InstanceID == nil || *preserved.InstanceID != *candidate.InstanceID {
		t.Fatal("event observation changed initial deployment history")
	}
	overview, err := store.Overview(ctx)
	if err != nil || overview.ProjectCount != 1 || overview.ObservedRunningCount != 1 || overview.UnfinishedCount != 0 || overview.AttentionCount != 0 || len(overview.RecentDeployments) != 1 {
		t.Fatalf("wrong overview: %+v, %v", overview, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE runtime_instances SET observed_at=now()-interval '1 minute' WHERE id=$1`, recovered.InstanceID); err != nil {
		t.Fatal(err)
	}
	stale, err := store.Overview(ctx)
	if err != nil || stale.ObservedRunningCount != 0 || stale.AttentionCount != 1 {
		t.Fatalf("stale runtime was reported as fresh running: %+v, %v", stale, err)
	}
}

func TestEventsRollbackWithStateAndDoNotDuplicateIdempotentWrites(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	project := createDeploymentTestProject(t, ctx, pool, "event-atomicity")
	queued, err := store.Create(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE deployments SET status='FETCHING_SOURCE', started_at=now(), claim_token=gen_random_uuid() WHERE id=$1`, queued.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEvents(ctx, queued.ID, 0, 100)
	if err != nil || !slices.Equal(eventTestKinds(events), []string{"DEPLOYMENT_CREATED"}) {
		t.Fatalf("rolled-back state left an event: %v, %v", eventTestKinds(events), err)
	}
	claim, err := store.ClaimNext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	for range 2 {
		if _, err := store.RecordSourceCommit(ctx, claim, sha); err != nil {
			t.Fatal(err)
		}
	}
	events, err = store.ListEvents(ctx, queued.ID, 0, 100)
	if err != nil || slices.Equal(eventTestKinds(events), []string{"DEPLOYMENT_CREATED"}) || len(events) != 3 {
		t.Fatalf("idempotent source write duplicated an event: %v, %v", eventTestKinds(events), err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE deployment_events ADD CONSTRAINT event_test_reject_created CHECK (kind <> 'DEPLOYMENT_CREATED') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	other := createDeploymentTestProject(t, ctx, pool, "event-reject")
	if _, err := store.Create(ctx, other.ID); err == nil {
		t.Fatal("creation succeeded without its required event")
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM deployments WHERE project_id=$1`, other.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("event failure committed deployment row: %d, %v", count, err)
	}
}

func TestFailedReplacementEventsLeaveActiveReleaseUnchanged(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	app := recoveryStoreTestApp(t, ctx, pool)
	claim, _, target := activationStoreTestCandidate(t, ctx, pool, app.Desired.ProjectID, 'c', 32103, true)
	if _, err := store.BeginActivation(ctx, claim, target.ContainerID, target.HostPort); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AbortActivation(ctx, claim, &app.Active, "Application route did not become ready."); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEvents(ctx, claim.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	kinds := eventTestKinds(events)
	if !slices.Contains(kinds, "HEALTH_CHECK_PASSED") || kinds[len(kinds)-1] != "DEPLOYMENT_FAILED" || slices.Contains(kinds, "ROUTE_ACTIVATED") {
		t.Fatalf("failed route invented successful activation: %v", kinds)
	}
	previousEvents, err := store.ListEvents(ctx, app.Deployment.ID, 0, 100)
	if err != nil || slices.Contains(eventTestKinds(previousEvents), "DEPLOYMENT_SUPERSEDED") {
		t.Fatalf("failed replacement superseded the healthy release: %v, %v", eventTestKinds(previousEvents), err)
	}
	overview, err := store.Overview(ctx)
	if err != nil || overview.ObservedRunningCount != 1 || overview.AttentionCount != 1 || overview.UnfinishedCount != 0 {
		t.Fatalf("failed replacement overview: %+v, %v", overview, err)
	}
	if _, err := store.RecordManagedInstance(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.BeginRecovery(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRecoveryInstance(ctx, recovery, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AbortRecovery(ctx, recovery, app.Active, "Recovery was interrupted before startup."); err != nil {
		t.Fatal(err)
	}
	previousEvents, err = store.ListEvents(ctx, app.Deployment.ID, 0, 100)
	kinds = eventTestKinds(previousEvents)
	if err != nil || !slices.Contains(kinds, "INSTANCE_RECOVERY_FAILED") || slices.Contains(kinds, "INSTANCE_RECOVERED") {
		t.Fatalf("failed recovery invented a recovered instance: %v, %v", kinds, err)
	}
}

func TestEventIDsCannotCommitAheadWithinOneDeployment(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store := NewStore(pool)
	ctx := t.Context()
	project := createDeploymentTestProject(t, ctx, pool, "event-ordering")
	deployment, err := store.Create(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx)
	if _, err := first.Exec(ctx, `SELECT append_deployment_event($1,'TEST_FIRST','First transaction.')`, deployment.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, `SELECT append_deployment_event($1,'TEST_SECOND','Second transaction.')`, deployment.ID)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("second event committed ahead of an unfinished event: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	before, err := store.ListEvents(ctx, deployment.ID, 0, 100)
	if err != nil || len(before) != 1 {
		t.Fatalf("uncommitted event visible: %v, %v", before, err)
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second event did not proceed after first commit")
	}
	events, err := store.ListEvents(ctx, deployment.ID, 0, 100)
	if err != nil || !slices.Equal(eventTestKinds(events), []string{"DEPLOYMENT_CREATED", "TEST_FIRST", "TEST_SECOND"}) {
		t.Fatalf("wrong committed event ordering: %v, %v", eventTestKinds(events), err)
	}
	if _, err := store.ListEvents(ctx, "00000000-0000-4000-8000-000000000099", 0, 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing deployment events = %v", err)
	}
}

func eventTestKinds(events []Event) []string {
	kinds := make([]string, 0, len(events))
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}
