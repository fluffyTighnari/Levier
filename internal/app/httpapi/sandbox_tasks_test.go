// Levier — internal/app/httpapi
//
// Sandbox task API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeSandboxStore struct {
	task runnerstore.SandboxTask
}

func (f *fakeSandboxStore) CreateSandboxTask(_ context.Context, input runnerstore.SandboxTaskInput) (runnerstore.SandboxTask, error) {
	f.task = runnerstore.SandboxTask{
		TaskID:      "sbx-1",
		RuntimeName: input.RuntimeName,
		RevisionID:  input.RevisionID,
		SourceHash:  input.SourceHash,
		Status:      runnerstore.SandboxQueued,
		Request:     input.Request,
		CreatedAt:   time.Now().UTC(),
	}
	return f.task, nil
}

func (f *fakeSandboxStore) ClaimSandboxTasks(_ context.Context, runnerID string, _ int) ([]runnerstore.SandboxTask, error) {
	if f.task.TaskID != "" && f.task.Status == runnerstore.SandboxQueued {
		f.task.Status = runnerstore.SandboxRunning
		f.task.RunnerID = runnerID
		return []runnerstore.SandboxTask{f.task}, nil
	}
	return []runnerstore.SandboxTask{}, nil
}

func (f *fakeSandboxStore) GetSandboxTask(_ context.Context, taskID string) (runnerstore.SandboxTask, error) {
	if f.task.TaskID != taskID {
		return runnerstore.SandboxTask{}, runnerstore.ErrSandboxTaskNotFound
	}
	return f.task, nil
}

func (f *fakeSandboxStore) CompleteSandboxTask(_ context.Context, runnerID, taskID string, result runnerstore.SandboxResult) (runnerstore.SandboxTask, error) {
	if f.task.TaskID != taskID {
		return runnerstore.SandboxTask{}, runnerstore.ErrSandboxTaskNotFound
	}
	f.task.RunnerID = runnerID
	f.task.Mode = result.Mode
	f.task.ExitCode = result.ExitCode
	f.task.Logs = result.Logs
	f.task.DurationMS = result.DurationMS
	f.task.LastError = result.Error
	f.task.Status = runnerstore.SandboxCompleted
	if result.Error != "" {
		f.task.Status = runnerstore.SandboxFailed
	}
	now := time.Now().UTC()
	f.task.CompletedAt = &now
	return f.task, nil
}

func newSandboxTestServer(t *testing.T) (*httptest.Server, *fakeSandboxStore) {
	t.Helper()
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	revisions := &fakeRevisionStore{}
	hash := fmt.Sprintf("%064x", 1)
	if _, err := revisions.CreateRuntimeRevision(context.Background(), register.RuntimeRevisionInput{
		RuntimeName: "echo1", SourceHash: hash, SourcePath: "revisions/" + hash,
	}); err != nil {
		t.Fatalf("CreateRuntimeRevision() error = %v", err)
	}
	sandboxStore := &fakeSandboxStore{}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:   "admin-token",
		RunnerToken:  "runner-token",
		Workspace:    manager,
		Revisions:    revisions,
		SandboxTasks: sandboxStore,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, sandboxStore
}

func TestSandboxTaskAPI(t *testing.T) {
	httpServer, store := newSandboxTestServer(t)
	// The fake revision store assigns rev-1 to the first revision.
	revisionID := "rev-1"
	_ = store
	resp := request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revisionID+"/test", "admin-token",
		[]byte(`{"mode":"static","timeout_ms":30000}`))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create task status = %d", resp.StatusCode)
	}
	var task AdminSandboxTaskView
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	resp.Body.Close()
	if task.TaskID != "sbx-1" || task.Status != runnerstore.SandboxQueued || task.RevisionID != revisionID {
		t.Fatalf("task = %+v", task)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/sandbox-tasks/"+task.TaskID, "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = requestWithHeaders(t, http.MethodPost,
		httpServer.URL+"/runner/runner-1/sandbox/"+task.TaskID+"/result",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"mode":"static","exit_code":0,"logs":"ok","duration_ms":12}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("result status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode result task: %v", err)
	}
	resp.Body.Close()
	if task.Status != runnerstore.SandboxCompleted || task.Mode != "static" ||
		task.ExitCode == nil || *task.ExitCode != 0 || task.DurationMS != 12 {
		t.Fatalf("completed task = %+v", task)
	}

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/missing/test", "admin-token",
		[]byte(`{"mode":"static"}`))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing revision status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revisionID+"/test", "admin-token",
		[]byte(`{"mode":"docker"}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid docker request status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revisionID+"/test", "admin-token",
		[]byte(`{"mode":"nonsense"}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid mode status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/sandbox-tasks/missing", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing task status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}
