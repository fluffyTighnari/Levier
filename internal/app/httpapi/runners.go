// Levier — host runner and managed-process HTTP surface.
//
// Runner endpoints are authenticated by a dedicated runner token and are not
// reachable through the browser console. Admin endpoints only change desired
// state; the host runner decides how to execute an approved local spec.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// RunnerStore is the host-agent and managed-process subset used by HTTP.
type RunnerStore interface {
	Register(ctx context.Context, registration runnerstore.Registration, ttl time.Duration) (runnerstore.Runner, []runnerstore.ManagedProcess, error)
	Heartbeat(ctx context.Context, heartbeat runnerstore.Heartbeat, ttl time.Duration) (runnerstore.Runner, []runnerstore.ManagedProcess, error)
	ListRunners(ctx context.Context) ([]runnerstore.Runner, error)
	ListProcesses(ctx context.Context, filter runnerstore.ProcessFilter) ([]runnerstore.ManagedProcess, error)
	GetProcess(ctx context.Context, runnerID, name string) (runnerstore.ManagedProcess, error)
	SetDesiredState(ctx context.Context, runnerID, name, desired string) (runnerstore.ManagedProcess, error)
	SetRestartRequest(ctx context.Context, runnerID, name, revisionID, sourceHash string) (runnerstore.ManagedProcess, error)
	AppendLogs(ctx context.Context, runnerID string, entries []runnerstore.LogInput) error
	ListLogs(ctx context.Context, filter runnerstore.LogFilter) ([]runnerstore.LogEntry, error)
}

// RunnerRegisterResponse tells a runner how often to heartbeat and what the
// control plane currently wants its approved processes to do.
type RunnerRegisterResponse struct {
	Runner              runnerstore.Runner            `json:"runner"`
	HeartbeatIntervalMS int64                         `json:"heartbeat_interval_ms"`
	Processes           []runnerstore.ManagedProcess  `json:"processes"`
	SandboxTasks        []runnerstore.SandboxTask     `json:"sandbox_tasks,omitempty"`
	AppInitTasks        []runnerstore.AppInitTask     `json:"app_init_tasks,omitempty"`
	RuntimeInitTasks    []runnerstore.RuntimeInitTask `json:"runtime_init_tasks,omitempty"`
}

// RunnerHeartbeatResponse returns desired state after a lease renewal.
type RunnerHeartbeatResponse struct {
	Runner           runnerstore.Runner            `json:"runner"`
	Processes        []runnerstore.ManagedProcess  `json:"processes"`
	SandboxTasks     []runnerstore.SandboxTask     `json:"sandbox_tasks,omitempty"`
	AppInitTasks     []runnerstore.AppInitTask     `json:"app_init_tasks,omitempty"`
	RuntimeInitTasks []runnerstore.RuntimeInitTask `json:"runtime_init_tasks,omitempty"`
}

// RunnerDesiredResponse is the explicit desired-state read.
type RunnerDesiredResponse struct {
	Processes []runnerstore.ManagedProcess `json:"processes"`
}

// RunnerLogsRequest is the POST /runner/{id}/logs body.
type RunnerLogsRequest struct {
	Entries []runnerstore.LogInput `json:"entries"`
}

// RunnerLogsResponse acknowledges a log batch.
type RunnerLogsResponse struct {
	Accepted int `json:"accepted"`
}

// AdminRunnerListResponse is GET /admin/runners.
type AdminRunnerListResponse struct {
	Runners []runnerstore.Runner `json:"runners"`
}

// AdminRunnerSetupResponse returns the shared tokens needed to bootstrap a host
// Runner and its host-local Runtime specs from the admin Console.
type AdminRunnerSetupResponse struct {
	RunnerToken  string `json:"runner_token"`
	RuntimeToken string `json:"runtime_token,omitempty"`
}

// AdminManagedProcessListResponse is GET /admin/managed-processes.
type AdminManagedProcessListResponse struct {
	Processes []runnerstore.ManagedProcess `json:"processes"`
}

// ManagedProcessActionRequest selects the runner for a start/stop action.
type ManagedProcessActionRequest struct {
	RunnerID string `json:"runner_id"`
}

// AdminManagedProcessActionResponse is the start/stop result.
type AdminManagedProcessActionResponse struct {
	Process runnerstore.ManagedProcess `json:"process"`
	Warning string                     `json:"warning,omitempty"`
}

