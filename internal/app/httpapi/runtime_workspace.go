// Levier — Runtime workspace and immutable revision HTTP surface.
//
// The browser edits a draft workspace through these admin endpoints. Applying
// a revision only switches the active marker; it never copies code into a
// running process or restarts one.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

// RuntimeRevisionStore is the metadata subset used by the workspace API.
type RuntimeRevisionStore interface {
	CreateRuntimeRevision(ctx context.Context, input register.RuntimeRevisionInput) (register.RuntimeRevision, error)
	GetRuntimeRevision(ctx context.Context, runtimeName, revisionID string) (register.RuntimeRevision, error)
	ListRuntimeRevisions(ctx context.Context, runtimeName string, limit int) ([]register.RuntimeRevision, error)
	GetActiveRuntimeRevision(ctx context.Context, runtimeName string) (register.RuntimeRevision, error)
	ActivateRuntimeRevision(ctx context.Context, runtimeName, revisionID, actor string) (register.RuntimeRevision, string, error)
}

// AdminRuntimeWorkspaceTree is GET /admin/runtimes/{name}/workspace.
type AdminRuntimeWorkspaceTree struct {
	RuntimeName      string               `json:"runtime_name"`
	Files            []workspace.FileInfo `json:"files"`
	TotalBytes       int64                `json:"total_bytes"`
	MaxFileBytes     int64                `json:"max_file_bytes"`
	MaxTotalBytes    int64                `json:"max_total_bytes"`
	MaxFiles         int                  `json:"max_files"`
	Truncated        bool                 `json:"truncated,omitempty"`
	ActiveRevisionID string               `json:"active_revision_id,omitempty"`
}

// AdminRuntimeWorkspaceFileUpdate is PUT /admin/runtimes/{name}/workspace/file.
type AdminRuntimeWorkspaceFileUpdate struct {
	Content  string `json:"content"`
	BaseHash string `json:"base_hash"`
}

// AdminRuntimeRevisionCreateRequest is POST /admin/runtimes/{name}/revisions.
type AdminRuntimeRevisionCreateRequest struct {
	Message string `json:"message,omitempty"`
}

// AdminRuntimeRevisionView is the operator projection of one revision.
type AdminRuntimeRevisionView struct {
	RevisionID  string     `json:"revision_id"`
	RuntimeName string     `json:"runtime_name"`
	ParentID    string     `json:"parent_id,omitempty"`
	SourceHash  string     `json:"source_hash"`
	SourcePath  string     `json:"source_path"`
	Message     string     `json:"message,omitempty"`
	FileCount   int        `json:"file_count"`
	TotalBytes  int64      `json:"total_bytes"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	CreatedBy   string     `json:"created_by,omitempty"`
	AppliedAt   *time.Time `json:"applied_at,omitempty"`
	AppliedBy   string     `json:"applied_by,omitempty"`
	Approved    bool       `json:"approved"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
	ApprovedBy  string     `json:"approved_by,omitempty"`
}

// AdminRuntimeRevisionListResponse is GET /admin/runtimes/{name}/revisions.
type AdminRuntimeRevisionListResponse struct {
	Revisions        []AdminRuntimeRevisionView `json:"revisions"`
	ActiveRevisionID string                     `json:"active_revision_id,omitempty"`
}

// AdminRuntimeRevisionActionResponse is apply/rollback output.
type AdminRuntimeRevisionActionResponse struct {
	Revision           AdminRuntimeRevisionView    `json:"revision"`
	PreviousRevisionID string                      `json:"previous_revision_id,omitempty"`
	Restarted          bool                        `json:"restarted"`
	Process            *runnerstore.ManagedProcess `json:"process,omitempty"`
	Warning            string                      `json:"warning,omitempty"`
}

// AdminRuntimeRevisionDiffResponse is one revision diff against another
// revision or the current workspace.
type AdminRuntimeRevisionDiffResponse struct {
	RuntimeName    string               `json:"runtime_name"`
	FromRevisionID string               `json:"from_revision_id,omitempty"`
	ToRevisionID   string               `json:"to_revision_id"`
	FromHash       string               `json:"from_hash,omitempty"`
	ToHash         string               `json:"to_hash"`
	Files          []workspace.DiffFile `json:"files"`
	Additions      int                  `json:"additions"`
	Deletions      int                  `json:"deletions"`
	Truncated      bool                 `json:"truncated,omitempty"`
}

