package logs

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shipyard/apps/api/internal/httpapi"
	"shipyard/apps/api/internal/runtime"
)

const logTestDeployment = "22222222-2222-4222-8222-222222222222"
const logTestInstance = "33333333-3333-4333-8333-333333333333"

type resolverFunc func(context.Context, string, string) (Target, error)

func (f resolverFunc) Resolve(ctx context.Context, deploymentID, instanceID string) (Target, error) {
	return f(ctx, deploymentID, instanceID)
}

type readerFunc func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error)

func (f readerFunc) OpenLogs(ctx context.Context, spec runtime.Spec, options runtime.LogOptions) (runtime.LogStream, error) {
	return f(ctx, spec, options)
}

func logTestTarget() Target {
	return Target{InstanceID: logTestInstance, Spec: runtime.Spec{
		ProjectID: "11111111-1111-4111-8111-111111111111", DeploymentID: logTestDeployment, InstanceID: logTestInstance,
		ContainerID: strings.Repeat("a", 64), ImageID: "sha256:" + strings.Repeat("b", 64), CommitSHA: strings.Repeat("c", 40), AppPort: 8080,
	}}
}

func logTestResolver() Resolver {
	return resolverFunc(func(context.Context, string, string) (Target, error) { return logTestTarget(), nil })
}

func TestLogsHTTPStreamsRealEntriesAsBoundedJSONEvents(t *testing.T) {
	stream := &testLogStream{entries: []runtime.LogEntry{{Stream: "stdout", Message: "timestamp ready\n"}, {Stream: "stderr", Message: "warning\nevent: injected\n"}}}
	opened := false
	handler := NewHandler(resolverFunc(func(_ context.Context, deploymentID, instanceID string) (Target, error) {
		if deploymentID != logTestDeployment || instanceID != logTestInstance {
			t.Fatal("log selection lost deployment/instance scope")
		}
		return logTestTarget(), nil
	}), readerFunc(func(ctx context.Context, spec runtime.Spec, options runtime.LogOptions) (runtime.LogStream, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second || spec != logTestTarget().Spec || options.Tail != 25 || !options.Follow {
			t.Fatalf("unbounded or changed log request: %+v, %+v", spec, options)
		}
		opened = true
		return stream, nil
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs?tail=25&follow=true&instance_id="+logTestInstance, nil))
	body := recorder.Body.String()
	if !opened || recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "text/event-stream" ||
		!strings.Contains(body, "event: log-session") || strings.Count(body, "event: log\n") != 2 || !strings.Contains(body, "event: done") ||
		strings.Contains(body, "\nevent: injected\n") || stream.closed.Load() != 1 {
		t.Fatalf("wrong log session: code=%d closed=%d body=%q", recorder.Code, stream.closed.Load(), body)
	}
}

func TestLogsHTTPRejectsUnsafeRequestsBeforeStorageOrDocker(t *testing.T) {
	for _, url := range []string{
		"http://127.0.0.1/api/deployments/bad/logs",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?tail=0",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?tail=1001",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?tail=1&tail=2",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?follow=yes",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?instance_id=bad",
		"http://127.0.0.1/api/deployments/" + logTestDeployment + "/logs?container_id=" + strings.Repeat("a", 64),
		"http://rebinding.example/api/deployments/" + logTestDeployment + "/logs",
	} {
		h := NewHandler(resolverFunc(func(context.Context, string, string) (Target, error) {
			t.Fatal("unsafe request reached log storage")
			return Target{}, nil
		}), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) {
			t.Fatal("unsafe request reached Docker")
			return nil, nil
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != http.StatusBadRequest && w.Code != http.StatusForbidden {
			t.Fatalf("unsafe request returned %d: %s", w.Code, url)
		}
	}
}

func TestLogsHTTPReturnsSafeUnavailableErrors(t *testing.T) {
	for _, test := range []struct {
		err  error
		code int
	}{
		{ErrNotFound, 404}, {ErrNotReady, 409}, {ErrGone, 410}, {runtime.ErrNotFound, 410}, {errors.New("private daemon diagnostic"), 503},
	} {
		h := NewHandler(logTestResolver(), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) {
			return nil, test.err
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
		if w.Code != test.code || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Header().Get("Content-Type"), "event-stream") {
			t.Fatalf("unsafe or wrong log error: code=%d body=%s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	NewHandler(logTestResolver(), nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled runtime returned %d", w.Code)
	}
}

func TestLogsHTTPPreservesScopeAndHidesMidstreamFailures(t *testing.T) {
	bad := logTestTarget()
	bad.Spec.DeploymentID = "44444444-4444-4444-8444-444444444444"
	w := httptest.NewRecorder()
	NewHandler(resolverFunc(func(context.Context, string, string) (Target, error) { return bad, nil }), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) {
		t.Fatal("inconsistent resolver target reached Docker")
		return nil, nil
	})).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("inconsistent identity returned %d", w.Code)
	}
	stream := &testLogStream{entries: []runtime.LogEntry{{Stream: "stdout", Message: "ready\n"}}, err: errors.New("private stream failure")}
	w = httptest.NewRecorder()
	NewHandler(logTestResolver(), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) { return stream, nil })).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
	if !strings.Contains(w.Body.String(), "event: log-error") || strings.Contains(w.Body.String(), "private") || stream.closed.Load() != 1 {
		t.Fatalf("unsafe midstream failure: %s", w.Body.String())
	}
}