// AdminManagedProcessLogsResponse is the process log tail.
type AdminManagedProcessLogsResponse struct {
	RunnerID string                 `json:"runner_id"`
	Name     string                 `json:"name"`
	Logs     []runnerstore.LogEntry `json:"logs"`
}

func (s *Server) isRunner(r *http.Request) bool {
	token := strings.TrimSpace(s.cfg.RunnerToken)
	if token == "" {
		return false
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) < len("bearer ") || !strings.EqualFold(auth[:len("bearer ")], "bearer ") {
		return false
	}
	provided := strings.TrimSpace(auth[len("bearer "):])
	return subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func (s *Server) requireRunner(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(s.cfg.RunnerToken) == "" {
		writeErrorCode(w, errs.CodeNotImplemented, "runner registration is not configured", false)
		return false
	}
	if !s.isRunner(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "runner token is required", false)
		return false
	}
	return true
}

func (s *Server) runnerStore() (RunnerStore, bool) {
	if s.cfg.Runners == nil || strings.TrimSpace(s.cfg.RunnerToken) == "" {
		return nil, false
	}
	return s.cfg.Runners, true
}

func (s *Server) handleRunnerRegister(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	var request runnerstore.Registration
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	runner, processes, err := store.Register(r.Context(), request, s.runnerLeaseTTL())
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	writeJSON(w, http.StatusOK, RunnerRegisterResponse{
		Runner:              runner,
		HeartbeatIntervalMS: 2000,
		Processes:           processes,
		SandboxTasks:        s.claimSandboxTasks(r.Context(), runner.RunnerID, false),
		AppInitTasks:        s.claimAppInitTasks(r.Context(), runner.RunnerID),
		RuntimeInitTasks:    s.claimRuntimeInitTasks(r.Context(), runner.RunnerID),
	})
}

func (s *Server) handleRunnerHeartbeat(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	var request runnerstore.Heartbeat
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.RunnerID = strings.TrimSpace(r.PathValue("runner_id"))
	runner, processes, err := store.Heartbeat(r.Context(), request, s.runnerLeaseTTL())
	if errors.Is(err, runnerstore.ErrRunnerNotFound) {
		writeErrorCode(w, errs.CodeRunnerNotFound, "runner not found", false)
		return
	}
	if err != nil {
		s.log.Warn("runner heartbeat failed", "runner_id", request.RunnerID, "err", err)
		writeErrorCode(w, errs.CodeInternal, "runner heartbeat failed", true)
		return
	}
	writeJSON(w, http.StatusOK, RunnerHeartbeatResponse{
		Runner:           runner,
		Processes:        processes,
		SandboxTasks:     s.claimSandboxTasks(r.Context(), request.RunnerID, request.SandboxBusy),
		AppInitTasks:     s.claimAppInitTasks(r.Context(), request.RunnerID),
		RuntimeInitTasks: s.claimRuntimeInitTasks(r.Context(), request.RunnerID),
	})
}

func (s *Server) handleRunnerDesired(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	processes, err := store.ListProcesses(r.Context(), runnerstore.ProcessFilter{
		RunnerID: strings.TrimSpace(r.PathValue("runner_id")),
	})
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list desired processes failed", true)
		return
	}
	writeJSON(w, http.StatusOK, RunnerDesiredResponse{Processes: processes})
}

func (s *Server) handleRunnerLogs(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunner(w, r) {
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	var request RunnerLogsRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	if err := store.AppendLogs(r.Context(), strings.TrimSpace(r.PathValue("runner_id")), request.Entries); err != nil {
		s.log.Warn("append runner logs failed", "runner_id", r.PathValue("runner_id"), "err", err)
		writeErrorCode(w, errs.CodeInternal, "append runner logs failed", true)
		return
	}
	writeJSON(w, http.StatusOK, RunnerLogsResponse{Accepted: len(request.Entries)})
}

func (s *Server) handleAdminRunnerSetup(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runnerToken := strings.TrimSpace(s.cfg.RunnerToken)
	if runnerToken == "" {
		writeErrorCode(w, errs.CodeNotImplemented, "runner token is not configured", false)
		return
	}
	writeJSON(w, http.StatusOK, AdminRunnerSetupResponse{
		RunnerToken:  runnerToken,
		RuntimeToken: strings.TrimSpace(s.cfg.RuntimeToken),
	})
}

func (s *Server) handleAdminListRunners(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	runners, err := store.ListRunners(r.Context())
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runners failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminRunnerListResponse{Runners: runners})
}