func (s *Server) handleAdminRuntimeWorkspaceTree(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if canonical, ok := s.editableRuntime(w, r, runtimeName); ok {
		runtimeName = canonical.RuntimeName
	} else {
		return
	}
	if err := workspace.ValidateRuntimeName(runtimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid runtime name", false)
		return
	}
	tree, err := manager.Tree(runtimeName)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	response := AdminRuntimeWorkspaceTree{
		RuntimeName:   tree.RuntimeName,
		Files:         tree.Files,
		TotalBytes:    tree.TotalBytes,
		MaxFileBytes:  tree.MaxFileBytes,
		MaxTotalBytes: tree.MaxTotalBytes,
		MaxFiles:      tree.MaxFiles,
		Truncated:     tree.Truncated,
	}
	if revisions, ok := s.revisionStore(); ok {
		active, err := revisions.GetActiveRuntimeRevision(r.Context(), runtimeName)
		if err == nil {
			response.ActiveRevisionID = active.RevisionID
		} else if !errors.Is(err, register.ErrRuntimeRevisionNotFound) {
			s.log.Warn("read active revision failed", "runtime", runtimeName, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleAdminRuntimeWorkspaceFileGet(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if canonical, ok := s.editableRuntime(w, r, runtimeName); ok {
		runtimeName = canonical.RuntimeName
	} else {
		return
	}
	file, err := manager.ReadFile(runtimeName, r.URL.Query().Get("path"))
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func (s *Server) handleAdminRuntimeWorkspaceFilePut(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	var request AdminRuntimeWorkspaceFileUpdate
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if canonical, ok := s.editableRuntime(w, r, runtimeName); ok {
		runtimeName = canonical.RuntimeName
	} else {
		return
	}
	file, err := manager.WriteFile(runtimeName, r.URL.Query().Get("path"), request.Content, request.BaseHash)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func (s *Server) handleAdminRuntimeWorkspaceFileDelete(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if canonical, ok := s.editableRuntime(w, r, runtimeName); ok {
		runtimeName = canonical.RuntimeName
	} else {
		return
	}
	recursive := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("recursive")), "true")
	if err := manager.DeletePath(runtimeName, r.URL.Query().Get("path"), recursive); err != nil {
		writeWorkspaceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRuntimeRevisionCreate(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	store, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if canonical, ok := s.editableRuntime(w, r, runtimeName); ok {
		runtimeName = canonical.RuntimeName
	} else {
		return
	}
	if err := workspace.ValidateRuntimeName(runtimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid runtime name", false)
		return
	}
	var request AdminRuntimeRevisionCreateRequest
	if _, ok := s.readJSONBody(w, r, &request, false); !ok {
		return
	}
	request.Message = strings.TrimSpace(request.Message)
	if len(request.Message) > 500 {
		writeErrorCode(w, errs.CodeBadRequest, "message must be at most 500 characters", false)
		return
	}
	snapshot, err := manager.Snapshot(runtimeName)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	parentID := ""
	if revisions, err := store.ListRuntimeRevisions(r.Context(), runtimeName, 1); err == nil && len(revisions) > 0 {
		parentID = revisions[0].RevisionID
	}
	actorIP, actorNickname := s.bindingActor(r)
	created, err := store.CreateRuntimeRevision(r.Context(), register.RuntimeRevisionInput{
		RuntimeName: runtimeName,
		ParentID:    parentID,
		SourceHash:  snapshot.Hash,
		SourcePath:  snapshot.Path,
		Manifest:    manifestJSON(snapshot),
		Message:     request.Message,
		FileCount:   len(snapshot.Files),
		TotalBytes:  snapshot.TotalBytes,
		CreatedBy:   revisionActor(actorIP, actorNickname),
	})
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "create runtime revision failed", true)
		return
	}
	view := runtimeRevisionView(created)
	s.fillRevisionApproval(&view, created.RevisionID)
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleAdminRuntimeRevisionList(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	if err := workspace.ValidateRuntimeName(runtimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid runtime name", false)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			writeErrorCode(w, errs.CodeBadRequest, "limit must be between 1 and 200", false)
			return
		}
		limit = parsed
	}
	revisions, err := store.ListRuntimeRevisions(r.Context(), runtimeName, limit)
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runtime revisions failed", true)
		return
	}
	response := AdminRuntimeRevisionListResponse{
		Revisions: make([]AdminRuntimeRevisionView, 0, len(revisions)),
	}
	for _, revision := range revisions {
		view := runtimeRevisionView(revision)
		s.fillRevisionApproval(&view, revision.RevisionID)
		response.Revisions = append(response.Revisions, view)
		if revision.Status == register.RuntimeRevisionActive {
			response.ActiveRevisionID = revision.RevisionID
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleAdminRuntimeRevisionDiff(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	store, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	revisionID := strings.TrimSpace(r.PathValue("revision_id"))
	if err := workspace.ValidateRuntimeName(runtimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid runtime name", false)
		return
	}
	target, err := store.GetRuntimeRevision(r.Context(), runtimeName, revisionID)
	if errors.Is(err, register.ErrRuntimeRevisionNotFound) {
		writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "runtime revision not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get runtime revision failed", true)
		return
	}
	against := strings.TrimSpace(r.URL.Query().Get("against"))
	fromID := ""
	fromHash := ""
	if against != "" && !strings.EqualFold(against, "current") {
		previous, err := store.GetRuntimeRevision(r.Context(), runtimeName, against)
		if errors.Is(err, register.ErrRuntimeRevisionNotFound) {
			writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "against revision not found", false)
			return
		}
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "get against revision failed", true)
			return
		}
		fromID = previous.RevisionID
		fromHash = previous.SourceHash
	}
	diff, err := manager.Diff(runtimeName, fromHash, target.SourceHash)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, AdminRuntimeRevisionDiffResponse{
		RuntimeName:    runtimeName,
		FromRevisionID: fromID,
		ToRevisionID:   target.RevisionID,
		FromHash:       fromHash,
		ToHash:         target.SourceHash,
		Files:          diff.Files,
		Additions:      diff.Additions,
		Deletions:      diff.Deletions,
		Truncated:      diff.Truncated,
	})
}

func (s *Server) handleAdminRuntimeRevisionApply(w http.ResponseWriter, r *http.Request) {
	s.handleAdminRuntimeRevisionActivation(w, r, "apply")
}

func (s *Server) handleAdminRuntimeRevisionRollback(w http.ResponseWriter, r *http.Request) {
	s.handleAdminRuntimeRevisionActivation(w, r, "rollback")
}

func (s *Server) handleAdminRuntimeRevisionActivation(w http.ResponseWriter, r *http.Request, action string) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	runtimeName := strings.TrimSpace(r.PathValue("name"))
	revisionID := strings.TrimSpace(r.PathValue("revision_id"))
	runtime, ok := s.editableRuntime(w, r, runtimeName)
	if !ok {
		return
	}
	runtimeName = runtime.RuntimeName
	if err := workspace.ValidateRuntimeName(runtimeName); err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "invalid runtime name", false)
		return
	}
	revision, err := store.GetRuntimeRevision(r.Context(), runtimeName, revisionID)
	if errors.Is(err, register.ErrRuntimeRevisionNotFound) {
		writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "runtime revision not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get runtime revision failed", true)
		return
	}

	restart := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("restart")), "true")
	var containerManager RuntimeContainerManager
	containerRestart := false
	if restart {
		if containers, ok := s.runtimeContainer(); ok && containers.Enabled() &&
			runtime.ExecutionKind == runtimestore.ExecutionContainer {
			containerManager = containers
			containerRestart = true
		}
	}
	manager, workspaceReady := s.workspaceManager()
	var process *runnerstore.ManagedProcess
	warning := ""
	if restart && !containerRestart {
		if !workspaceReady {
			writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
			return
		}
		if s.cfg.Runners == nil {
			writeErrorCode(w, errs.CodeNotImplemented, "runner storage is not configured", false)
			return
		}
		_, approved, err := manager.RevisionApproval(revisionID)
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "read revision approval failed", true)
			return
		}
		if !approved {
			writeErrorCode(w, errs.CodeRevisionNotApproved,
				fmt.Sprintf("revision %s needs local approval: levier runner approve %s --config runner.yaml", revisionID, revisionID), false)
			return
		}
		selected, selectedWarning, err := s.findRuntimeProcess(r.Context(), runtimeName, strings.TrimSpace(r.URL.Query().Get("runner_id")))
		if errors.Is(err, runnerstore.ErrProcessNotFound) {
			writeErrorCode(w, errs.CodeProcessNotFound,
				fmt.Sprintf("no managed runtime process maps to runtime %q; set runtime_name in runner.yaml", runtimeName), false)
			return
		}
		if err != nil {
			writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
			return
		}
		process = &selected
		warning = selectedWarning
	}

	actorIP, actorNickname := s.bindingActor(r)
	active, previous, err := store.ActivateRuntimeRevision(r.Context(), runtimeName, revisionID, revisionActor(actorIP, actorNickname))
	if errors.Is(err, register.ErrRuntimeRevisionNotFound) {
		writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "runtime revision not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "activate runtime revision failed", true)
		return
	}
	if runtimes, ok := s.runtimeStore(); ok {
		if err := runtimes.SetActiveRevision(r.Context(), runtimeName, revisionID); err != nil {
			writeRuntimeError(w, err)
			return
		}
	}
	containerID := ""
	if containerRestart {
		runtime.ActiveRevisionID = revisionID
		status, err := containerManager.Restart(r.Context(), runtime)
		if err != nil {
			writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
			return
		}
		containerID = status.ContainerID
	}
	if restart && process != nil {
		updated, err := s.cfg.Runners.SetRestartRequest(r.Context(), process.RunnerID, process.Name, revisionID, revision.SourceHash)
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "request runner restart failed", true)
			return
		}
		process = &updated
	}
	logAction := "runtime_revision." + action
	if restart {
		logAction += "_restart"
	}
	s.logAdminAction(r, logAction,
		"runtime", runtimeName,
		"revision_id", revisionID,
		"previous_revision_id", previous,
		"restart", restart,
		"runner_id", processRunnerID(process),
		"process", processName(process),
		"container_id", containerID,
	)
	view := runtimeRevisionView(active)
	s.fillRevisionApproval(&view, active.RevisionID)
	writeJSON(w, http.StatusOK, AdminRuntimeRevisionActionResponse{
		Revision:           view,
		PreviousRevisionID: previous,
		Restarted:          restart,
		Process:            process,
		Warning:            warning,
	})
}

