// Levier — sandbox task HTTP surface.
//
// Admin calls enqueue one revision test. A runner claims it through its
// heartbeat, executes it on the shared revision volume, and posts a bounded
// result back. No admin request can name a host path or execute a command
// directly.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// SandboxTaskStore is the task queue subset used by the admin and runner APIs.
type SandboxTaskStore interface {
	CreateSandboxTask(ctx context.Context, input runnerstore.SandboxTaskInput) (runnerstore.SandboxTask, error)
	ClaimSandboxTasks(ctx context.Context, runnerID string, limit int) ([]runnerstore.SandboxTask, error)
	GetSandboxTask(ctx context.Context, taskID string) (runnerstore.SandboxTask, error)
	CompleteSandboxTask(ctx context.Context, runnerID, taskID string, result runnerstore.SandboxResult) (runnerstore.SandboxTask, error)
}

// AdminSandboxTaskView is the operator projection of one task.
type AdminSandboxTaskView struct {
	TaskID      string     `json:"task_id"`
	RuntimeName string     `json:"runtime_name"`
	RevisionID  string     `json:"revision_id"`
	SourceHash  string     `json:"source_hash"`
	RunnerID    string     `json:"runner_id,omitempty"`
	Status      string     `json:"status"`
	Mode        string     `json:"mode,omitempty"`
	ExitCode    *int       `json:"exit_code,omitempty"`
	Logs        string     `json:"logs,omitempty"`
	DurationMS  int64      `json:"duration_ms"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ClaimedAt   *time.Time `json:"claimed_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

func (s *Server) sandboxTaskStore() (SandboxTaskStore, bool) {
	if s.cfg.SandboxTasks == nil {
		return nil, false
	}
	return s.cfg.SandboxTasks, true
}

func (s *Server) handleAdminRuntimeRevisionTest(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.sandboxTaskStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "sandbox tasks are not configured", false)
		return
	}
	revisions, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	revisionID := strings.TrimSpace(r.PathValue("revision_id"))
	revision, err := revisions.GetRuntimeRevision(r.Context(), runtimeName, revisionID)
	if errors.Is(err, register.ErrRuntimeRevisionNotFound) {
		writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "runtime revision not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get runtime revision failed", true)
		return
	}
	var request runnerstore.SandboxRequest
	if _, ok := s.readJSONBody(w, r, &request, false); !ok {
		return
	}
	if problem := validateSandboxRequest(&request); problem != "" {
		writeErrorCode(w, errs.CodeBadRequest, problem, false)
		return
	}
	task, err := store.CreateSandboxTask(r.Context(), runnerstore.SandboxTaskInput{
		RuntimeName: runtimeName,
		RevisionID:  revision.RevisionID,
		SourceHash:  revision.SourceHash,
		Request:     request,
	})
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "create sandbox task failed", true)
		return
	}
	writeJSON(w, http.StatusAccepted, sandboxTaskView(task))
}

func (s *Server) handleAdminSandboxTask(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.sandboxTaskStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "sandbox tasks are not configured", false)
		return
	}
	task, err := store.GetSandboxTask(r.Context(), r.PathValue("task_id"))
	if errors.Is(err, runnerstore.ErrSandboxTaskNotFound) {
		writeErrorCode(w, errs.CodeSandboxTaskNotFound, "sandbox task not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get sandbox task failed", true)
		return
	}
	writeJSON(w, http.StatusOK, sandboxTaskView(task))
}

func (s *Server) handleRunnerSandboxResult(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.sandboxTaskStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "sandbox tasks are not configured", false)
		return
	}
	var result runnerstore.SandboxResult
	if _, ok := s.readJSONBody(w, r, &result, true); !ok {
		return
	}
	task, err := store.CompleteSandboxTask(r.Context(),
		strings.TrimSpace(r.PathValue("runner_id")),
		strings.TrimSpace(r.PathValue("task_id")),
		result)
	if errors.Is(err, runnerstore.ErrSandboxTaskNotFound) {
		writeErrorCode(w, errs.CodeSandboxTaskNotFound, "sandbox task not found or not claimed by this runner", false)
		return
	}
	if err != nil {
		s.log.Warn("complete sandbox task failed", "task_id", r.PathValue("task_id"), "err", err)
		writeErrorCode(w, errs.CodeInternal, "complete sandbox task failed", true)
		return
	}
	writeJSON(w, http.StatusOK, sandboxTaskView(task))
}

func (s *Server) claimSandboxTasks(ctx context.Context, runnerID string, busy bool) []runnerstore.SandboxTask {
	if busy {
		return nil
	}
	store, ok := s.sandboxTaskStore()
	if !ok {
		return nil
	}
	tasks, err := store.ClaimSandboxTasks(ctx, runnerID, 1)
	if err != nil {
		s.log.Warn("claim sandbox tasks failed", "runner_id", runnerID, "err", err)
		return nil
	}
	return tasks
}

func validateSandboxRequest(request *runnerstore.SandboxRequest) string {
	request.Mode = strings.ToLower(strings.TrimSpace(request.Mode))
	switch request.Mode {
	case "":
		request.Mode = "auto"
	case "auto", "static", "docker":
	default:
		return "mode must be auto, static, or docker"
	}
	request.Image = strings.TrimSpace(request.Image)
	if len(request.Image) > 255 || strings.ContainsAny(request.Image, " \t\r\n\x00") {
		return "image is invalid"
	}
	if len(request.Command) > 64 {
		return "command must have at most 64 arguments"
	}
	for _, arg := range request.Command {
		if arg == "" || len(arg) > 1024 || strings.ContainsRune(arg, '\x00') {
			return "command arguments must be non-empty and at most 1024 bytes"
		}
	}
	if request.Mode == "docker" {
		if request.Image == "" || len(request.Command) == 0 {
			return "docker mode needs an image and command"
		}
	}
	if request.Mode == "auto" && (request.Image != "" || len(request.Command) > 0) {
		if request.Image == "" || len(request.Command) == 0 {
			return "docker mode needs both image and command"
		}
	}
	if request.TimeoutMS < 0 {
		return "timeout_ms must not be negative"
	}
	if request.TimeoutMS > 0 && request.TimeoutMS < 1000 {
		return "timeout_ms must be at least 1000"
	}
	if request.TimeoutMS > 300000 {
		return "timeout_ms must be at most 300000"
	}
	if request.MemoryBytes < 0 || request.MemoryBytes > 2<<30 {
		return "memory_bytes must be between 0 and 2 GiB"
	}
	if request.NanoCPUs < 0 || request.NanoCPUs > 8_000_000_000 {
		return "nano_cpus must be between 0 and 8 CPUs"
	}
	if request.PIDsLimit < 0 || request.PIDsLimit > 4096 {
		return "pids_limit must be between 0 and 4096"
	}
	return ""
}

func sandboxTaskView(task runnerstore.SandboxTask) AdminSandboxTaskView {
	return AdminSandboxTaskView{
		TaskID:      task.TaskID,
		RuntimeName: task.RuntimeName,
		RevisionID:  task.RevisionID,
		SourceHash:  task.SourceHash,
		RunnerID:    task.RunnerID,
		Status:      task.Status,
		Mode:        task.Mode,
		ExitCode:    task.ExitCode,
		Logs:        task.Logs,
		DurationMS:  task.DurationMS,
		LastError:   task.LastError,
		CreatedAt:   task.CreatedAt,
		ClaimedAt:   task.ClaimedAt,
		CompletedAt: task.CompletedAt,
	}
}
