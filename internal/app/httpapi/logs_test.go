// Levier — platform log endpoint tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/observe"
)

type fakeLogSource struct {
	filter observe.LogFilter
	logs   []observe.LogEntry
}

func (f *fakeLogSource) List(filter observe.LogFilter) []observe.LogEntry {
	f.filter = filter
	return f.logs
}

func TestAdminLogs(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	source := &fakeLogSource{logs: []observe.LogEntry{
		{At: now, Level: "warn", Message: "workflow retry", Attrs: map[string]any{"run_id": "run-1"}},
	}}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Logs:       source,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodGet,
		httpServer.URL+"/admin/logs?level=warn&run_id=run-1&limit=25&since=2026-12-10T00:00:00Z",
		"admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache-control = %q", resp.Header.Get("Cache-Control"))
	}
	var body AdminLogListResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode logs: %v", err)
	}
	resp.Body.Close()
	if len(body.Logs) != 1 || body.Logs[0].Message != "workflow retry" {
		t.Fatalf("logs = %+v", body.Logs)
	}
	if source.filter.Level != "warn" || source.filter.RunID != "run-1" || source.filter.Limit != 25 {
		t.Fatalf("filter = %+v", source.filter)
	}
	if source.filter.Since.IsZero() {
		t.Fatal("since filter was not parsed")
	}

	for _, path := range []string{
		"/admin/logs?level=trace",
		"/admin/logs?since=nope",
		"/admin/logs?limit=1001",
	} {
		resp := request(t, http.MethodGet, httpServer.URL+path, "admin-token", nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	unauthorized := request(t, http.MethodGet, httpServer.URL+"/admin/logs", "", nil)
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	unauthorized.Body.Close()
}

func TestAdminLogsNotConfigured(t *testing.T) {
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{AdminToken: "admin-token"})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	resp := request(t, http.MethodGet, httpServer.URL+"/admin/logs", "admin-token", nil)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", resp.StatusCode)
	}
	resp.Body.Close()
}
