package executor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/health"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
)

func TestReconcilerCleansKnownFailuresAfterRestoringPreviousRoute(t *testing.T) {
	for _, at := range []string{"readiness", "proxy", "start", "missing image"} {
		t.Run(at, func(t *testing.T) {
			f := newReconcileFixture(t)
			switch at {
			case "readiness":
				f.fail[at] = health.ErrNotReady
			case "proxy":
				f.fail[at] = routing.ErrNotObserved
			case "start":
				f.fail[at] = errors.New("private startup detail")
			case "missing image":
				f.fail["create"] = errdefs.ErrNotFound
			}
			if err := f.worker.maintain(t.Context()); err != nil || !f.aborted || f.confirmed || f.pending {
				t.Fatalf("known failure was not aborted: stage=%s aborted=%t pending=%t error=%v", at, f.aborted, f.pending, err)
			}
			if f.instances[f.recovery.InstanceID].AbsentAt == nil || f.app.Active != f.recovery.Previous ||
				f.routes.bindings[f.app.Active.ProjectID] != routing.Binding(f.app.Active) {
				t.Fatal("failed recovery lost the previous binding or candidate absence")
			}
		})
	}
}

func TestReconcilerResolvesInterruptedRecoveryFromObservedRoute(t *testing.T) {
	for _, stage := range []string{deployments.RecoveryStarting, deployments.RecoveryHealthChecking, deployments.RecoveryActivating} {
		for _, published := range []bool{false, true} {
			if published && stage != deployments.RecoveryActivating {
				continue
			}
			t.Run(stage+map[bool]string{false: "/previous", true: "/target"}[published], func(t *testing.T) {
				f := newReconcileFixture(t)
				f.pending, f.recovery.Status = true, stage
				id, port, passed := strings.Repeat("b", 64), 32124, true
				candidate := runtime.Instance{ID: id, Status: "running", Running: true, HostPort: port}
				f.runtime[f.recovery.InstanceID] = candidate
				reconcileStore{f: f}.observe(f.recovery.InstanceID, runtimeObservation(candidate))
				if stage == deployments.RecoveryActivating {
					f.recovery.ReadinessPassed = &passed
					f.recovery.Target = &deployments.RouteBinding{ProjectID: f.recovery.ProjectID, DeploymentID: f.recovery.DeploymentID,
						InstanceID: f.recovery.InstanceID, ContainerID: id, HostPort: port}
				}
				if published {
					f.routes.bindings[f.recovery.ProjectID] = routing.Binding(*f.recovery.Target)
				}
				oldToken := f.recovery.Token
				if err := f.worker.recoverInstances(t.Context()); err != nil || f.pending || f.confirmed != published || f.aborted == published || f.recovery.Token == oldToken {
					t.Fatalf("interrupted recovery was not resolved: published=%t confirmed=%t aborted=%t error=%v", published, f.confirmed, f.aborted, err)
				}
				if published && len(f.stopped) != 0 {
					t.Fatal("stopped the recovered active candidate")
				}
			})
		}
	}
}

func TestRecoveryTakeoverWaitsForCoordinatorCancellation(t *testing.T) {
	f := newReconcileFixture(t)
	f.pending = true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.routes.withActivation = func(context.Context, func(context.Context) error) error {
		cancel()
		return context.Canceled
	}
	oldToken := f.recovery.Token
	if err := f.worker.recoverInstances(ctx); !errors.Is(err, context.Canceled) || f.recovery.Token != oldToken || len(f.stopped) != 0 || !f.pending {
		t.Fatalf("canceled coordinator waiter took recovery ownership: %v", err)
	}
}

