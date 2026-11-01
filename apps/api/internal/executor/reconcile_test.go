package executor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/health"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
)

type reconcileFixture struct {
	t                           *testing.T
	worker                      *Worker
	app                         deployments.ManagedApp
	recovery                    deployments.Recovery
	instances                   map[string]deployments.RuntimeInstance
	runtime                     map[string]runtime.Instance
	routes                      *testRoutes
	pending, confirmed, aborted bool
	guarded, verified, restored bool
	stopped, removed            []string
	fail                        map[string]error
}

type reconcileStore struct {
	maintenanceStore
	f *reconcileFixture
}

func newReconcileFixture(t *testing.T) *reconcileFixture {
	t.Helper()
	claim := workerTestClaim()
	d := claim.Deployment
	image := workerTestImage(d.ID)
	sha, oldID, oldCID := strings.Repeat("a", 40), "00000000-0000-4000-8000-000000000071", strings.Repeat("a", 64)
	d.Status, d.ImageReference, d.ImageID, d.CommitSHA, d.InstanceID = deployments.StatusRunning, &image.Reference, &image.ID, &sha, &oldID
	passed, running, port := true, true, 32123
	d.ReadinessPassed = &passed
	instance := deployments.RuntimeInstance{ID: oldID, DeploymentID: d.ID, ContainerID: &oldCID, Running: &running, HostPort: &port}
	active := deployments.RouteBinding{ProjectID: d.ProjectID, DeploymentID: d.ID, InstanceID: oldID, ContainerID: oldCID, HostPort: port}
	f := &reconcileFixture{t: t, instances: map[string]deployments.RuntimeInstance{oldID: instance}, runtime: map[string]runtime.Instance{}, fail: map[string]error{}}
	f.app = deployments.ManagedApp{Desired: deployments.DesiredApp{ProjectID: d.ProjectID, DeploymentID: d.ID, Running: true, InstanceCount: 1, Generation: 1}, Deployment: d, Active: active, Instance: instance}
	f.recovery = deployments.Recovery{ID: "00000000-0000-4000-8000-000000000072", ProjectID: d.ProjectID, DeploymentID: d.ID,
		InstanceID: "00000000-0000-4000-8000-000000000073", Token: "recovery-token", Generation: 1, Previous: active, Status: deployments.RecoveryStarting}
	f.instances[f.recovery.InstanceID] = deployments.RuntimeInstance{ID: f.recovery.InstanceID, DeploymentID: d.ID}
	f.runtime[oldID] = runtime.Instance{ID: oldCID, Status: "exited"}
	f.routes = &testRoutes{bindings: map[string]routing.Binding{d.ProjectID: routing.Binding(active)}}
	f.routes.withActivation = func(ctx context.Context, operation func(context.Context) error) error {
		if f.guarded {
			t.Fatal("reentered recovery coordinator")
		}
		f.guarded = true
		defer func() { f.guarded = false }()
		return operation(ctx)
	}
	f.worker = &Worker{maintenance: reconcileStore{f: f}, routes: f.routes,
		store: testStore{instance: func(_ context.Context, id string) (deployments.RuntimeInstance, error) { return f.instances[id], nil }},
		runtime: testRuntime{
			create: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
				if !f.pending || !f.guarded || spec.InstanceID != f.recovery.InstanceID || spec.ContainerID != "" || spec.ImageID != *d.ImageID || spec.CommitSHA != *d.CommitSHA {
					t.Fatal("Docker create preceded a persisted intent or changed the desired image")
				}
				if err := f.fail["create"]; err != nil {
					return runtime.Instance{}, err
				}
				got := runtime.Instance{ID: strings.Repeat("b", 64), Status: "created", ImageID: spec.ImageID}
				f.runtime[spec.InstanceID] = got
				return got, nil
			},
			start: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
				got := f.runtime[spec.InstanceID]
				got.Status, got.Running, got.HostPort = "running", true, 32124
				f.runtime[spec.InstanceID] = got
				return got, f.fail["start"]
			},
			inspect: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
				if err := f.fail["inspect"]; err != nil {
					return runtime.Instance{}, err
				}
				got, found := f.runtime[spec.InstanceID]
				if !found {
					return runtime.Instance{}, runtime.ErrNotFound
				}
				if spec.ContainerID != "" && got.ID != spec.ContainerID {
					t.Fatal("inspected a different pinned container")
				}
				return got, nil
			},
			stop: func(_ context.Context, spec runtime.Spec) (runtime.Instance, error) {
				if !f.guarded || spec.ContainerID == f.app.Active.ContainerID || !f.restored && !f.verified {
					t.Fatal("stopped an unverified or active container")
				}
				f.stopped = append(f.stopped, spec.ContainerID)
				got := f.runtime[spec.InstanceID]
				got.Status, got.Running, got.HostPort = "exited", false, 0
				f.runtime[spec.InstanceID] = got
				return got, f.fail["stop"]
			},
			remove: func(_ context.Context, spec runtime.Spec) error {
				if spec.ContainerID == f.app.Active.ContainerID || f.instances[spec.InstanceID].Running == nil || *f.instances[spec.InstanceID].Running {
					t.Fatal("removed an active or unrecorded stopped container")
				}
				f.removed = append(f.removed, spec.ContainerID)
				delete(f.runtime, spec.InstanceID)
				return f.fail["remove"]
			},
		}, readiness: probeFunc(func(_ context.Context, target health.Target) (health.Result, error) {
			return health.Result{Attempts: 1, StatusCode: 200, CheckedAt: time.Now().UTC()}, f.fail["readiness"]
		}),
		verifier: testVerifier{ready: func(ctx context.Context, binding routing.Binding, path string) error {
			current, err := f.routes.Get(ctx, binding.ProjectID)
			if err != nil || current != binding || path != d.HealthPath {
				t.Fatal("verified a different route")
			}
			f.verified = true
			return f.fail["proxy"]
		}, restored: func(ctx context.Context, projectID string, binding *routing.Binding) error {
			current, err := f.routes.Get(ctx, projectID)
			if binding == nil || err != nil || current != *binding {
				t.Fatal("did not restore the previous route")
			}
			f.restored = true
			return f.fail["restore"]
		}},
	}
	return f
}

