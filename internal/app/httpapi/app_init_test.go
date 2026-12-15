// Levier — internal/app/httpapi
//
// Host-side App init task API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeAppInitStore struct {
	*fakeRunnerStore
	task runnerstore.AppInitTask
}

func (f *fakeAppInitStore) CreateAppInitTask(_ context.Context, input runnerstore.AppInitTaskInput) (runnerstore.AppInitTask, error) {
	now := time.Now().UTC()
	f.task = runnerstore.AppInitTask{
		TaskID:      "appinit-1",
		RunnerID:    input.RunnerID,
		AppName:     input.AppName,
		ProjectDir:  input.ProjectDir,
		RuntimeName: input.RuntimeName,
		MCPRefs:     input.MCPRefs,
		Status:      runnerstore.AppInitQueued,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return f.task, nil
}

func (f *fakeAppInitStore) ClaimAppInitTasks(_ context.Context, runnerID string, _ int) ([]runnerstore.AppInitTask, error) {
	if f.task.TaskID != "" && f.task.Status == runnerstore.AppInitQueued && f.task.RunnerID == runnerID {
		f.task.Status = runnerstore.AppInitRunning
		now := time.Now().UTC()
		f.task.ClaimedAt = &now
		f.task.UpdatedAt = now
		return []runnerstore.AppInitTask{f.task}, nil
	}
	return []runnerstore.AppInitTask{}, nil
}

func (f *fakeAppInitStore) GetAppInitTask(_ context.Context, taskID string) (runnerstore.AppInitTask, error) {
	if f.task.TaskID != taskID {
		return runnerstore.AppInitTask{}, runnerstore.ErrAppInitTaskNotFound
	}
	return f.task, nil
}

func (f *fakeAppInitStore) SetAppInitIdentity(_ context.Context, runnerID, taskID, appID string) (runnerstore.AppInitTask, error) {
	if f.task.TaskID != taskID || f.task.RunnerID != runnerID || f.task.Status != runnerstore.AppInitRunning || f.task.AppID != "" {
		return runnerstore.AppInitTask{}, runnerstore.ErrAppInitTaskNotReady
	}
	f.task.AppID = appID
	f.task.UpdatedAt = time.Now().UTC()
	return f.task, nil
}

func (f *fakeAppInitStore) CompleteAppInitTask(_ context.Context, runnerID, taskID string, result runnerstore.AppInitResult) (runnerstore.AppInitTask, error) {
	if f.task.TaskID != taskID || f.task.RunnerID != runnerID || f.task.Status != runnerstore.AppInitRunning {
		return runnerstore.AppInitTask{}, runnerstore.ErrAppInitTaskNotFound
	}
	f.task.CredentialsPath = result.CredentialsPath
	f.task.ProjectConfigPath = result.ProjectConfigPath
	f.task.Error = result.Error
	f.task.Status = runnerstore.AppInitCompleted
	if result.Error != "" {
		f.task.Status = runnerstore.AppInitFailed
	}
	now := time.Now().UTC()
	f.task.CompletedAt = &now
	f.task.UpdatedAt = now
	return f.task, nil
}

func newAppInitTestServer(t *testing.T) (*httptest.Server, *fakeAppInitStore, *fakeApps) {
	t.Helper()
	store := &fakeAppInitStore{fakeRunnerStore: &fakeRunnerStore{
		runner: runnerstore.Runner{RunnerID: "host-1", Status: runnerstore.StatusOnline, Online: true},
	}}
	apps := newFakeApps()
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:  "admin-token",
		RunnerToken: "runner-token",
		Runners:     store,
	}, apps)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, store, apps
}

func TestAppInitTaskAPI(t *testing.T) {
	httpServer, store, _ := newAppInitTestServer(t)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/app-init-tasks", "admin-token",
		[]byte(`{"runner_id":"host-1","app_name":"my-app","project_dir":"D:/apps/my-app","runtime_name":"echo1"}`))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create task status = %d", resp.StatusCode)
	}
	var task runnerstore.AppInitTask
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	resp.Body.Close()
	if task.TaskID == "" || task.Status != runnerstore.AppInitQueued || task.AppName != "my-app" {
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
	if len(heartbeat.AppInitTasks) != 1 || heartbeat.AppInitTasks[0].TaskID != task.TaskID {
		t.Fatalf("heartbeat app init tasks = %+v", heartbeat.AppInitTasks)
	}

	resp = requestWithHeaders(t, http.MethodPost,
		httpServer.URL+"/runner/host-1/app-init/"+task.TaskID+"/identity",
		map[string]string{"Authorization": "Bearer runner-token"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("identity status = %d", resp.StatusCode)
	}
	var identity RunnerAppInitIdentityResponse
	if err := json.NewDecoder(resp.Body).Decode(&identity); err != nil {
		t.Fatalf("decode identity: %v", err)
	}
	resp.Body.Close()
	if identity.AppID == "" || identity.APIKey == "" || identity.AppName != "my-app" {
		t.Fatalf("identity = %+v", identity)
	}
	if store.task.AppID != identity.AppID {
		t.Fatalf("stored app id = %q, want %q", store.task.AppID, identity.AppID)
	}

	resp = requestWithHeaders(t, http.MethodPost,
		httpServer.URL+"/runner/host-1/app-init/"+task.TaskID+"/result",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"credentials_path":"D:/apps/my-app/.levier/credentials.json","project_config_path":"D:/apps/my-app/.levier.json"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("result status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("decode completed task: %v", err)
	}
	resp.Body.Close()
	if task.Status != runnerstore.AppInitCompleted || task.CredentialsPath == "" {
		t.Fatalf("completed task = %+v", task)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/app-init-tasks/"+task.TaskID, "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task status = %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read polled task: %v", err)
	}
	if bytes.Contains(body, []byte(identity.APIKey)) {
		t.Fatalf("admin task view leaked the one-time API key")
	}
	if err := json.Unmarshal(body, &task); err != nil {
		t.Fatalf("decode polled task: %v", err)
	}
	if task.Status != runnerstore.AppInitCompleted {
		t.Fatalf("polled task = %+v", task)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/app-init-tasks/missing", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing task status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/app-init-tasks", "admin-token",
		[]byte(`{"runner_id":"host-1","app_name":"my-app","project_dir":"D:/apps/other"}`))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("second create status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if _, err := store.ClaimAppInitTasks(context.Background(), "host-1", 1); err != nil {
		t.Fatalf("ClaimAppInitTasks() error = %v", err)
	}
	resp = requestWithHeaders(t, http.MethodPost,
		httpServer.URL+"/runner/host-1/app-init/"+store.task.TaskID+"/identity",
		map[string]string{"Authorization": "Bearer runner-token"}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate identity status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if store.task.Status != runnerstore.AppInitFailed {
		t.Fatalf("duplicate task status = %q, want failed", store.task.Status)
	}
}