func (s *Server) handleAdminListManagedProcesses(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	processes, err := store.ListProcesses(r.Context(), runnerstore.ProcessFilter{
		RunnerID: strings.TrimSpace(r.URL.Query().Get("runner_id")),
		Kind:     strings.TrimSpace(r.URL.Query().Get("kind")),
	})
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list managed processes failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminManagedProcessListResponse{Processes: processes})
}

func (s *Server) handleAdminManagedProcessStart(w http.ResponseWriter, r *http.Request) {
	s.handleAdminManagedProcessAction(w, r, runnerstore.DesiredRunning)
}

func (s *Server) handleAdminManagedProcessStop(w http.ResponseWriter, r *http.Request) {
	s.handleAdminManagedProcessAction(w, r, runnerstore.DesiredStopped)
}

func (s *Server) handleAdminManagedProcessAction(w http.ResponseWriter, r *http.Request, desired string) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	var request ManagedProcessActionRequest
	if _, ok := s.readJSONBody(w, r, &request, false); !ok {
		return
	}
	runnerID := strings.TrimSpace(request.RunnerID)
	if runnerID == "" {
		writeErrorCode(w, errs.CodeBadRequest, "runner_id is required", false)
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeErrorCode(w, errs.CodeBadRequest, "process name is required", false)
		return
	}
	existing, err := store.GetProcess(r.Context(), runnerID, name)
	if errors.Is(err, runnerstore.ErrProcessNotFound) {
		writeErrorCode(w, errs.CodeProcessNotFound, "managed process not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "read managed process failed", true)
		return
	}
	if desired == runnerstore.DesiredRunning && existing.Kind == "app" && existing.AppID != "" {
		processes, listErr := store.ListProcesses(r.Context(), runnerstore.ProcessFilter{})
		if listErr == nil {
			for _, other := range processes {
				if other.ProcessID == existing.ProcessID || other.AppID != existing.AppID {
					continue
				}
				if other.ActualState == runnerstore.StateRunning ||
					other.ActualState == runnerstore.StateStarting ||
					other.DesiredState == runnerstore.DesiredRunning {
					writeErrorCode(w, errs.CodeBadRequest,
						fmt.Sprintf("App %s is already assigned to managed process %s/%s; stop it before starting another instance",
							existing.AppID, other.RunnerID, other.Name), false)
					return
				}
			}
		}
	}
	process, err := store.SetDesiredState(r.Context(), runnerID, name, desired)
	if errors.Is(err, runnerstore.ErrProcessNotFound) {
		writeErrorCode(w, errs.CodeProcessNotFound, "managed process not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "update managed process failed", true)
		return
	}
	runner, err := store.ListRunners(r.Context())
	online := false
	if err == nil {
		for _, item := range runner {
			if item.RunnerID == runnerID && item.Online {
				online = true
				break
			}
		}
	}
	response := AdminManagedProcessActionResponse{Process: process}
	if !online {
		response.Warning = "runner is offline; the desired state will be applied when it heartbeats again"
	}
	s.logAdminAction(r, "managed_process."+desired,
		"runner_id", runnerID,
		"process", name,
	)
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleAdminManagedProcessLogs(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runnerStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
		return
	}
	runnerID := strings.TrimSpace(r.URL.Query().Get("runner_id"))
	name := strings.TrimSpace(r.PathValue("name"))
	if runnerID == "" || name == "" {
		writeErrorCode(w, errs.CodeBadRequest, "runner_id and process name are required", false)
		return
	}
	limit := 500
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 2000 {
			writeErrorCode(w, errs.CodeBadRequest, "limit must be between 1 and 2000", false)
			return
		}
		limit = parsed
	}
	afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("after_seq"), 10, 64)
	logs, err := store.ListLogs(r.Context(), runnerstore.LogFilter{
		RunnerID: runnerID,
		Name:     name,
		AfterSeq: afterSeq,
		Limit:    limit,
	})
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list process logs failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminManagedProcessLogsResponse{
		RunnerID: runnerID,
		Name:     name,
		Logs:     logs,
	})
}

func (s *Server) runnerLeaseTTL() time.Duration {
	if s.cfg.RunnerLeaseTTL > 0 {
		return s.cfg.RunnerLeaseTTL
	}
	return 30 * time.Second
}