func (s reconcileStore) ListManagedApps(context.Context) ([]deployments.ManagedApp, error) {
	return []deployments.ManagedApp{s.f.app}, nil
}
func (s reconcileStore) GetManagedApp(context.Context, string) (deployments.ManagedApp, error) {
	return s.f.app, s.f.fail["managed"]
}
func (s reconcileStore) BeginRecovery(context.Context, deployments.ManagedApp) (deployments.Recovery, error) {
	if err := s.f.fail["begin"]; err != nil {
		return deployments.Recovery{}, err
	}
	s.f.pending = true
	return s.f.recovery, nil
}
func (s reconcileStore) NextRecovery(context.Context) (deployments.Recovery, error) {
	if !s.f.pending {
		return deployments.Recovery{}, deployments.ErrNoRecovery
	}
	return s.f.recovery, nil
}
func (s reconcileStore) TakeRecovery(context.Context, deployments.Recovery) (deployments.Recovery, error) {
	if !s.f.guarded {
		s.f.t.Fatal("recovery claim taken before coordinator ownership")
	}
	if err := s.f.fail["take"]; err != nil {
		return deployments.Recovery{}, err
	}
	s.f.recovery.Token = "new-recovery-token"
	return s.f.recovery, nil
}
func (s reconcileStore) GetRecovery(context.Context, string) (deployments.Recovery, error) {
	return s.f.recovery, s.f.fail["get recovery"]
}
func (s reconcileStore) RecordManagedInstance(_ context.Context, _ deployments.ManagedApp, observed *deployments.Observation) (deployments.RuntimeInstance, error) {
	got := s.observe(s.f.app.Active.InstanceID, observed)
	s.f.app.Instance = got
	return got, s.f.fail["managed observation"]
}
func (s reconcileStore) RecordRecoveryInstance(_ context.Context, claim deployments.Recovery, observed *deployments.Observation) (deployments.RuntimeInstance, error) {
	return s.observe(claim.InstanceID, observed), s.f.fail["candidate observation"]
}
func (s reconcileStore) observe(id string, observed *deployments.Observation) deployments.RuntimeInstance {
	instance := s.f.instances[id]
	if observed == nil {
		now := time.Now().UTC()
		instance.AbsentAt = &now
	} else {
		instance.ContainerID, instance.ObservedStatus, instance.Running, instance.HostPort = &observed.ContainerID, &observed.Status, &observed.Running, &observed.HostPort
		instance.AbsentAt = nil
	}
	s.f.instances[id] = instance
	return instance
}
func (s reconcileStore) BeginRecoveryHealthCheck(context.Context, deployments.Recovery) (deployments.Recovery, error) {
	s.f.recovery.Status = deployments.RecoveryHealthChecking
	return s.f.recovery, nil
}
func (s reconcileStore) RecordRecoveryReadiness(_ context.Context, _ deployments.Recovery, observed deployments.ReadinessObservation) (deployments.Recovery, error) {
	s.f.recovery.ReadinessPassed = &observed.Passed
	return s.f.recovery, nil
}
func (s reconcileStore) BeginRecoveryActivation(_ context.Context, claim deployments.Recovery, id string, port int) (deployments.Recovery, error) {
	if claim.ReadinessPassed == nil || !*claim.ReadinessPassed {
		s.f.t.Fatal("published before passed readiness")
	}
	s.f.recovery.Status = deployments.RecoveryActivating
	s.f.recovery.Target = &deployments.RouteBinding{ProjectID: claim.ProjectID, DeploymentID: claim.DeploymentID, InstanceID: claim.InstanceID, ContainerID: id, HostPort: port}
	return s.f.recovery, nil
}
func (s reconcileStore) ConfirmRecovery(_ context.Context, claim deployments.Recovery, target deployments.RouteBinding) (deployments.Recovery, error) {
	if err := s.f.fail["confirm"]; err != nil {
		return deployments.Recovery{}, err
	}
	if !s.f.guarded || !s.f.verified || !s.f.pending || claim.Target == nil || *claim.Target != target || len(s.f.stopped) != 0 {
		s.f.t.Fatal("confirmed an unverified or cleaned candidate")
	}
	s.f.pending, s.f.confirmed = false, true
	s.f.recovery.Status = deployments.RecoveryComplete
	s.f.app.Active, s.f.app.Instance = target, s.f.instances[target.InstanceID]
	return s.f.recovery, nil
}
func (s reconcileStore) AbortRecovery(_ context.Context, claim deployments.Recovery, previous deployments.RouteBinding, reason string) (deployments.Recovery, error) {
	if !s.f.guarded || !s.f.restored || previous != claim.Previous || s.f.instances[claim.InstanceID].AbsentAt == nil || reason == "" {
		s.f.t.Fatal("aborted without verified restoration and candidate absence")
	}
	s.f.pending, s.f.aborted = false, true
	s.f.recovery.Status = deployments.RecoveryFailed
	return s.f.recovery, nil
}
func (s reconcileStore) ListRetirements(context.Context) ([]deployments.Retirement, error) {
	return nil, nil
}
func (s reconcileStore) RecordRetirementInstance(_ context.Context, expected deployments.Retirement, observed *deployments.Observation) (deployments.RuntimeInstance, error) {
	return s.observe(expected.Instance.ID, observed), s.f.fail["retirement observation"]
}