func TestLogsHTTPBoundsEscapedOutputAndResetsWriteDeadline(t *testing.T) {
	stream := &testLogStream{entries: []runtime.LogEntry{
		{Stream: "stdout", Message: strings.Repeat("\x00", 64<<10)}, {Stream: "stderr", Message: strings.Repeat("\x00", 64<<10)},
		{Stream: "stdout", Message: strings.Repeat("\x00", 64<<10)},
	}}
	w := &deadlineProbe{ResponseRecorder: httptest.NewRecorder()}
	NewHandler(logTestResolver(), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) { return stream, nil })).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
	if w.Body.Len() > 1<<20 || !strings.Contains(w.Body.String(), `"reason":"limit"`) || len(w.deadlines) < 2 || !w.deadlines[len(w.deadlines)-1].IsZero() {
		t.Fatalf("unbounded output or idle write deadline retained: bytes=%d deadlines=%v", w.Body.Len(), w.deadlines)
	}
}

func TestLogsHTTPClosesReadersOnDisconnectAndLimitsStreams(t *testing.T) {
	var closed atomic.Int32
	h := &handler{store: logTestResolver(), slots: make(chan struct{}, 8), runtime: readerFunc(func(ctx context.Context, _ runtime.Spec, _ runtime.LogOptions) (runtime.LogStream, error) {
		return &testLogStream{ctx: ctx, block: true, onClose: func() { closed.Add(1) }}, nil
	})}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/deployments/{id}/logs", h.logs)
	server := httptest.NewServer(httpapi.LocalOnly(mux))
	defer server.Close()
	var bodies []io.ReadCloser
	var cancellations []context.CancelFunc
	defer func() {
		for _, cancel := range cancellations {
			cancel()
		}
		for _, body := range bodies {
			_ = body.Close()
		}
	}()
	for range 8 {
		ctx, cancel := context.WithCancel(t.Context())
		cancellations = append(cancellations, cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/deployments/"+logTestDeployment+"/logs?follow=true", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(req)
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("open log stream: %v", err)
		}
		bodies = append(bodies, response.Body)
	}
	response, err := server.Client().Get(server.URL + "/api/deployments/" + logTestDeployment + "/logs")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("unbounded concurrent logs: %d", response.StatusCode)
	}
	for _, cancel := range cancellations {
		cancel()
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && (closed.Load() != 8 || len(h.slots) != 0) {
		time.Sleep(time.Millisecond)
	}
	if closed.Load() != 8 || len(h.slots) != 0 {
		t.Fatalf("disconnected logs stayed open: closed=%d slots=%d", closed.Load(), len(h.slots))
	}
}

func TestLogsHTTPClosesReaderWhenClientWriteFails(t *testing.T) {
	stream := &testLogStream{entries: []runtime.LogEntry{{Stream: "stdout", Message: "ready\n"}}}
	w := &failedLogWriter{ResponseRecorder: httptest.NewRecorder()}
	NewHandler(logTestResolver(), readerFunc(func(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error) { return stream, nil })).ServeHTTP(w,
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/deployments/"+logTestDeployment+"/logs", nil))
	if stream.closed.Load() != 1 {
		t.Fatal("failed client write left Docker log reader open")
	}
}

type testLogStream struct {
	entries []runtime.LogEntry
	err     error
	ctx     context.Context
	block   bool
	closed  atomic.Int32
	onClose func()
	once    sync.Once
}

func (s *testLogStream) Next() (runtime.LogEntry, error) {
	if s.block {
		<-s.ctx.Done()
		return runtime.LogEntry{}, s.ctx.Err()
	}
	if len(s.entries) > 0 {
		entry := s.entries[0]
		s.entries = s.entries[1:]
		return entry, nil
	}
	if s.err != nil {
		return runtime.LogEntry{}, s.err
	}
	return runtime.LogEntry{}, io.EOF
}

func (s *testLogStream) Close() error {
	s.once.Do(func() {
		s.closed.Add(1)
		if s.onClose != nil {
			s.onClose()
		}
	})
	return nil
}

type deadlineProbe struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *deadlineProbe) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

type failedLogWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *failedLogWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(data)
}
