// Levier — audit endpoint tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/auditstore"
)

type fakeAuditStore struct {
	entries []auditstore.Entry
	filter  auditstore.Filter
}

func (f *fakeAuditStore) Append(_ context.Context, entry auditstore.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakeAuditStore) List(_ context.Context, filter auditstore.Filter) ([]auditstore.Entry, error) {
	f.filter = filter
	return append([]auditstore.Entry(nil), f.entries...), nil
}

func TestAdminAuditList(t *testing.T) {
	store := &fakeAuditStore{entries: []auditstore.Entry{{
		ID: "audit-1", ActorNickname: "alice", Action: "app.status",
		TargetType: "app", TargetID: "app-1", Detail: map[string]any{"status": "disabled"},
	}}}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Audit:      store,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodGet,
		httpServer.URL+"/admin/audit?action=app&target_type=app&target_id=app-1&actor=alice&limit=25",
		"admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body AdminAuditListResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	resp.Body.Close()
	if len(body.Entries) != 1 || body.Entries[0].Action != "app.status" {
		t.Fatalf("entries = %+v", body.Entries)
	}
	if store.filter.Action != "app" || store.filter.TargetType != "app" ||
		store.filter.TargetID != "app-1" || store.filter.Actor != "alice" ||
		store.filter.Limit != 25 {
		t.Fatalf("filter = %+v", store.filter)
	}
}

func TestLogAdminActionWritesAudit(t *testing.T) {
	store := &fakeAuditStore{}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:   "admin-token",
		ConsoleToken: "console-token",
		Audit:        store,
	})
	r := httptest.NewRequest(http.MethodPut, "/admin/apps/app-1/status", nil)
	r.Header.Set("X-Console-Token", "console-token")
	r.Header.Set("X-Console-Actor", "alice")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	r.Header.Set("X-Request-ID", "req-1")
	server.logAdminAction(r, "app.status", "app_id", "app-1", "status", "disabled")

	if len(store.entries) != 1 {
		t.Fatalf("entries = %+v", store.entries)
	}
	entry := store.entries[0]
	if entry.Action != "app.status" || entry.TargetType != "app" || entry.TargetID != "app-1" {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.ActorIP != "203.0.113.9" || entry.ActorNickname != "alice" || entry.RequestID != "req-1" {
		t.Fatalf("actor = %+v", entry)
	}
	if entry.Detail["status"] != "disabled" {
		t.Fatalf("detail = %+v", entry.Detail)
	}
}
