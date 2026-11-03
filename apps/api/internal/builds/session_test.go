package builds

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func TestBuilderSessionHandshakeFailureDoesNotStartBuild(t *testing.T) {
	cause := errors.New("private session handshake failure")
	fake := &sessionTestEngine{builderTestEngine: &builderTestEngine{}, dial: func(context.Context, string, string, map[string][]string) (net.Conn, error) {
		return nil, cause
	}}
	image, err := (&Builder{docker: fake, timeout: time.Second}).Build(t.Context(), builderTestInput(t))
	if !errors.Is(err, cause) || image != (Image{}) || fake.buildCalls != 0 || len(fake.canceled) != 0 || len(fake.removed) != 0 {
		t.Fatalf("failed handshake started or cleaned a build: image=%+v, error=%v, calls=%d", image, err, fake.buildCalls)
	}
}

func TestBuilderSessionCancellationInterruptsHandshake(t *testing.T) {
	started, finished := make(chan struct{}), make(chan struct{})
	fake := &sessionTestEngine{builderTestEngine: &builderTestEngine{}, dial: func(ctx context.Context, _ string, _ string, _ map[string][]string) (net.Conn, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	input := builderTestInput(t)
	done := make(chan error, 1)
	go func() {
		_, err := (&Builder{docker: fake, timeout: 10 * time.Second}).Build(ctx, input)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("session handshake did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || fake.buildCalls != 0 {
			t.Fatalf("canceled handshake error=%v, build calls=%d", err, fake.buildCalls)
		}
	case <-time.After(time.Second):
		t.Fatal("session Close blocked behind a canceled handshake")
	}
	select {
	case <-finished:
	default:
		t.Fatal("build returned before its handshake ended")
	}
}

func TestBuilderSessionLivesThroughResultVerification(t *testing.T) {
	var conn *sessionTestConn
	var sessionID string
	peerDone := make(chan struct{})
	fake := &sessionTestEngine{builderTestEngine: &builderTestEngine{}}
	fake.dial = func(_ context.Context, address, protocol string, metadata map[string][]string) (net.Conn, error) {
		if address != "http://docker/session" || protocol != "h2c" {
			t.Errorf("session handshake address=%q, protocol=%q", address, protocol)
		}
		headers := http.Header(metadata)
		sessionID = headers.Get("X-Docker-Expose-Session-Uuid")
		for _, method := range headers.Values("X-Docker-Expose-Session-Grpc-Method") {
			if method != "/grpc.health.v1.Health/Check" && method != "/grpc.health.v1.Health/Watch" && method != "/grpc.health.v1.Health/List" {
				t.Errorf("session exposed an unexpected service: %s", method)
			}
		}
		local, peer := net.Pipe()
		conn = &sessionTestConn{Conn: local}
		go func() {
			_, _ = io.Copy(io.Discard, peer)
			_ = peer.Close()
			close(peerDone)
		}()
		return conn, nil
	}
	fake.inspect = func(ctx context.Context, reference string, options ...client.ImageInspectOption) (client.ImageInspectResult, error) {
		if sessionID == "" || fake.options.SessionID != sessionID || conn.closed.Load() || fake.body.reader.Len() != 0 {
			t.Error("build session was missing, mismatched, or closed before result verification")
		}
		return fake.builderTestEngine.ImageInspect(ctx, reference, options...)
	}
	image, err := (&Builder{docker: fake, timeout: time.Second}).Build(t.Context(), builderTestInput(t))
	if err != nil || image.ID != builderTestImageID || !conn.closed.Load() {
		t.Fatalf("successful build leaked its session: image=%+v, error=%v, closed=%t", image, err, conn.closed.Load())
	}
	select {
	case <-peerDone:
	case <-time.After(time.Second):
		t.Fatal("session connection remained active after Build returned")
	}
}

func TestBuilderSessionLossCancelsBlockedBuild(t *testing.T) {
	local, peer := net.Pipe()
	defer peer.Close()
	reader, writer := io.Pipe()
	defer writer.Close()
	body := &builderTestBlockedBody{ReadCloser: reader, started: make(chan struct{}), closed: make(chan struct{})}
	fake := &sessionTestEngine{builderTestEngine: &builderTestEngine{response: body}, dial: func(context.Context, string, string, map[string][]string) (net.Conn, error) {
		return local, nil
	}}
	done := make(chan error, 1)
	input := builderTestInput(t)
	go func() {
		_, err := (&Builder{docker: fake, timeout: 10 * time.Second}).Build(t.Context(), input)
		done <- err
	}()
	select {
	case <-body.started:
	case <-time.After(time.Second):
		t.Fatal("build response did not start")
	}
	_ = peer.Close()
	select {
	case err := <-done:
		if err == nil || fake.buildCalls != 1 {
			t.Fatalf("lost session did not fail the build: error=%v, calls=%d", err, fake.buildCalls)
		}
		fake.assertCleanup(t)
	case <-time.After(time.Second):
		t.Fatal("lost session left the build blocked")
	}
	select {
	case <-body.closed:
	default:
		t.Fatal("lost session did not close the build response")
	}
}

type sessionTestEngine struct {
	*builderTestEngine
	dial    func(context.Context, string, string, map[string][]string) (net.Conn, error)
	inspect func(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error)
}

func (e *sessionTestEngine) DialHijack(ctx context.Context, address, protocol string, metadata map[string][]string) (net.Conn, error) {
	return e.dial(ctx, address, protocol, metadata)
}

func (e *sessionTestEngine) ImageInspect(ctx context.Context, reference string, options ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	if e.inspect != nil {
		return e.inspect(ctx, reference, options...)
	}
	return e.builderTestEngine.ImageInspect(ctx, reference, options...)
}

type sessionTestConn struct {
	net.Conn
	closed atomic.Bool
}

func (c *sessionTestConn) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}
