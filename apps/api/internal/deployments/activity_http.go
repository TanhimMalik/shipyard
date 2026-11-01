package deployments

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"shipyard/apps/api/internal/httpapi"
)

type activityHandler struct {
	store    ActivityStore
	streams  chan struct{}
	window   time.Duration
	interval time.Duration
}

func NewActivityHandler(store ActivityStore) http.Handler {
	h := &activityHandler{store: store, streams: make(chan struct{}, 8), window: 30 * time.Second, interval: time.Second}
	return httpapi.LocalOnly(h.routes())
}

func (h *activityHandler) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/overview", h.overview)
	mux.HandleFunc("GET /api/projects/{projectID}/status", h.projectStatus)
	mux.HandleFunc("GET /api/projects/{projectID}/instances", h.projectInstances)
	mux.HandleFunc("GET /api/deployments/{id}/events", h.events)
	mux.HandleFunc("GET /api/deployments/{id}/stream", h.stream)
	return mux
}

func (h *activityHandler) overview(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		httpapi.WriteError(w, http.StatusBadRequest, "Overview does not accept query parameters.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	overview, err := h.store.Overview(ctx)
	if err != nil {
		writeStoreError(w, "overview", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, overview)
}

func (h *activityHandler) projectStatus(w http.ResponseWriter, r *http.Request) {
	status, ok := h.readProjectStatus(w, r)
	if ok {
		httpapi.WriteJSON(w, http.StatusOK, status)
	}
}

func (h *activityHandler) projectInstances(w http.ResponseWriter, r *http.Request) {
	status, ok := h.readProjectStatus(w, r)
	if ok {
		httpapi.WriteJSON(w, http.StatusOK, struct {
			Instances []RuntimeInstance `json:"instances"`
		}{status.Instances})
	}
}

func (h *activityHandler) readProjectStatus(w http.ResponseWriter, r *http.Request) (ProjectStatus, bool) {
	projectID := r.PathValue("projectID")
	if !httpapi.ValidID(projectID) || r.URL.RawQuery != "" {
		httpapi.WriteError(w, http.StatusBadRequest, "Use a UUID project ID without query parameters.")
		return ProjectStatus{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	status, err := h.store.ProjectStatus(ctx, projectID)
	if err != nil {
		writeStoreError(w, "project status", err)
		return ProjectStatus{}, false
	}
	if status.Instances == nil {
		status.Instances = []RuntimeInstance{}
	}
	return status, true
}

func (h *activityHandler) events(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	after, limit, err := eventQuery(r.URL.RawQuery, false)
	if !httpapi.ValidID(id) || err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "Use a UUID deployment ID, a nonnegative after cursor, and limit from 1 to 100.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	events, err := h.store.ListEvents(ctx, id, after, limit+1)
	if err != nil {
		writeStoreError(w, "list events", err)
		return
	}
	var next *string
	if len(events) > limit {
		events = events[:limit]
		next = &events[len(events)-1].ID
	}
	if events == nil {
		events = []Event{}
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Events    []Event `json:"events"`
		NextAfter *string `json:"next_after"`
	}{events, next})
}

func eventQuery(raw string, stream bool) (int64, int, error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, err
	}
	after, limit := int64(0), 50
	for key, values := range query {
		if len(values) != 1 {
			return 0, 0, errors.New("repeated event parameter")
		}
		switch key {
		case "after":
			after, err = eventCursor(values[0])
		case "limit":
			if stream {
				return 0, 0, errors.New("stream batch size is fixed")
			}
			limit, err = strconv.Atoi(values[0])
		default:
			return 0, 0, errors.New("unknown event parameter")
		}
		if err != nil {
			return 0, 0, err
		}
	}
	if limit < 1 || limit > 100 {
		return 0, 0, errors.New("event limit outside range")
	}
	return after, limit, nil
}

func eventCursor(value string) (int64, error) {
	if value == "" || len(value) > 19 {
		return 0, errors.New("invalid event cursor")
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, errors.New("invalid event cursor")
		}
	}
	return strconv.ParseInt(value, 10, 64)
}
