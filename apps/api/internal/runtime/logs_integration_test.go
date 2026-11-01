//go:build integration

package runtime

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"shipyard/apps/api/internal/builds"
)

func TestManagerReadsActualDockerStdoutAndStderr(t *testing.T) {
	host := os.Getenv("SHIPYARD_TEST_DOCKER_HOST")
	if host == "" {
		t.Skip("set SHIPYARD_TEST_DOCKER_HOST for real Docker logs")
	}
	docker, err := client.New(client.WithHost(host), client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	version, err := docker.ServerVersion(t.Context(), client.ServerVersionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(Config{DockerHost: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	builder, err := builds.NewBuilder(builds.Config{DockerHost: host, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = builder.Close() })
	app := runtimeIntegrationCompileApp(t, version.Arch)
	spec := runtimeIntegrationImage(t, builder, docker, app, "FROM scratch\nCOPY app /app\nUSER 65532:65532\nEXPOSE 8080\nENTRYPOINT [\"/app\"]\n")
	runtimeIntegrationCleanup(t, manager, spec)
	created, err := manager.Create(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	spec.ContainerID = created.ID
	if _, err := manager.Start(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(seen) < 2 {
		stream, err := manager.OpenLogs(t.Context(), spec, LogOptions{Tail: 200})
		if err != nil {
			t.Fatal(err)
		}
		for {
			entry, err := stream.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				_ = stream.Close()
				t.Fatal(err)
			}
			if entry.Stream == "stdout" && strings.Contains(entry.Message, "shipyard fixture ready") ||
				entry.Stream == "stderr" && strings.Contains(entry.Message, "shipyard fixture warning") {
				fields := strings.Fields(entry.Message)
				if _, err := time.Parse(time.RFC3339Nano, fields[0]); err != nil {
					t.Fatalf("Docker timestamp missing from actual log: %q", entry.Message)
				}
				seen[entry.Stream] = true
			}
		}
		_ = stream.Close()
		if len(seen) < 2 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !seen["stdout"] || !seen["stderr"] {
		t.Fatalf("actual stdout/stderr were not preserved: %v", seen)
	}
	ctx, cancel := context.WithCancel(t.Context())
	stream, err := manager.OpenLogs(ctx, spec, LogOptions{Tail: 1, Follow: true})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := stream.Next(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := stream.Next(); err != nil {
				done <- err
				return
			}
		}
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("actual Docker log follow lost cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled actual Docker logs stayed blocked")
	}
}
