package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"shipyard/apps/api/internal/httpapi"
)

func (h *activityHandler) stream(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.PathValue("id"))
	after, _, err := eventQuery(r.URL.RawQuery, true)
	if err == nil {
		if len(r.Header.Values("Last-Event-ID")) > 1 {
			err = errors.New("repeated event cursor")
		} else if value := r.Header.Get("Last-Event-ID"); value != "" {
			after, err = eventCursor(value)
		}
	}
	if !httpapi.ValidID(id) || err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "Use a UUID deployment ID and a nonnegative event cursor.")
		return
	}
	select {
	case h.streams <- struct{}{}:
		defer func() { <-h.streams }()
	default:
		httpapi.WriteError(w, http.StatusServiceUnavailable, "Too many event streams. Try again shortly.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.window)
	defer cancel()
	read := func() ([]Event, error) {
		queryCtx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		return h.store.ListEvents(queryCtx, id, after, 100)
	}
	events, err := read()
	if err != nil {
		writeStoreError(w, "stream events", err)
		return
	}
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "Event streaming is unavailable.")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	write := func(data string) error {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		if err := controller.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if _, err := fmt.Fprint(w, data); err != nil {
			return err
		}
		return controller.Flush()
	}
	if err := write("retry: 2000\n\n"); err != nil {
		return
	}
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()
	for {
		for _, event := range events {
			cursor, err := eventCursor(event.ID)
			if err != nil || cursor <= after || event.DeploymentID != id {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				return
			}
			if err := write("id: " + strconv.FormatInt(cursor, 10) + "\nevent: deployment-event\ndata: " + string(data) + "\n\n"); err != nil {
				return
			}
			after = cursor
		}
		if len(events) < 100 {
			select {
			case <-ctx.Done():
				if r.Context().Err() == nil {
					_ = write("event: done\ndata: {\"reason\":\"window_complete\"}\n\n")
				}
				return
			case <-ticker.C:
			}
			if err := write(": heartbeat\n\n"); err != nil {
				return
			}
		}
		if ctx.Err() != nil {
			if r.Context().Err() == nil {
				_ = write("event: done\ndata: {\"reason\":\"window_complete\"}\n\n")
			}
			return
		}
		events, err = read()
		if err != nil {
			if ctx.Err() == nil {
				_ = write("event: stream-error\ndata: {\"error\":\"Deployment events are unavailable. Reconnecting may help.\"}\n\n")
			}
			return
		}
	}
}
