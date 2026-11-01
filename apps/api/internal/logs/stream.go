package logs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"shipyard/apps/api/internal/runtime"
)

type streamWriter struct {
	w     http.ResponseWriter
	ctrl  *http.ResponseController
	bytes int
}

func newStreamWriter(w http.ResponseWriter) *streamWriter {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	return &streamWriter{w: w, ctrl: http.NewResponseController(w)}
}

func (s *streamWriter) event(kind string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	limit := 1 << 20
	if kind == "log" {
		limit -= 512 // Keep room to explain a bounded session ending.
	}
	payload := "event: " + kind + "\ndata: " + string(data) + "\n\n"
	if len(payload) > limit-s.bytes {
		return runtime.ErrLogLimit
	}
	return s.write(payload)
}

func (s *streamWriter) comment() error { return s.write(": keepalive\n\n") }

func (s *streamWriter) write(payload string) error {
	if len(payload) > (1<<20)-s.bytes {
		return runtime.ErrLogLimit
	}
	if err := s.ctrl.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	_, err := io.WriteString(s.w, payload)
	if err != nil {
		return err
	}
	s.bytes += len(payload)
	if err := s.ctrl.Flush(); err != nil {
		return err
	}
	// Override the server's normal response deadline while waiting for logs;
	// every actual write still has its own deadline.
	if err := s.ctrl.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}