func TestInterruptedRecoveryPreservesInconsistentTargetContainerIdentity(t *testing.T) {
	for _, missing := range []bool{false, true} {
		f := newReconcileFixture(t)
		f.pending, f.recovery.Status = true, deployments.RecoveryActivating
		passed := true
		f.recovery.ReadinessPassed = &passed
		f.recovery.Target = &deployments.RouteBinding{ProjectID: f.recovery.ProjectID, DeploymentID: f.recovery.DeploymentID,
			InstanceID: f.recovery.InstanceID, ContainerID: strings.Repeat("b", 64), HostPort: 32124}
		instance := f.instances[f.recovery.InstanceID]
		if !missing {
			wrong := strings.Repeat("c", 64)
			instance.ContainerID = &wrong
		}
		f.instances[instance.ID] = instance
		if err := f.worker.recoverInstances(t.Context()); err == nil || !f.pending || f.aborted || f.confirmed || len(f.stopped) != 0 || len(f.removed) != 0 {
			t.Fatalf("inconsistent target identity was acted on: missing=%t error=%v", missing, err)
		}
	}
}

func TestRecoveryTakeoverDoesNotSpinOnAnUnchangedConflict(t *testing.T) {
	for _, readFails := range []bool{false, true} {
		f := newReconcileFixture(t)
		f.pending = true
		f.fail["take"] = deployments.ErrInvalidTransition
		uncertain := errors.New("private conflicting recovery lookup")
		if readFails {
			f.fail["get recovery"] = uncertain
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := f.worker.recoverInstances(ctx)
		cancel()
		if err == nil || errors.Is(err, context.DeadlineExceeded) || !f.pending || f.aborted || len(f.stopped) != 0 {
			t.Fatalf("unchanged takeover conflict did not halt safely: %v", err)
		}
		if readFails && !errors.Is(err, uncertain) {
			t.Fatalf("conflict reread uncertainty was lost: %v", err)
		}
	}
}

func TestRetirementRequiresVerifiedActiveTrafficAndProtectedIdentityChecks(t *testing.T) {
	for _, at := range []string{"healthy", "unhealthy", "unknown proxy", "changed active", "active candidate", "database grace elapsed", "storage changed"} {
		t.Run(at, func(t *testing.T) {
			f := newReconcileFixture(t)
			old := f.app
			if err := f.worker.maintain(t.Context()); err != nil {
				t.Fatal(err)
			}
			due := time.Now().Add(-time.Second)
			old.Instance.RetireAfter = &due
			retirement := deployments.Retirement{Deployment: old.Deployment, Instance: old.Instance, Active: f.app.Active, Generation: f.app.Desired.Generation}
			original := f.runtime[old.Active.InstanceID]
			original.Status, original.Running, original.HostPort = "running", true, old.Active.HostPort
			f.runtime[old.Active.InstanceID] = original
			f.confirmed, f.verified = false, false
			switch at {
			case "unhealthy":
				f.fail["proxy"] = routing.ErrNotObserved
			case "unknown proxy":
				f.fail["proxy"] = errors.New("private proxy error")
			case "changed active":
				retirement.Generation++
			case "active candidate":
				retirement.Instance = f.app.Instance
				retirement.Instance.RetireAfter = &due
			case "database grace elapsed":
				// ListRetirements and RecordRetirementInstance use PostgreSQL's
				// clock. The worker's host can lag behind that database clock.
				future := time.Now().Add(time.Hour)
				retirement.Instance.RetireAfter = &future
			case "storage changed":
				f.fail["retirement observation"] = deployments.ErrInvalidTransition
			}
			err := f.routes.WithActivation(t.Context(), func(ctx context.Context) error { return f.worker.retireInstance(ctx, retirement) })
			wantError := at == "unknown proxy" || at == "active candidate" || at == "storage changed"
			if (err != nil) != wantError {
				t.Fatalf("unexpected retirement result at %s: %v", at, err)
			}
			if at == "healthy" || at == "database grace elapsed" {
				if len(f.stopped) != 1 || f.stopped[0] != old.Active.ContainerID || len(f.removed) != 1 || f.instances[old.Active.InstanceID].AbsentAt == nil {
					t.Fatal("did not stop/remove/record absence for the old pinned instance")
				}
			} else if len(f.stopped) != 0 || len(f.removed) != 0 {
				t.Fatalf("retirement acted before safety checks at %s", at)
			}
			if _, exists := f.runtime[f.app.Active.InstanceID]; !exists {
				t.Fatal("retirement removed the active container")
			}
		})
	}
}
