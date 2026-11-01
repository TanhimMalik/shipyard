package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadHandlersUseTheirSpecificRoutes(t *testing.T) {
	activity := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Handler", "activity") })
	logs := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Handler", "logs") })
	server := New(Config{}, nil, nil, ReadHandlers{Activity: activity, Logs: logs})
	for _, path := range []string{"/api/overview", "/api/projects/00000000-0000-4000-8000-000000000001/status", "/api/projects/00000000-0000-4000-8000-000000000001/instances", "/api/deployments/00000000-0000-4000-8000-000000000001/events", "/api/deployments/00000000-0000-4000-8000-000000000001/stream", "/api/deployments/00000000-0000-4000-8000-000000000001/logs"} {
		response := httptest.NewRecorder()
		server.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
		want := "activity"
		if path[len(path)-5:] == "/logs" {
			want = "logs"
		}
		if response.Code != http.StatusOK || response.Header().Get("Handler") != want {
			t.Fatalf("%s: status=%d handler=%q", path, response.Code, response.Header().Get("Handler"))
		}
	}
	response := httptest.NewRecorder()
	server.Handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/health", nil))
	if response.Code != http.StatusOK || response.Header().Get("Handler") != "" {
		t.Fatal("read handlers intercepted process health")
	}
}
