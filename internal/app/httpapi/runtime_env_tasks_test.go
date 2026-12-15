// Levier — internal/app/httpapi
//
// Managed Runtime workspace environment task tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/runtimecontainer"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

func newRuntimeEnvTestServer(t *testing.T) (*httptest.Server, *fakeRuntimeContainerManager) {
	t.Helper()
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	containers := &fakeRuntimeContainerManager{
		status: runtimecontainer.Status{RuntimeName: "demo", ContainerID: "container-1", Running: true},
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:        "admin-token",
		Workspace:         manager,
		Revisions:         &fakeRevisionStore{},
		Runtimes:          newFakeCanonicalRuntimeStore(),
		RuntimeContainers: containers,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, containers
}

func TestRuntimeVenvTask(t *testing.T) {
	httpServer, containers := newRuntimeEnvTestServer(t)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes", "admin-token",
		[]byte(`{"name":"demo"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create runtime status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	containers.workspaceOutput = "created .venv\nlevier_runtime import: ok\n"
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/demo/workspace/venv", "admin-token",
		[]byte(`{"requirements_path":"requirements.txt","recreate":true}`))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create venv task status = %d", resp.StatusCode)
	}
	var task RuntimeEnvTask
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode venv task: %v", err)
	}
	resp.Body.Close()
	if task.TaskID == "" || task.RuntimeName != "demo" || task.RequirementsPath != "requirements.txt" {
		t.Fatalf("venv task = %+v", task)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-env-tasks/"+task.TaskID, "admin-token", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("get venv task status = %d", resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
			t.Fatalf("decode polled venv task: %v", err)
		}
		resp.Body.Close()
		if task.Status == runtimeEnvCompleted || task.Status == runtimeEnvFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("venv task did not finish: %+v", task)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if task.Status != runtimeEnvCompleted {
		t.Fatalf("venv task = %+v", task)
	}
	if !strings.Contains(task.Output, "levier_runtime import: ok") {
		t.Fatalf("venv output = %q", task.Output)
	}
	if !strings.Contains(containers.workspaceScript, "python -m venv --clear --system-site-packages .venv") ||
		!strings.Contains(containers.workspaceScript, "pip install") ||
		!strings.Contains(containers.workspaceScript, "requirements.txt") {
		t.Fatalf("workspace script = %q", containers.workspaceScript)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-env-tasks/missing", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing venv task status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}
