// Levier — host-side local Runtime initialization.
//
// The admin queues a task for a runner; the runner creates a runtime.py
// scaffold and optionally a host virtual environment. The control plane does
// not create a managed Runtime row: the host process registers as observed.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// RuntimeInitStore is the optional host Runtime-init task subset.
type RuntimeInitStore interface {
	CreateRuntimeInitTask(ctx context.Context, input runnerstore.RuntimeInitTaskInput) (runnerstore.RuntimeInitTask, error)
	ClaimRuntimeInitTasks(ctx context.Context, runnerID string, limit int) ([]runnerstore.RuntimeInitTask, error)
	GetRuntimeInitTask(ctx context.Context, taskID string) (runnerstore.RuntimeInitTask, error)
	CompleteRuntimeInitTask(ctx context.Context, runnerID, taskID string, result runnerstore.RuntimeInitResult) (runnerstore.RuntimeInitTask, error)
}

// AdminRuntimeInitTaskRequest is POST /admin/runtime-init-tasks.
type AdminRuntimeInitTaskRequest struct {
	RunnerID         string `json:"runner_id"`
	RuntimeName      string `json:"runtime_name"`
	ProjectDir       string `json:"project_dir"`
	Entrypoint       string `json:"entrypoint,omitempty"`
	RequirementsPath string `json:"requirements_path,omitempty"`
	CreateVenv       bool   `json:"create_venv,omitempty"`
	RecreateVenv     bool   `json:"recreate_venv,omitempty"`
}

func (s *Server) runtimeInitStore() (RuntimeInitStore, bool) {
	if s.cfg.Runners == nil {
		return nil, false
	}
	store, ok := s.cfg.Runners.(RuntimeInitStore)
	return store, ok
}

func (s *Server) claimRuntimeInitTasks(ctx context.Context, runnerID string) []runnerstore.RuntimeInitTask {
	store, ok := s.runtimeInitStore()
	if !ok {
		return nil
	}
	tasks, err := store.ClaimRuntimeInitTasks(ctx, runnerID, 1)
	if err != nil {
		s.log.Warn("claim runtime init tasks failed", "runner_id", runnerID, "err", err)
		return nil
	}
	return tasks
}

func (s *Server) handleAdminCreateRuntimeInitTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "Runtime init tasks are not configured", false)
		return
	}
	var request AdminRuntimeInitTaskRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.RunnerID = strings.TrimSpace(request.RunnerID)
	request.RuntimeName = strings.TrimSpace(request.RuntimeName)
	request.ProjectDir = strings.TrimSpace(request.ProjectDir)
	request.Entrypoint = strings.TrimSpace(request.Entrypoint)
	request.RequirementsPath = strings.TrimSpace(request.RequirementsPath)
	if request.RunnerID == "" || request.RuntimeName == "" || request.ProjectDir == "" {
		writeErrorCode(w, errs.CodeBadRequest, "runner_id, runtime_name, and project_dir are required", false)
		return
	}
	if err := workspace.ValidateRuntimeName(request.RuntimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "runtime_name is invalid", false)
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
	task, err := store.CreateRuntimeInitTask(r.Context(), runnerstore.RuntimeInitTaskInput{
		RunnerID:         request.RunnerID,
		RuntimeName:      request.RuntimeName,
		ProjectDir:       request.ProjectDir,
		Entrypoint:       request.Entrypoint,
		RequirementsPath: request.RequirementsPath,
		CreateVenv:       request.CreateVenv,
		RecreateVenv:     request.RecreateVenv,
	})
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	s.logAdminAction(r, "runtime.init", "runtime_init_task", task.TaskID,
		"runner", task.RunnerID, "runtime", task.RuntimeName)
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) handleAdminGetRuntimeInitTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "Runtime init tasks are not configured", false)
		return
	}
	task, err := store.GetRuntimeInitTask(r.Context(), r.PathValue("task_id"))
	if errors.Is(err, runnerstore.ErrRuntimeInitTaskNotFound) {
		writeErrorCode(w, errs.CodeRuntimeInitTaskNotFound, "runtime init task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "read runtime init task failed", true)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleRunnerRuntimeInitResult(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.runtimeInitStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "Runtime init tasks are not configured", false)
		return
	}
	var result runnerstore.RuntimeInitResult
	if _, ok := s.readJSONBody(w, r, &result, true); !ok {
		return
	}
	task, err := store.CompleteRuntimeInitTask(
		r.Context(),
		strings.TrimSpace(r.PathValue("runner_id")),
		strings.TrimSpace(r.PathValue("task_id")),
		result,
	)
	if errors.Is(err, runnerstore.ErrRuntimeInitTaskNotFound) {
		writeErrorCode(w, errs.CodeRuntimeInitTaskNotFound, "runtime init task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "complete runtime init task failed", true)
		return
	}
	if task.Status == runnerstore.RuntimeInitCompleted {
		if runtimes, ok := s.runtimeStore(); ok {
			if _, err := runtimes.EnsureObservedRuntime(r.Context(), task.RuntimeName); err != nil {
				s.log.Warn("register initialized runtime failed", "runtime", task.RuntimeName, "err", err)
			}
		}
	}
	writeJSON(w, http.StatusOK, task)
}
