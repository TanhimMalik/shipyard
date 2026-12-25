//go:build integration

package deployments

import (
	"errors"
	"testing"
)

func TestFailureOutputRequiresTheCurrentClaimAndSurvivesFailure(t *testing.T) {
	pool, _ := newDeploymentStoreTestDatabase(t)
	store, ctx := NewStore(pool), t.Context()
	project := createDeploymentTestProject(t, ctx, pool, "failure-output")
	queued, err := store.Create(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimNext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveFailureOutput(ctx, claim, "too early"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("saved output before a build started: %v", err)
	}
	if _, err := store.RecordSourceCommit(ctx, claim, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginBuild(ctx, claim); err != nil {
		t.Fatal(err)
	}
	stale := claim
	stale.Token = "00000000-0000-4000-8000-000000000099"
	if err := store.SaveFailureOutput(ctx, stale, "stale owner"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("stale claim saved output: %v", err)
	}
	if output, err := store.FailureOutput(ctx, queued.ID); err != nil || output != nil {
		t.Fatalf("output before failure = %v, %v", output, err)
	}
	if err := store.SaveFailureOutput(ctx, claim, "compile\x00 error \xff\n"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveFailureOutput(ctx, claim, " \n"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FailExecution(ctx, claim, StatusBuilding, "Image build failed."); err != nil {
		t.Fatal(err)
	}
	if output, err := store.FailureOutput(ctx, queued.ID); err != nil || output == nil || *output != "compile error \uFFFD" {
		t.Fatalf("saved output = %v, %v", output, err)
	}
	if err := store.SaveFailureOutput(ctx, claim, "late write"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("released claim replaced saved output: %v", err)
	}
	if _, err := store.FailureOutput(ctx, stale.Token); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown deployment output error = %v", err)
	}
}
