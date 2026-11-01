package runtime

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

func (f *runtimeTestEngine) ContainerLogs(context.Context, string, client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	return nil, errors.New("unexpected log call")
}

type logTestEngine struct {
	*runtimeTestEngine
	body    io.ReadCloser
	open    bool
	options client.ContainerLogsOptions
	id      string
	onOpen  func(context.Context)
}

func (f *logTestEngine) ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if f.container != nil && id != f.container.ID {
		return client.ContainerInspectResult{}, errdefs.ErrNotFound
	}
	return f.runtimeTestEngine.ContainerInspect(ctx, id, options)
}

func (f *logTestEngine) ContainerLogs(ctx context.Context, id string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if err := f.check(ctx); err != nil {
		return nil, err
	}
	f.open, f.options, f.id = true, options, id
	if f.onOpen != nil {
		f.onOpen(ctx)
	}
	return f.body, nil
}

func logTestFrame(stream byte, text string) []byte {
	frame := make([]byte, 8+len(text))
	frame[0] = stream
	binary.BigEndian.PutUint32(frame[4:], uint32(len(text)))
	copy(frame[8:], text)
	return frame
}

func TestManagerLogsVerifyPinnedIdentityAndReadBothStreams(t *testing.T) {
	m, f, spec := runtimeTestExisting(t)
	spec.ContainerID = f.container.ID
	data := append(logTestFrame(1, "2026-10-31T01:02:03Z ready\n"), logTestFrame(2, "2026-10-31T01:02:04Z warning\n")...)
	body := &logCloseProbe{Reader: &fragmentedLogReader{data: data}}
	engine := &logTestEngine{runtimeTestEngine: f, body: body}
	m.docker = engine
	stream, err := m.OpenLogs(t.Context(), spec, LogOptions{Tail: 25, Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	if engine.id != spec.ContainerID || !engine.options.ShowStdout || !engine.options.ShowStderr || !engine.options.Timestamps ||
		!engine.options.Follow || engine.options.Tail != "25" || engine.options.Details {
		t.Fatalf("logs used unsafe identity/options: %s, %+v", engine.id, engine.options)
	}
	for _, want := range []LogEntry{{Stream: "stdout", Message: "2026-10-31T01:02:03Z ready\n"}, {Stream: "stderr", Message: "2026-10-31T01:02:04Z warning\n"}} {
		got, err := stream.Next()
		if err != nil || got != want {
			t.Fatalf("fragmented log entry: %+v, %v; want %+v", got, err, want)
		}
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("log EOF: %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	if body.closed.Load() != 1 {
		t.Fatalf("log reader closed %d times", body.closed.Load())
	}
}

func TestManagerLogsRejectUnpinnedForeignOrTTYContainers(t *testing.T) {
	for _, problem := range []string{"unpinned", "wrong CID", "foreign label", "TTY", "tail", "canceled"} {
		t.Run(problem, func(t *testing.T) {
			m, f, spec := runtimeTestExisting(t)
			spec.ContainerID = f.container.ID
			engine := &logTestEngine{runtimeTestEngine: f, body: io.NopCloser(strings.NewReader(""))}
			m.docker = engine
			options := LogOptions{Tail: 200}
			ctx := t.Context()
			switch problem {
			case "unpinned":
				spec.ContainerID = ""
			case "wrong CID":
				spec.ContainerID = strings.Repeat("b", 64)
			case "foreign label":
				f.container.Config.Labels["io.shipyard.instance_id"] = "another-instance"
			case "TTY":
				f.container.Config.Tty = true
			case "tail":
				options.Tail = 1001
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if stream, err := m.OpenLogs(ctx, spec, options); err == nil || stream != nil || engine.open {
				t.Fatalf("unsafe log read reached Docker: opened=%t error=%v", engine.open, err)
			}
		})
	}
}

func TestLogReaderRejectsMalformedFramesAndBoundsOutput(t *testing.T) {
	oversized := logTestFrame(1, "")
	binary.BigEndian.PutUint32(oversized[4:], 0xffffffff)
	reserved := logTestFrame(1, "bad")
	reserved[2] = 1
	for _, data := range [][]byte{logTestFrame(3, "daemon diagnostic"), reserved, oversized} {
		ctx, cancel := context.WithCancel(t.Context())
		stream := &logStream{ctx: ctx, cancel: cancel, body: io.NopCloser(bytes.NewReader(data))}
		if _, err := stream.Next(); !errors.Is(err, ErrLogFrame) {
			t.Fatalf("malformed frame accepted: %v", err)
		}
		_ = stream.Close()
	}
	for _, data := range [][]byte{{1, 0}, logTestFrame(1, "truncated")[:10]} {
		ctx, cancel := context.WithCancel(t.Context())
		stream := &logStream{ctx: ctx, cancel: cancel, body: io.NopCloser(bytes.NewReader(data))}
		if _, err := stream.Next(); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("truncated frame accepted: %v", err)
		}
		_ = stream.Close()
	}
	data := bytes.Repeat(logTestFrame(1, strings.Repeat("x", maxLogFrame)), 20)
	ctx, cancel := context.WithCancel(t.Context())
	stream := &logStream{ctx: ctx, cancel: cancel, body: io.NopCloser(bytes.NewReader(data))}
	defer stream.Close()
	var output int
	for {
		entry, err := stream.Next()
		if errors.Is(err, ErrLogLimit) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		output += len(entry.Message)
	}
	if output == 0 || output > maxLogSession {
		t.Fatalf("unbounded or missing output: %d bytes", output)
	}
}

func TestManagerLogsCancellationUnblocksReaderAndClosesBody(t *testing.T) {
	m, f, spec := runtimeTestExisting(t)
	spec.ContainerID = f.container.ID
	reader, writer := io.Pipe()
	defer writer.Close()
	body := &logCloseProbe{Reader: reader, closer: reader}
	m.docker = &logTestEngine{runtimeTestEngine: f, body: body, onOpen: func(ctx context.Context) {
		context.AfterFunc(ctx, func() { _ = body.Close() }) // Match the SDK's cancellation contract.
	}}
	ctx, cancel := context.WithCancel(t.Context())
	stream, err := m.OpenLogs(ctx, spec, LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := stream.Next(); done <- err }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lost log cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled log reader remained blocked")
	}
	_ = stream.Close()
	if body.closed.Load() < 1 {
		t.Fatal("canceled log body remained open")
	}
}

type fragmentedLogReader struct{ data []byte }

func (r *fragmentedLogReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	p[0], r.data = r.data[0], r.data[1:]
	return 1, nil
}

type logCloseProbe struct {
	io.Reader
	closer io.Closer
	closed atomic.Int32
}

func (r *logCloseProbe) Close() error {
	r.closed.Add(1)
	if r.closer != nil {
		return r.closer.Close()
	}
	return nil
}
