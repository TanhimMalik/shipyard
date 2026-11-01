//go:build integration

package executor

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"shipyard/apps/api/internal/builds"
	"shipyard/apps/api/internal/deployments"
	"shipyard/apps/api/internal/routing"
	"shipyard/apps/api/internal/runtime"
	"shipyard/apps/api/internal/source"
)

func TestExecutorRecoversKilledAndMissingDockerInstances(t *testing.T) {
	host := os.Getenv("SHIPYARD_TEST_DOCKER_HOST")
	if host == "" {
		t.Skip("set SHIPYARD_TEST_DOCKER_HOST for real container recovery")
	}
	routes, verifier, _ := executorTestTraefik(t)
	pool := executorTestDatabase(t)
	store := deployments.NewStore(pool)
	docker, err := client.New(client.WithHost(host), client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	version, err := docker.ServerVersion(t.Context(), client.ServerVersionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	app := executorTestCompileApp(t, version.Arch)
	root, sha := t.TempDir(), strings.Repeat("d", 40)
	if err := os.WriteFile(filepath.Join(root, "app"), app, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM scratch\nCOPY app /app\nUSER 65532:65532\nEXPOSE 8080\nENTRYPOINT [\"/app\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	builder, err := builds.NewBuilder(builds.Config{DockerHost: host, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = builder.Close() })
	manager, err := runtime.NewManager(runtime.Config{DockerHost: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	projectID := executorTestProject(t, pool, "https://example.com/reconcile-fixture.git", "main")
	relayRuntime := executorTestRelayRuntime(t, manager)
	newWorker := func() *Worker {
		worker := executorTestWorker(pool, fetchFunc(func(context.Context, string, string) (*source.Checkout, error) {
			return &source.Checkout{Path: root, CommitSHA: sha}, nil
		}))
		worker.builder, worker.runtime = builder, relayRuntime
		worker.routes, worker.verifier, worker.readiness = routes, verifier, executorTestReadiness(t)
		worker.maintenance, worker.maintenanceInterval = store, 20*time.Millisecond
		return worker
	}
	stop := executorTestRun(t, newWorker())
	api := httptest.NewServer(deployments.NewHandler(store))
	t.Cleanup(api.Close)
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if binding, err := routes.Get(ctx, projectID); err == nil {
			if err := routes.Remove(ctx, binding); err != nil {
				t.Error(err)
			}
		}
		rows, err := pool.Query(ctx, `SELECT i.id::text, i.container_id, d.id::text, d.image_id, d.commit_sha, d.app_port
			FROM runtime_instances i JOIN deployments d ON d.id=i.deployment_id WHERE d.project_id=$1`, projectID)
		if err != nil {
			t.Error(err)
			return
		}
		var specs []runtime.Spec
		for rows.Next() {
			spec := runtime.Spec{ProjectID: projectID}
			var containerID *string
			if err := rows.Scan(&spec.InstanceID, &containerID, &spec.DeploymentID, &spec.ImageID, &spec.CommitSHA, &spec.AppPort); err != nil {
				t.Error(err)
				break
			}
			if containerID != nil {
				spec.ContainerID = *containerID
			}
			specs = append(specs, spec)
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
		rows.Close()
		for _, spec := range specs {
			if _, err := manager.Stop(ctx, spec); err != nil && !errors.Is(err, runtime.ErrNotFound) {
				t.Error(err)
			}
			if err := manager.Remove(ctx, spec); err != nil {
				t.Error(err)
			}
		}
		cleanedImages := make(map[string]bool)
		for _, spec := range specs {
			if cleanedImages[spec.DeploymentID] {
				continue
			}
			cleanedImages[spec.DeploymentID] = true
			input := builds.Input{DeploymentID: spec.DeploymentID, CommitSHA: spec.CommitSHA, BuildID: spec.DeploymentID}
			if err := builder.Cleanup(ctx, input, spec.ImageID); err != nil {
				t.Error(err)
			}
		}
	})
	queued := executorTestQueue(t, api.URL, projectID)
	original := executorTestWait(t, store, queued.ID, func(d deployments.Deployment) bool { return d.Status == deployments.StatusRunning }, 45*time.Second)
	active, err := store.GetActiveRoute(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, damage := range []string{"killed", "removed"} {
		old := active
		if damage == "removed" {
			if err := stop(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := docker.ContainerKill(t.Context(), old.ContainerID, client.ContainerKillOptions{Signal: "SIGKILL"}); err != nil {
			t.Fatal(err)
		}
		if damage == "removed" {
			if _, err := docker.ContainerRemove(t.Context(), old.ContainerID, client.ContainerRemoveOptions{}); err != nil {
				t.Fatal(err)
			}
			stop = executorTestRun(t, newWorker())
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			active, err = store.GetActiveRoute(t.Context(), projectID)
			if err == nil && active.InstanceID != old.InstanceID {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil || active.InstanceID == old.InstanceID || active.DeploymentID != original.ID || active.ContainerID == old.ContainerID {
			t.Fatalf("%s instance not recovered to the desired release: %+v, %v", damage, active, err)
		}
		if err := verifier.Ready(t.Context(), routing.Binding(active), "/ready"); err != nil {
			t.Fatalf("recovered container did not serve through Traefik: %v", err)
		}
		preserved, err := store.Get(t.Context(), original.ID)
		if err != nil || preserved.Status != deployments.StatusRunning || preserved.InstanceID == nil || *preserved.InstanceID != *original.InstanceID || !preserved.FinishedAt.Equal(*original.FinishedAt) {
			t.Fatalf("recovery rewrote deployment history: %+v, %v", preserved, err)
		}
		instance, err := store.GetInstance(t.Context(), active.InstanceID)
		if err != nil || instance.ContainerID == nil || *instance.ContainerID != active.ContainerID || instance.Running == nil || !*instance.Running || instance.AbsentAt != nil {
			t.Fatalf("new instance lacks real observations: %+v, %v", instance, err)
		}
	}
	// A broken new attempt must restore the recovered binding, not the original
	// activation's historical container and port.
	if _, err := pool.Exec(t.Context(), `UPDATE projects SET health_path='/ready-direct' WHERE id=$1`, projectID); err != nil {
		t.Fatal(err)
	}
	broken := executorTestQueue(t, api.URL, projectID)
	failed := executorTestWait(t, store, broken.ID, func(d deployments.Deployment) bool { return d.Status == deployments.StatusFailed }, 25*time.Second)
	if failed.FailureStage == nil || *failed.FailureStage != deployments.StatusActivating || failed.ReadinessPassed == nil || !*failed.ReadinessPassed {
		t.Fatalf("replacement did not exercise routed failure after direct readiness: %+v", failed)
	}
	if current, err := store.GetActiveRoute(t.Context(), projectID); err != nil || current != active {
		t.Fatalf("broken replacement lost the recovered binding: %+v, %v", current, err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE projects SET health_path='/ready' WHERE id=$1`, projectID); err != nil {
		t.Fatal(err)
	}
	next := executorTestQueue(t, api.URL, projectID)
	executorTestWait(t, store, next.ID, func(d deployments.Deployment) bool { return d.Status == deployments.StatusRunning }, 20*time.Second)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		_, err = docker.ContainerInspect(t.Context(), active.ContainerID, client.ContainerInspectOptions{})
		if errdefs.IsNotFound(err) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !errdefs.IsNotFound(err) {
		t.Fatalf("superseded recovered container was not retired: %v", err)
	}
	current, err := store.GetActiveRoute(t.Context(), projectID)
	if err != nil || current.DeploymentID != next.ID {
		t.Fatalf("retirement changed the active release: %+v, %v", current, err)
	}
	if err := verifier.Ready(t.Context(), routing.Binding(current), "/ready"); err != nil {
		t.Fatalf("active release stopped serving after retirement: %v", err)
	}
}