func (s *Server) findRuntimeProcess(ctx context.Context, runtimeName, runnerID string) (runnerstore.ManagedProcess, string, error) {
	processes, err := s.cfg.Runners.ListProcesses(ctx, runnerstore.ProcessFilter{
		RunnerID:    runnerID,
		Kind:        "runtime",
		RuntimeName: runtimeName,
	})
	if err != nil {
		return runnerstore.ManagedProcess{}, "", fmt.Errorf("list runtime processes: %w", err)
	}
	if len(processes) == 0 {
		return runnerstore.ManagedProcess{}, "", runnerstore.ErrProcessNotFound
	}
	if len(processes) > 1 {
		return runnerstore.ManagedProcess{}, "", fmt.Errorf("multiple runners manage runtime %q; pass runner_id", runtimeName)
	}
	process := processes[0]
	warning := ""
	runners, err := s.cfg.Runners.ListRunners(ctx)
	if err == nil {
		online := false
		for _, runner := range runners {
			if runner.RunnerID == process.RunnerID && runner.Online {
				online = true
				break
			}
		}
		if !online {
			warning = "runner is offline; the restart applies when it heartbeats again"
		}
	}
	return process, warning, nil
}

func processRunnerID(process *runnerstore.ManagedProcess) string {
	if process == nil {
		return ""
	}
	return process.RunnerID
}