func TestReconcilerRestoresDesiredImageInFreshInstance(t *testing.T) {
	for _, drift := range []string{"exited", "missing", "port changed"} {
		t.Run(drift, func(t *testing.T) {
			f := newReconcileFixture(t)
			original := f.app.Deployment.InstanceID
			if drift == "missing" {
				delete(f.runtime, f.app.Active.InstanceID)
			}
			if drift == "port changed" {
				old := f.runtime[f.app.Active.InstanceID]
				old.Status, old.Running, old.HostPort = "running", true, f.app.Active.HostPort+10
				f.runtime[f.app.Active.InstanceID] = old
			}
			if err := f.worker.maintain(t.Context()); err != nil || !f.confirmed || f.aborted || len(f.stopped) != 0 {
				t.Fatalf("desired instance was not restored: confirmed=%t aborted=%t error=%v", f.confirmed, f.aborted, err)
			}
			if *f.app.Deployment.InstanceID != *original || f.app.Active.InstanceID == *original || f.app.Active.DeploymentID != f.app.Deployment.ID {
				t.Fatal("recovery rewrote original deployment history or reused the old instance")
			}
		})
	}
}

func TestReconcilerLeavesRunningCandidateAndForeignRouteAlone(t *testing.T) {
	for _, situation := range []string{"healthy", "foreign route", "retry delay"} {
		t.Run(situation, func(t *testing.T) {
			f := newReconcileFixture(t)
			if situation == "healthy" {
				old := f.runtime[f.app.Active.InstanceID]
				old.Status, old.Running, old.HostPort = "running", true, f.app.Active.HostPort
				f.runtime[f.app.Active.InstanceID] = old
			} else if situation == "foreign route" {
				foreign := routing.Binding(f.app.Active)
				foreign.InstanceID = "00000000-0000-4000-8000-000000000099"
				f.routes.bindings[f.app.Active.ProjectID] = foreign
			} else {
				f.fail["begin"] = deployments.ErrInvalidTransition
			}
			err := f.worker.maintain(t.Context())
			if (err != nil) != (situation == "foreign route") || f.pending || f.confirmed || f.aborted || len(f.stopped) != 0 {
				t.Fatalf("unexpected reconciliation mutation: situation=%s error=%v", situation, err)
			}
		})
	}
}

func TestReconcilerPreservesUncertainRecoveryOutcomes(t *testing.T) {
	for _, at := range []string{"inspect", "create", "candidate observation", "readiness", "confirm", "restore"} {
		t.Run(at, func(t *testing.T) {
			f := newReconcileFixture(t)
			uncertain := errors.New("private uncertain recovery detail")
			f.fail[at] = uncertain
			if at == "restore" {
				f.fail["proxy"] = routing.ErrNotObserved
			}
			if err := f.worker.maintain(t.Context()); !errors.Is(err, uncertain) || f.confirmed || f.aborted || len(f.stopped) != 0 || len(f.removed) != 0 {
				t.Fatalf("uncertainty destroyed recovery state: at=%s confirmed=%t aborted=%t error=%v", at, f.confirmed, f.aborted, err)
			}
			if at == "confirm" && f.routes.bindings[f.app.Active.ProjectID] != routing.Binding(*f.recovery.Target) {
				t.Fatal("rolled back after uncertain confirmation")
			}
		})
	}
}
