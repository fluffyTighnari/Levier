// Levier — internal/runtime/sandbox
//
// Docker Engine managed-container listing tests.
//
// Copyright 2026 The Levier Authors.
package sandbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

func TestDockerProviderListManagedFiltersByLabel(t *testing.T) {
	var gotAll string
	var gotFilters map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/version" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44"}`))
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/v1.44/containers/json" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAll = r.URL.Query().Get("all")
		if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &gotFilters); err != nil {
			t.Errorf("decode filters: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"Id":      "cid-running",
				"Labels":  map[string]string{sandbox.LabelManaged: sandbox.ManagedSandbox, sandbox.LabelRun: "run-1"},
				"State":   "running",
				"Created": int64(1_800_000_000),
			},
			{
				"Id":      "cid-exited",
				"Labels":  map[string]string{sandbox.LabelManaged: sandbox.ManagedSandbox},
				"State":   "exited",
				"Created": int64(1_800_000_100),
			},
		})
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	containers, err := provider.ListManaged(context.Background())
	if err != nil {
		t.Fatalf("ListManaged() error = %v", err)
	}

	if gotAll != "true" {
		t.Errorf("all = %q, want true so exited containers are visible", gotAll)
	}
	wantLabel := sandbox.LabelManaged + "=" + sandbox.ManagedSandbox
	if len(gotFilters["label"]) != 1 || gotFilters["label"][0] != wantLabel {
		t.Errorf("filters = %v, want label %q", gotFilters, wantLabel)
	}
	if len(containers) != 2 {
		t.Fatalf("ListManaged() = %+v, want two containers", containers)
	}
	first := containers[0]
	if first.ID != "cid-running" || first.RunID != "run-1" || !first.Running() {
		t.Errorf("first container = %+v, want running cid-running for run-1", first)
	}
	if !first.CreatedAt.Equal(time.Unix(1_800_000_000, 0).UTC()) {
		t.Errorf("first CreatedAt = %v, want the engine timestamp", first.CreatedAt)
	}
	second := containers[1]
	if second.ID != "cid-exited" || second.RunID != "" || second.Running() {
		t.Errorf("second container = %+v, want exited cid-exited with no run", second)
	}
}

func TestDockerProviderListManagedReturnsEngineError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeDockerError(w, http.StatusInternalServerError, "list failed")
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	if _, err := provider.ListManaged(context.Background()); err == nil {
		t.Fatal("ListManaged() error = nil, want the engine failure")
	}
}
