// Levier — internal/ops/runtimecontainer
//
// Runtime container manager tests.
//
// Copyright 2026 The Levier Authors.
package runtimecontainer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

type fakeRevisionResolver struct{}

func (fakeRevisionResolver) GetRuntimeRevision(context.Context, string, string) (register.RuntimeRevision, error) {
	return register.RuntimeRevision{SourceHash: "abc123"}, nil
}

func TestEnsureLaunchesWorkspaceContainer(t *testing.T) {
	controlRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(controlRoot, "demo", "current", ".venv"), 0o755); err != nil {
		t.Fatalf("create test venv: %v", err)
	}
	var created map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/containers/levier-runtime-demo/json"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"no such container"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Errorf("decode create: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"container-1"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/container-1/start"):
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	manager, err := New(server.URL, "v1.44", Options{
		Enabled:              true,
		Image:                "levier-runtime:test",
		GatewayAddr:          "levier:9090",
		Token:                "runtime-token",
		Network:              "levier-mvp_default",
		HostWorkspaceRoot:    filepath.Join("host", "workspaces"),
		HostRevisionRoot:     filepath.Join("host", "revisions"),
		ControlWorkspaceRoot: controlRoot,
		Revisions:            fakeRevisionResolver{},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	runtime := runtimestore.Runtime{
		RuntimeName:       "demo",
		Entrypoint:        "runtime.py",
		ActiveRevisionID:  "rev-1",
		MaxConcurrentRuns: 2,
		Labels:            map[string]string{"pool": "local"},
	}
	status, err := manager.Ensure(context.Background(), runtime)
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	if status.ContainerID != "container-1" || !status.Running || status.Revision != "rev-1" {
		t.Fatalf("status = %+v", status)
	}
	if created["Image"] != "levier-runtime:test" || created["User"] != "65534:65534" {
		t.Fatalf("created image/user = %v/%v", created["Image"], created["User"])
	}
	entrypoint, _ := created["Entrypoint"].([]any)
	if len(entrypoint) != 3 || entrypoint[0] != "/bin/sh" || entrypoint[1] != "-c" ||
		!strings.Contains(entrypoint[2].(string), "runtime.py") {
		t.Fatalf("entrypoint = %v", created["Entrypoint"])
	}
	env, _ := created["Env"].([]any)
	joined := make([]string, 0, len(env))
	for _, value := range env {
		joined = append(joined, value.(string))
	}
	envText := strings.Join(joined, "\n")
	for _, want := range []string{
		"LEVIER_RUNTIME_NAME=demo",
		"LEVIER_RUNTIME_INSTANCE_ID=runtime-demo",
		"LEVIER_RUNTIME_TOKEN=runtime-token",
		"LEVIER_RUNTIME_MAX_CONCURRENT_RUNS=2",
		"LEVIER_RUNTIME_LABELS=pool=local",
	} {
		if !strings.Contains(envText, want) {
			t.Fatalf("env missing %q in %s", want, envText)
		}
	}
	hostConfig, _ := created["HostConfig"].(map[string]any)
	if hostConfig["ReadonlyRootfs"] != true || hostConfig["NetworkMode"] != "levier-mvp_default" {
		t.Fatalf("host config = %+v", hostConfig)
	}
	mounts, _ := hostConfig["Mounts"].([]any)
	if len(mounts) != 2 {
		t.Fatalf("mounts = %+v", mounts)
	}
	mount := mounts[0].(map[string]any)
	if mount["Target"] != "/workspace" || !strings.Contains(mount["Source"].(string), filepath.Join("revisions", "abc123")) ||
		mount["ReadOnly"] != true {
		t.Fatalf("revision mount = %+v", mount)
	}
	venv := mounts[1].(map[string]any)
	if venv["Target"] != "/venv" || venv["ReadOnly"] != true {
		t.Fatalf("venv mount = %+v", venv)
	}
}

func TestEnsureRequiresActiveRevision(t *testing.T) {
	manager, err := New("tcp://127.0.0.1:1", "v1.44", Options{
		Enabled: true, Image: "levier-runtime:test", GatewayAddr: "levier:9090",
		Token: "runtime-token", Network: "levier_default",
		HostWorkspaceRoot: "host/workspaces", HostRevisionRoot: "host/revisions",
		Revisions: fakeRevisionResolver{},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := manager.Ensure(context.Background(), runtimestore.Runtime{RuntimeName: "demo"}); err == nil {
		t.Fatal("Ensure() without active revision succeeded")
	}
}

func TestManagerDisabled(t *testing.T) {
	manager, err := New("", "", Options{Enabled: false})
	if err != nil {
		t.Fatalf("New(disabled) error = %v", err)
	}
	if manager.Enabled() {
		t.Fatal("disabled manager reports enabled")
	}
	if _, err := manager.Ensure(context.Background(), runtimestore.Runtime{RuntimeName: "demo"}); err != ErrDisabled {
		t.Fatalf("Ensure() error = %v", err)
	}
}
