package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type activityTestStore struct {
	events   func(context.Context, string, int64, int) ([]Event, error)
	status   func(context.Context, string) (ProjectStatus, error)
	overview func(context.Context) (Overview, error)
}

func (s activityTestStore) ListEvents(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
	return s.events(ctx, id, after, limit)
}
func (s activityTestStore) ProjectStatus(ctx context.Context, id string) (ProjectStatus, error) {
	return s.status(ctx, id)
}
func (s activityTestStore) Overview(ctx context.Context) (Overview, error) {
	return s.overview(ctx)
}

func TestActivityHTTPValidatesBeforeStorageAndProtectsHost(t *testing.T) {
	store := activityTestStore{events: func(context.Context, string, int64, int) ([]Event, error) {
		t.Fatal("invalid request reached storage")
		return nil, nil
	}}
	for _, suffix := range []string{"events?after=-1", "events?after=9223372036854775808", "events?limit=0", "events?limit=101", "events?after=1&after=2", "events?extra=1", "stream?limit=1", "stream?extra=1"} {
		request := httptest.NewRequest("GET", httpTestDetailURL+"/"+suffix, nil)
		request.Header.Set("Last-Event-ID", "2")
		recorder := httptest.NewRecorder()
		NewActivityHandler(store).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s status=%d", suffix, recorder.Code)
		}
	}
	request := httptest.NewRequest("GET", "http://foreign.example/api/deployments/"+httpTestDeploymentID+"/events", nil)
	recorder := httptest.NewRecorder()
	NewActivityHandler(store).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("foreign activity request status=%d", recorder.Code)
	}
}

func TestActivityHTTPPaginatesAndHidesPrivateErrors(t *testing.T) {
	store := activityTestStore{events: func(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
		httpTestDeadline(t, ctx)
		if id != httpTestDeploymentID || after != 1 || limit != 2 {
			t.Fatalf("wrong event read: %s/%d/%d", id, after, limit)
		}
		return []Event{{ID: "2"}, {ID: "3"}}, nil
	}}
	recorder := httptest.NewRecorder()
	NewActivityHandler(store).ServeHTTP(recorder, httptest.NewRequest("GET", httpTestDetailURL+"/events?after=1&limit=1", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"next_after":"2"`) || strings.Contains(recorder.Body.String(), `"id":"3"`) {
		t.Fatalf("wrong event page: %d %s", recorder.Code, recorder.Body.String())
	}
	store.events = func(context.Context, string, int64, int) ([]Event, error) {
		return nil, errors.New("private database credential")
	}
	recorder = httptest.NewRecorder()
	NewActivityHandler(store).ServeHTTP(recorder, httptest.NewRequest("GET", httpTestDetailURL+"/events", nil))
	if recorder.Code != http.StatusServiceUnavailable || strings.Contains(recorder.Body.String(), "credential") {
		t.Fatalf("unsafe event error: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestActivityHTTPStreamsReplayAndBoundedCompletion(t *testing.T) {
	reads := 0
	store := activityTestStore{events: func(_ context.Context, id string, after int64, limit int) ([]Event, error) {
		reads++
		if id != httpTestDeploymentID || limit != 100 || after < 2 {
			t.Fatalf("wrong replay read: %s/%d/%d", id, after, limit)
		}
		if reads > 1 {
			return nil, nil
		}
		return []Event{{ID: "3", DeploymentID: id, Kind: "BUILD_STARTED", Message: "Building.\nStill building.", Metadata: json.RawMessage(`{}`), CreatedAt: time.Now().UTC()}}, nil
	}}
	h := &activityHandler{store: store, streams: make(chan struct{}, 1), window: 25 * time.Millisecond, interval: 5 * time.Millisecond}
	request := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/deployments/"+strings.ToUpper(httpTestDeploymentID)+"/stream?after=1", nil)
	request.Header.Set("Last-Event-ID", "2")
	recorder := httptest.NewRecorder()
	h.routes().ServeHTTP(recorder, request)
	body := recorder.Body.String()
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "text/event-stream" ||
		!strings.Contains(body, "id: 3\nevent: deployment-event\ndata: ") || !strings.Contains(body, `Building.\nStill building.`) ||
		!strings.Contains(body, "event: done\ndata: {\"reason\":\"window_complete\"}") || strings.Count(body, "id: 3") != 1 {
		t.Fatalf("wrong replay stream: %d %s", recorder.Code, body)
	}
	if reads < 2 || len(h.streams) != 0 {
		t.Fatalf("stream did not poll/release capacity: reads=%d slots=%d", reads, len(h.streams))
	}
}

func TestActivityHTTPStreamCapacityAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	store := activityTestStore{events: func(ctx context.Context, _ string, _ int64, _ int) ([]Event, error) {
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	h := &activityHandler{store: store, streams: make(chan struct{}, 1), window: time.Second, interval: time.Millisecond}
	h.streams <- struct{}{}
	recorder := httptest.NewRecorder()
	h.routes().ServeHTTP(recorder, httptest.NewRequest("GET", httpTestDetailURL+"/stream", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("stream capacity ignored: %d", recorder.Code)
	}
	<-h.streams
	recorder = httptest.NewRecorder()
	h.routes().ServeHTTP(recorder, httptest.NewRequest("GET", httpTestDetailURL+"/stream", nil).WithContext(ctx))
	if len(h.streams) != 0 {
		t.Fatal("canceled stream retained capacity")
	}
}
