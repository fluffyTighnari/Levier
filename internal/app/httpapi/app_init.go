// Levier — host-side App project initialization.
//
// Admin queues a task; a runner claims it, asks for a one-time App key, writes
// only .levier.json and project credentials, and reports the paths. App source
// code and Python environments are never written by the control plane.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// AppInitStore is the optional App-init task subset of the runner store.
type AppInitStore interface {
	CreateAppInitTask(ctx context.Context, input runnerstore.AppInitTaskInput) (runnerstore.AppInitTask, error)
	ClaimAppInitTasks(ctx context.Context, runnerID string, limit int) ([]runnerstore.AppInitTask, error)
	GetAppInitTask(ctx context.Context, taskID string) (runnerstore.AppInitTask, error)
	SetAppInitIdentity(ctx context.Context, runnerID, taskID, appID string) (runnerstore.AppInitTask, error)
	CompleteAppInitTask(ctx context.Context, runnerID, taskID string, result runnerstore.AppInitResult) (runnerstore.AppInitTask, error)
}

// AdminAppInitTaskRequest is the POST /admin/app-init-tasks body.
type AdminAppInitTaskRequest struct {
	RunnerID    string `json:"runner_id"`
	AppName     string `json:"app_name"`
	ProjectDir  string `json:"project_dir"`
	RuntimeName string `json:"runtime_name,omitempty"`
	MCPRefs     string `json:"mcp_refs,omitempty"`
}

// RunnerAppInitIdentityResponse is the one-time identity returned to a runner.
type RunnerAppInitIdentityResponse struct {
	AppID   string `json:"app_id"`
	AppName string `json:"app_name"`
	APIKey  string `json:"api_key"`
}

func (s *Server) appInitStore() (AppInitStore, bool) {
	if s.cfg.Runners == nil {
		return nil, false
	}
	store, ok := s.cfg.Runners.(AppInitStore)
	return store, ok
}

func (s *Server) claimAppInitTasks(ctx context.Context, runnerID string) []runnerstore.AppInitTask {
	store, ok := s.appInitStore()
	if !ok {
		return nil
	}
	tasks, err := store.ClaimAppInitTasks(ctx, runnerID, 1)
	if err != nil {
		s.log.Warn("claim app init tasks failed", "runner_id", runnerID, "err", err)
		return nil
	}
	return tasks
}

func (s *Server) handleAdminCreateAppInitTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.appInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "App init tasks are not configured", false)
		return
	}
	var request AdminAppInitTaskRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.RunnerID = strings.TrimSpace(request.RunnerID)
	request.AppName = strings.TrimSpace(request.AppName)
	request.ProjectDir = strings.TrimSpace(request.ProjectDir)
	request.RuntimeName = strings.TrimSpace(request.RuntimeName)
	request.MCPRefs = strings.TrimSpace(request.MCPRefs)
	if request.RunnerID == "" || request.AppName == "" || request.ProjectDir == "" {
		writeErrorCode(w, errs.CodeBadRequest, "runner_id, app_name, and project_dir are required", false)
		return
	}
	runners, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	list, err := runners.ListRunners(r.Context())
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runners failed", true)
		return
	}
	found := false
	for _, runner := range list {
		if runner.RunnerID == request.RunnerID {
			found = true
			break
		}
	}
	if !found {
		writeErrorCode(w, errs.CodeRunnerNotFound, "runner not found", false)
		return
	}
	task, err := store.CreateAppInitTask(r.Context(), runnerstore.AppInitTaskInput{
		RunnerID:    request.RunnerID,
		AppName:     request.AppName,
		ProjectDir:  request.ProjectDir,
		RuntimeName: request.RuntimeName,
		MCPRefs:     request.MCPRefs,
	})
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	s.logAdminAction(r, "app.init", "app_init_task", task.TaskID,
		"runner", task.RunnerID, "app_name", task.AppName)
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) handleAdminGetAppInitTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.appInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "App init tasks are not configured", false)
		return
	}
	task, err := store.GetAppInitTask(r.Context(), r.PathValue("task_id"))
	if errors.Is(err, runnerstore.ErrAppInitTaskNotFound) {
		writeErrorCode(w, errs.CodeAppInitTaskNotFound, "app init task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "read app init task failed", true)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleRunnerAppInitIdentity(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.appInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "App init tasks are not configured", false)
		return
	}
	runnerID := strings.TrimSpace(r.PathValue("runner_id"))
	taskID := strings.TrimSpace(r.PathValue("task_id"))
	task, err := store.GetAppInitTask(r.Context(), taskID)
	if errors.Is(err, runnerstore.ErrAppInitTaskNotFound) {
		writeErrorCode(w, errs.CodeAppInitTaskNotFound, "app init task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "read app init task failed", true)
		return
	}
	if task.RunnerID != runnerID || task.Status != runnerstore.AppInitRunning || task.AppID != "" {
		writeErrorCode(w, errs.CodeAppInitTaskNotReady, "app init task is not ready for this runner", false)
		return
	}
	if s.apps == nil {
		_, _ = store.CompleteAppInitTask(r.Context(), runnerID, taskID, runnerstore.AppInitResult{
			Error: "App registry is not configured",
		})
		writeErrorCode(w, errs.CodeNotImplemented, "App registry is not configured", false)
		return
	}
	app, key, created, err := s.apps.RegisterApp(r.Context(), task.AppName, false)
	if err != nil {
		_, _ = store.CompleteAppInitTask(r.Context(), runnerID, taskID, runnerstore.AppInitResult{
			Error: "create App identity failed: " + err.Error(),
		})
		writeErrorCode(w, errs.CodeInternal, "create App identity failed", true)
		return
	}
	if !created || key == "" {
		_, _ = store.CompleteAppInitTask(r.Context(), runnerID, taskID, runnerstore.AppInitResult{
			Error: "an App with this name already exists",
		})
		writeErrorCode(w, errs.CodeAppNameConflict,
			"an App with this name already exists; choose another name or recover its credentials", false)
		return
	}
	if _, err := store.SetAppInitIdentity(r.Context(), runnerID, taskID, app.AppID); err != nil {
		_, _ = store.CompleteAppInitTask(r.Context(), runnerID, taskID, runnerstore.AppInitResult{
			Error: "record App identity failed: " + err.Error(),
		})
		writeErrorCode(w, errs.CodeInternal, "record App identity failed", true)
		return
	}
	writeJSON(w, http.StatusOK, RunnerAppInitIdentityResponse{
		AppID: app.AppID, AppName: app.Name, APIKey: key,
	})
}

func (s *Server) handleRunnerAppInitResult(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.appInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "App init tasks are not configured", false)
		return
	}
	var result runnerstore.AppInitResult
	if _, ok := s.readJSONBody(w, r, &result, true); !ok {
		return
	}
	task, err := store.CompleteAppInitTask(
		r.Context(),
		strings.TrimSpace(r.PathValue("runner_id")),
		strings.TrimSpace(r.PathValue("task_id")),
		result,
	)
	if errors.Is(err, runnerstore.ErrAppInitTaskNotFound) {
		writeErrorCode(w, errs.CodeAppInitTaskNotFound, "app init task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "complete app init task failed", true)
		return
	}
	writeJSON(w, http.StatusOK, task)
}
