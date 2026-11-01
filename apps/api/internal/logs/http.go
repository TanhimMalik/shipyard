package logs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shipyard/apps/api/internal/httpapi"
	"shipyard/apps/api/internal/runtime"
)

type RuntimeReader interface {
	OpenLogs(context.Context, runtime.Spec, runtime.LogOptions) (runtime.LogStream, error)
}

type handler struct {
	store   Resolver
	runtime RuntimeReader
	slots   chan struct{}
}

func NewHandler(store Resolver, reader RuntimeReader) http.Handler {
	h := &handler{store: store, runtime: reader, slots: make(chan struct{}, 8)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/deployments/{id}/logs", h.logs)
	return httpapi.LocalOnly(mux)
}

func (h *handler) logs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		httpapi.WriteError(w, http.StatusMethodNotAllowed, "Use GET to read container logs.")
		return
	}
	id := r.PathValue("id")
	options, instanceID, err := logQuery(r.URL.RawQuery)
	if !httpapi.ValidID(id) || err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "Use a UUID deployment and instance, tail from 1 to 1000, and follow=true or false.")
		return
	}
	if h.store == nil || h.runtime == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "Container logs are unavailable while the deployment engine is disabled.")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.Header().Set("Retry-After", "5")
		httpapi.WriteError(w, http.StatusTooManyRequests, "Too many log streams. Pause another viewer and retry.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	readCtx, stop := context.WithTimeout(ctx, 3*time.Second)
	target, err := h.store.Resolve(readCtx, id, instanceID)
	stop()
	if err != nil {
		writeLogError(w, err)
		return
	}
	if !strings.EqualFold(target.Spec.DeploymentID, id) || !httpapi.ValidID(target.InstanceID) ||
		target.Spec.InstanceID != target.InstanceID || target.Spec.ContainerID == "" ||
		instanceID != "" && !strings.EqualFold(instanceID, target.InstanceID) {
		writeLogError(w, errors.New("log identity resolver returned an inconsistent target"))
		return
	}
	stream, err := h.runtime.OpenLogs(ctx, target.Spec, options)
	if err != nil {
		writeLogError(w, err)
		return
	}
	defer stream.Close()
	sendLogStream(ctx, w, stream, target.InstanceID)
}

func logQuery(raw string) (runtime.LogOptions, string, error) {
	options := runtime.LogOptions{Tail: 200}
	if len(raw) > 1024 {
		return options, "", errors.New("log query too long")
	}
	query, err := url.ParseQuery(raw)
	if err != nil {
		return options, "", err
	}
	var instanceID string
	for key, values := range query {
		if len(values) != 1 {
			return options, "", errors.New("repeated log parameter")
		}
		switch key {
		case "tail":
			options.Tail, err = strconv.Atoi(values[0])
			if err != nil || options.Tail < 1 || options.Tail > 1000 {
				return options, "", errors.New("invalid log tail")
			}
		case "follow":
			if values[0] != "true" && values[0] != "false" {
				return options, "", errors.New("invalid log follow")
			}
			options.Follow = values[0] == "true"
		case "instance_id":
			instanceID = values[0]
			if !httpapi.ValidID(instanceID) {
				return options, "", errors.New("invalid log instance")
			}
		default:
			return options, "", errors.New("unknown log parameter")
		}
	}
	return options, instanceID, nil
}

func writeLogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, "Deployment or instance not found.")
	case errors.Is(err, ErrNotReady):
		httpapi.WriteError(w, http.StatusConflict, "This instance has no container logs yet.")
	case errors.Is(err, ErrGone), errors.Is(err, runtime.ErrNotFound):
		httpapi.WriteError(w, http.StatusGone, "This container was removed; its Docker logs are no longer available.")
	default:
		slog.Error("Container logs unavailable", "error", err)
		httpapi.WriteError(w, http.StatusServiceUnavailable, "Container logs are unavailable. Try again later.")
	}
}

type logResult struct {
	entry runtime.LogEntry
	err   error
}

func sendLogStream(ctx context.Context, w http.ResponseWriter, stream runtime.LogStream, instanceID string) {
	writer := newStreamWriter(w)
	if err := writer.event("log-session", struct {
		InstanceID string `json:"instance_id"`
	}{instanceID}); err != nil {
		return
	}
	results := make(chan logResult, 1)
	go func() {
		for {
			entry, err := stream.Next()
			select {
			case results <- logResult{entry, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				_ = writer.event("done", map[string]string{"reason": "window_complete"})
			}
			return
		case <-heartbeat.C:
			if err := writer.comment(); err != nil {
				return
			}
		case result := <-results:
			if result.err == nil {
				if err := writer.event("log", result.entry); err != nil {
					if errors.Is(err, runtime.ErrLogLimit) {
						_ = writer.event("done", map[string]string{"reason": "limit"})
					}
					return
				}
				continue
			}
			switch {
			case errors.Is(result.err, io.EOF):
				_ = writer.event("done", map[string]string{"reason": "eof"})
			case errors.Is(result.err, runtime.ErrLogLimit):
				_ = writer.event("done", map[string]string{"reason": "limit"})
			case errors.Is(result.err, context.DeadlineExceeded):
				_ = writer.event("done", map[string]string{"reason": "window_complete"})
			default:
				_ = writer.event("log-error", map[string]string{"error": "Container logs became unavailable. Reconnect to retry."})
			}
			return
		}
	}
}
