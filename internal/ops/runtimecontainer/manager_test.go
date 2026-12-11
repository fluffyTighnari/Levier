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
	"path/filepath"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

func TestEnsureLaunchesWorkspaceContainer(t *testing.T) {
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
		Enabled:           true,
		Image:             "levier-runtime:test",
		GatewayAddr:       "levier:9090",
		Token:             "runtime-token",
		Network:           "levier-mvp_default",
		HostWorkspaceRoot: filepath.Join("host", "workspaces"),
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
	if len(mounts) != 1 {
		t.Fatalf("mounts = %+v", mounts)
	}
	mount := mounts[0].(map[string]any)
	if mount["Target"] != "/workspace" || !strings.Contains(mount["Source"].(string), filepath.Join("demo", "current")) {
		t.Fatalf("mount = %+v", mount)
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
