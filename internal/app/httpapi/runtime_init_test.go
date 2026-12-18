// Levier — internal/app/httpapi
//
// Host-side local Runtime init task API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeRuntimeInitStore struct {
	*fakeRunnerStore
	task runnerstore.RuntimeInitTask
}

func (f *fakeRuntimeInitStore) CreateRuntimeInitTask(_ context.Context, input runnerstore.RuntimeInitTaskInput) (runnerstore.RuntimeInitTask, error) {
	now := time.Now().UTC()
	f.task = runnerstore.RuntimeInitTask{
		TaskID:           "runtimeinit-1",
		RunnerID:         input.RunnerID,
		RuntimeName:      input.RuntimeName,
		ProjectDir:       input.ProjectDir,
		Entrypoint:       input.Entrypoint,
		RequirementsPath: input.RequirementsPath,
		CreateVenv:       input.CreateVenv,
		RecreateVenv:     input.RecreateVenv,
		Status:           runnerstore.RuntimeInitQueued,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	return f.task, nil
}

func (f *fakeRuntimeInitStore) ClaimRuntimeInitTasks(_ context.Context, runnerID string, _ int) ([]runnerstore.RuntimeInitTask, error) {
	if f.task.TaskID != "" && f.task.Status == runnerstore.RuntimeInitQueued && f.task.RunnerID == runnerID {
		f.task.Status = runnerstore.RuntimeInitRunning
		now := time.Now().UTC()
		f.task.ClaimedAt = &now
		f.task.UpdatedAt = now
		return []runnerstore.RuntimeInitTask{f.task}, nil
	}
	return []runnerstore.RuntimeInitTask{}, nil
}

func (f *fakeRuntimeInitStore) GetRuntimeInitTask(_ context.Context, taskID string) (runnerstore.RuntimeInitTask, error) {
	if f.task.TaskID != taskID {
		return runnerstore.RuntimeInitTask{}, runnerstore.ErrRuntimeInitTaskNotFound
	}
	return f.task, nil
}

func (f *fakeRuntimeInitStore) CompleteRuntimeInitTask(_ context.Context, runnerID, taskID string, result runnerstore.RuntimeInitResult) (runnerstore.RuntimeInitTask, error) {
	if f.task.TaskID != taskID || f.task.RunnerID != runnerID || f.task.Status != runnerstore.RuntimeInitRunning {
		return runnerstore.RuntimeInitTask{}, runnerstore.ErrRuntimeInitTaskNotFound
	}
	f.task.EntrypointPath = result.EntrypointPath
	f.task.VenvPath = result.VenvPath
	f.task.PythonPath = result.PythonPath
	f.task.Output = result.Output
	f.task.Error = result.Error
	f.task.Status = runnerstore.RuntimeInitCompleted
	if result.Error != "" {
		f.task.Status = runnerstore.RuntimeInitFailed
	}
	now := time.Now().UTC()
	f.task.CompletedAt = &now
	f.task.UpdatedAt = now
	return f.task, nil
}

func newRuntimeInitTestServer(t *testing.T) (*httptest.Server, *fakeRuntimeInitStore, *fakeCanonicalRuntimeStore) {
	t.Helper()
	store := &fakeRuntimeInitStore{fakeRunnerStore: &fakeRunnerStore{
		runner: runnerstore.Runner{RunnerID: "host-1", Status: runnerstore.StatusOnline, Online: true},
	}}
	runtimes := newFakeCanonicalRuntimeStore()
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:  "admin-token",
		RunnerToken: "runner-token",
		Runners:     store,
		Runtimes:    runtimes,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, store, runtimes
}

func TestRuntimeInitTaskAPI(t *testing.T) {
	httpServer, _, _ := newRuntimeInitTestServer(t)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtime-init-tasks", "admin-token",
		[]byte(`{"runner_id":"host-1","runtime_name":"my-runtime","project_dir":"D:/runtimes/my-runtime","entrypoint":"runtime.py","requirements_path":"requirements.txt","create_venv":true,"recreate_venv":true}`))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create task status = %d", resp.StatusCode)
	}
	var task runnerstore.RuntimeInitTask
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	resp.Body.Close()
	if task.TaskID == "" || task.Status != runnerstore.RuntimeInitQueued || task.RuntimeName != "my-runtime" ||
		!task.CreateVenv || !task.RecreateVenv {
		t.Fatalf("task = %+v", task)
	}

	resp = requestWithHeaders(t, http.MethodPost, httpServer.URL+"/runner/host-1/heartbeat",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"processes":[]}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat status = %d", resp.StatusCode)
	}
	var heartbeat RunnerHeartbeatResponse
	if err := json.NewDecoder(resp.Body).Decode(&heartbeat); err != nil {
		t.Fatalf("decode heartbeat: %v", err)
	}
	resp.Body.Close()
	if len(heartbeat.RuntimeInitTasks) != 1 || heartbeat.RuntimeInitTasks[0].TaskID != task.TaskID {
		t.Fatalf("heartbeat runtime init tasks = %+v", heartbeat.RuntimeInitTasks)
	}

	resp = requestWithHeaders(t, http.MethodPost,
		httpServer.URL+"/runner/host-1/runtime-init/"+task.TaskID+"/result",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"entrypoint_path":"D:/runtimes/my-runtime/runtime.py","venv_path":"D:/runtimes/my-runtime/.venv","python_path":"D:/runtimes/my-runtime/.venv/Scripts/python.exe","output":"created runtime.py\nlevier_runtime import: ok\n"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("result status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode completed task: %v", err)
	}
	resp.Body.Close()
	if task.Status != runnerstore.RuntimeInitCompleted || task.PythonPath == "" ||
		task.EntrypointPath == "" || task.VenvPath == "" {
		t.Fatalf("completed task = %+v", task)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list runtimes status = %d", resp.StatusCode)
	}
	var listed AdminRuntimeListResponse
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatalf("decode runtimes: %v", err)
	}
	resp.Body.Close()
	if len(listed.Runtimes) != 1 || listed.Runtimes[0].RuntimeName != "my-runtime" ||
		listed.Runtimes[0].SourceKind != "external" || listed.Runtimes[0].Editable {
		t.Fatalf("registered runtimes = %+v", listed.Runtimes)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-init-tasks/"+task.TaskID, "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode polled task: %v", err)
	}
	resp.Body.Close()
	if task.Status != runnerstore.RuntimeInitCompleted {
		t.Fatalf("polled task = %+v", task)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-init-tasks/missing", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing task status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}