func processName(process *runnerstore.ManagedProcess) string {
	if process == nil {
		return ""
	}
	return process.Name
}

func (s *Server) workspaceManager() (*workspace.Manager, bool) {
	if s.cfg.Workspace == nil {
		return nil, false
	}
	return s.cfg.Workspace, true
}

func (s *Server) revisionStore() (RuntimeRevisionStore, bool) {
	if s.cfg.Revisions == nil {
		return nil, false
	}
	return s.cfg.Revisions, true
}

// editableRuntime checks canonical identity when the store is wired. Tests and
// legacy deployments without a runtime store keep the old workspace behavior.
func (s *Server) editableRuntime(w http.ResponseWriter, r *http.Request, name string) (runtimestore.Runtime, bool) {
	store, ok := s.runtimeStore()
	if !ok {
		return runtimestore.Runtime{RuntimeName: name, Editable: true, Entrypoint: "runtime.py"}, true
	}
	runtime, err := store.GetRuntime(r.Context(), name)
	if err != nil {
		writeRuntimeError(w, err)
		return runtimestore.Runtime{}, false
	}
	if !runtime.Editable {
		writeErrorCode(w, errs.CodeRuntimeReadOnly, "runtime has no editable workspace", false)
		return runtimestore.Runtime{}, false
	}
	return runtime, true
}

func writeWorkspaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrInvalidPath), errors.Is(err, workspace.ErrInvalidRuntimeName):
		writeErrorCode(w, errs.CodeWorkspaceInvalidPath, err.Error(), false)
	case errors.Is(err, workspace.ErrFileNotFound):
		writeErrorCode(w, errs.CodeWorkspaceFileNotFound, "workspace file not found", false)
	case errors.Is(err, workspace.ErrIsDirectory):
		writeErrorCode(w, errs.CodeWorkspaceInvalidPath, err.Error(), false)
	case errors.Is(err, workspace.ErrConflict):
		writeErrorCode(w, errs.CodeWorkspaceConflict, err.Error(), false)
	case errors.Is(err, workspace.ErrTooLarge):
		writeErrorCode(w, errs.CodeWorkspaceTooLarge, err.Error(), false)
	case errors.Is(err, workspace.ErrBinary):
		writeErrorCode(w, errs.CodeWorkspaceBinary, "only UTF-8 text files can be edited", false)
	case errors.Is(err, workspace.ErrRevisionNotFound):
		writeErrorCode(w, errs.CodeRuntimeRevisionNotFound, "revision snapshot not found", false)
	default:
		writeErrorCode(w, errs.CodeInternal, "workspace operation failed", true)
	}
}

func runtimeRevisionView(revision register.RuntimeRevision) AdminRuntimeRevisionView {
	return AdminRuntimeRevisionView{
		RevisionID:  revision.RevisionID,
		RuntimeName: revision.RuntimeName,
		ParentID:    revision.ParentID,
		SourceHash:  revision.SourceHash,
		SourcePath:  revision.SourcePath,
		Message:     revision.Message,
		FileCount:   revision.FileCount,
		TotalBytes:  revision.TotalBytes,
		Status:      revision.Status,
		CreatedAt:   revision.CreatedAt,
		CreatedBy:   revision.CreatedBy,
		AppliedAt:   revision.AppliedAt,
		AppliedBy:   revision.AppliedBy,
	}
}

func (s *Server) fillRevisionApproval(view *AdminRuntimeRevisionView, revisionID string) {
	if s.cfg.Workspace == nil || view == nil {
		return
	}
	approval, approved, err := s.cfg.Workspace.RevisionApproval(revisionID)
	if err != nil {
		s.log.Warn("read revision approval failed", "revision_id", revisionID, "err", err)
		return
	}
	if !approved {
		return
	}
	view.Approved = true
	view.ApprovedBy = approval.ApprovedBy
	approvedAt := approval.ApprovedAt
	view.ApprovedAt = &approvedAt
}

func revisionActor(actorIP, actorNickname string) string {
	value := strings.TrimSpace(actorIP)
	if strings.TrimSpace(actorNickname) != "" {
		value = strings.TrimSpace(actorNickname)
	}
	if len(value) > 128 {
		value = value[:128]
	}
	return value
}

func manifestJSON(snapshot workspace.Snapshot) []byte {
	manifest := workspace.Manifest{
		Files:      make([]workspace.ManifestEntry, 0, len(snapshot.Files)),
		TotalBytes: snapshot.TotalBytes,
	}
	for _, file := range snapshot.Files {
		manifest.Files = append(manifest.Files, workspace.ManifestEntry{
			Path: file.Path, Size: file.Size, Hash: file.Hash,
		})
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return []byte(`{}`)
	}
	return encoded
}
