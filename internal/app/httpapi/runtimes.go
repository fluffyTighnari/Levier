// Levier — canonical Runtime HTTP surface.
//
// A Runtime has one identity and one editable workspace. This file owns the
// create/list/get/delete endpoints and the AI proposal endpoint; file and
// revision operations remain in runtime_workspace.go.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/ops/runtimecontainer"
	"github.com/fluffyTighnari/levier/internal/ops/runtimeimport"
	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/auditstore"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

// RuntimeAssistant generates a complete runtime file proposal and explains
// failed Runs with the default model provider.
type RuntimeAssistant interface {
	SuggestRuntime(ctx context.Context, instruction, current string) (assistant.Suggestion, error)
	ExplainRun(ctx context.Context, input assistant.ExplainInput) (assistant.Explanation, error)
}

// RuntimeContainerManager owns long-lived containers for workspace Runtimes.
type RuntimeContainerManager interface {
	Enabled() bool
	Ensure(ctx context.Context, runtime runtimestore.Runtime) (runtimecontainer.Status, error)
	Stop(ctx context.Context, runtimeName string) error
	Restart(ctx context.Context, runtime runtimestore.Runtime) (runtimecontainer.Status, error)
	Status(ctx context.Context, runtimeName string) (runtimecontainer.Status, error)
	Logs(ctx context.Context, runtimeName string, tail int) (string, error)
	EnsureWorkspace(ctx context.Context, runtime runtimestore.Runtime) (runtimecontainer.Status, error)
	RunWorkspaceCommand(ctx context.Context, runtime runtimestore.Runtime, script string, timeout time.Duration) (runtimecontainer.WorkspaceCommandResult, error)
	Terminal(ctx context.Context, runtime runtimestore.Runtime, cols, rows int) (runtimecontainer.TerminalSession, error)
	TouchWorkspace(ctx context.Context, runtimeName string) error
	StopWorkspace(ctx context.Context, runtimeName string) error
}

// RuntimeStore is the canonical Runtime identity subset.
type RuntimeStore interface {
	CreateRuntime(ctx context.Context, input runtimestore.CreateRuntimeInput) (runtimestore.Runtime, error)
	EnsureObservedRuntime(ctx context.Context, name string) (runtimestore.Runtime, error)
	AdoptRuntime(ctx context.Context, input runtimestore.AdoptRuntimeInput) (runtimestore.Runtime, error)
	ListRuntimes(ctx context.Context) ([]runtimestore.Runtime, error)
	GetRuntime(ctx context.Context, name string) (runtimestore.Runtime, error)
	UpdateRuntime(ctx context.Context, name string, input runtimestore.UpdateRuntimeInput) (runtimestore.Runtime, error)
	DeleteRuntime(ctx context.Context, name string) error
	SetActiveRevision(ctx context.Context, name, revisionID string) error
}

// AdminRuntimeListResponse is GET /admin/runtimes.
type AdminRuntimeListResponse struct {
	Runtimes []runtimestore.Runtime `json:"runtimes"`
}

// AdminRuntimeCreateRequest is POST /admin/runtimes.
type AdminRuntimeCreateRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminRuntimeAssistRequest is POST /admin/runtimes/{name}/assist.
type AdminRuntimeAssistRequest struct {
	Instruction string `json:"instruction"`
	Path        string `json:"path,omitempty"`
}

// AdminRuntimeUpdateRequest is PATCH /admin/runtimes/{name}.
type AdminRuntimeUpdateRequest struct {
	DisplayName       *string           `json:"display_name,omitempty"`
	Description       *string           `json:"description,omitempty"`
	MaxConcurrentRuns *int              `json:"max_concurrent_runs,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
}

// AdminRuntimeAssistResponse is a proposal; nothing is saved until the client
// explicitly writes the returned content through the workspace API.
type AdminRuntimeAssistResponse struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Diff     string `json:"diff"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// AdminRuntimeRegisterRequest records a host Runtime identity before its
// daemon connects. Registration never creates a managed workspace.
type AdminRuntimeRegisterRequest struct {
	Name string `json:"name"`
}

// AdminRuntimeAdoptRequest registers an observed Runtime as editable.
type AdminRuntimeAdoptRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminRuntimeCloneRequest copies a Runtime into a new managed Runtime.
type AdminRuntimeCloneRequest struct {
	NewName     string `json:"new_name"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminRuntimeImportRequest imports an allowlisted host directory.
type AdminRuntimeImportRequest struct {
	Name        string `json:"name"`
	SourcePath  string `json:"source_path"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminRuntimeImportResponse reports the imported Runtime and copy counts.
type AdminRuntimeImportResponse struct {
	Runtime       runtimestore.Runtime `json:"runtime"`
	ImportedFiles int                  `json:"imported_files"`
	SkippedFiles  int                  `json:"skipped_files"`
}

func (s *Server) runtimeStore() (RuntimeStore, bool) {
	if s.cfg.Runtimes == nil {
		return nil, false
	}
	return s.cfg.Runtimes, true
}

func (s *Server) handleAdminRuntimeList(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	if s.cfg.Daemons != nil {
		seen := make(map[string]struct{})
		for _, daemon := range s.cfg.Daemons.List() {
			name := strings.ToLower(strings.TrimSpace(daemon.RuntimeName))
			if name == "" {
				continue
			}
			if _, exists := seen[name]; exists {
				continue
			}
			seen[name] = struct{}{}
			if _, err := store.EnsureObservedRuntime(r.Context(), name); err != nil {
				s.log.Warn("observe runtime failed", "runtime", name, "err", err)
			}
		}
	}
	runtimes, err := store.ListRuntimes(r.Context())
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runtimes failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminRuntimeListResponse{Runtimes: runtimes})
}

func (s *Server) handleAdminRuntimeCreate(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	revisions, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	var request AdminRuntimeCreateRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	request.DisplayName = strings.TrimSpace(request.DisplayName)
	request.Description = strings.TrimSpace(request.Description)
	if s.runtimeNameInUse(r.Context(), request.Name) {
		writeErrorCode(w, errs.CodeRuntimeExists, "a runtime or connected daemon with this name already exists", false)
		return
	}
	executionKind := runtimestore.ExecutionRunner
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() {
		executionKind = runtimestore.ExecutionContainer
	}
	created, err := store.CreateRuntime(r.Context(), runtimestore.CreateRuntimeInput{
		Name:          request.Name,
		DisplayName:   request.DisplayName,
		Description:   request.Description,
		SourceKind:    runtimestore.SourceManaged,
		ExecutionKind: executionKind,
		WorkspaceKind: runtimestore.WorkspaceManagedRoot,
	})
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if _, err := manager.WriteFile(created.RuntimeName, created.Entrypoint, runtimeproject.PythonTemplate, ""); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeWorkspaceError(w, err)
		return
	}
	if _, err := manager.WriteFile(created.RuntimeName, runtimeproject.GuideFilename, runtimeproject.GuideFor(created.Entrypoint), ""); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeWorkspaceError(w, err)
		return
	}
	snapshot, err := manager.Snapshot(created.RuntimeName)
	if err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeWorkspaceError(w, err)
		return
	}
	actorIP, actorNickname := s.bindingActor(r)
	revision, err := revisions.CreateRuntimeRevision(r.Context(), register.RuntimeRevisionInput{
		RuntimeName: created.RuntimeName,
		SourceHash:  snapshot.Hash,
		SourcePath:  snapshot.Path,
		Manifest:    manifestJSON(snapshot),
		Message:     "Initial runtime",
		FileCount:   len(snapshot.Files),
		TotalBytes:  snapshot.TotalBytes,
		CreatedBy:   revisionActor(actorIP, actorNickname),
	})
	if err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeErrorCode(w, errs.CodeInternal, "create initial runtime revision failed", true)
		return
	}
	if _, _, err := revisions.ActivateRuntimeRevision(r.Context(), created.RuntimeName, revision.RevisionID, revisionActor(actorIP, actorNickname)); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeErrorCode(w, errs.CodeInternal, "activate initial runtime revision failed", true)
		return
	}
	if err := store.SetActiveRevision(r.Context(), created.RuntimeName, revision.RevisionID); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeRuntimeError(w, err)
		return
	}
	created, err = store.GetRuntime(r.Context(), created.RuntimeName)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() && created.ExecutionKind == runtimestore.ExecutionContainer {
		if _, err := containers.Ensure(r.Context(), created); err != nil {
			s.log.Warn("start runtime container failed", "runtime", created.RuntimeName, "err", err)
			writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
			return
		}
	}
	s.logAdminAction(r, "runtime.create", "runtime", created.RuntimeName)
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleAdminRuntimeGet(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	runtime, err := store.GetRuntime(r.Context(), r.PathValue("name"))
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, runtime)
}

func (s *Server) handleAdminRuntimeUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	var request AdminRuntimeUpdateRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	runtime, err := store.UpdateRuntime(r.Context(), r.PathValue("name"), runtimestore.UpdateRuntimeInput{
		DisplayName:       request.DisplayName,
		Description:       request.Description,
		MaxConcurrentRuns: request.MaxConcurrentRuns,
		Labels:            request.Labels,
	})
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	s.logAdminAction(r, "runtime.update", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, runtime)
}

func (s *Server) handleAdminRuntimeDelete(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, _ := s.workspaceManager()
	name := strings.TrimSpace(r.PathValue("name"))
	runtime, err := store.GetRuntime(r.Context(), name)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if runtime.ExecutionKind != runtimestore.ExecutionContainer && s.runtimeIsLive(runtime.RuntimeName) {
		writeErrorCode(w, errs.CodeRuntimeInUse, "stop the connected runtime before deleting it", false)
		return
	}
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() {
		if err := containers.Stop(r.Context(), runtime.RuntimeName); err != nil && !errors.Is(err, runtimecontainer.ErrNotFound) {
			writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
			return
		}
		if err := containers.StopWorkspace(r.Context(), runtime.RuntimeName); err != nil && !errors.Is(err, runtimecontainer.ErrNotFound) {
			s.log.Warn("stop runtime workspace container failed", "runtime", runtime.RuntimeName, "err", err)
		}
	}
	if err := store.DeleteRuntime(r.Context(), runtime.RuntimeName); err != nil {
		writeRuntimeError(w, err)
		return
	}
	if manager != nil {
		if err := manager.RemoveWorkspace(runtime.RuntimeName); err != nil {
			s.log.Warn("remove runtime workspace failed", "runtime", runtime.RuntimeName, "err", err)
		}
	}
	s.logAdminAction(r, "runtime.delete", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAdminRuntimeRegister(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	var request AdminRuntimeRegisterRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.Name = strings.ToLower(strings.TrimSpace(request.Name))
	if request.Name == "" {
		writeErrorCode(w, errs.CodeBadRequest, "name is required", false)
		return
	}
	runtime, err := store.EnsureObservedRuntime(r.Context(), request.Name)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	s.logAdminAction(r, "runtime.register", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, runtime)
}

func (s *Server) handleAdminRuntimeAdopt(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	revisions, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	var request AdminRuntimeAdoptRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.Name = strings.ToLower(strings.TrimSpace(request.Name))
	if _, err := store.EnsureObservedRuntime(r.Context(), request.Name); err != nil {
		writeRuntimeError(w, err)
		return
	}
	existing, err := store.GetRuntime(r.Context(), request.Name)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if existing.Editable && existing.SourceKind == runtimestore.SourceManaged {
		writeErrorCode(w, errs.CodeRuntimeExists, "runtime is already managed", false)
		return
	}
	adopted, err := store.AdoptRuntime(r.Context(), runtimestore.AdoptRuntimeInput{
		Name:          request.Name,
		DisplayName:   request.DisplayName,
		Description:   request.Description,
		ExecutionKind: runtimestore.ExecutionRunner,
	})
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if err := manager.EnsureWorkspace(adopted.RuntimeName); err != nil {
		writeWorkspaceError(w, err)
		return
	}
	actorIP, actorNickname := s.bindingActor(r)
	if err := s.ensureInitialRevision(r.Context(), adopted, manager, revisions, "Adopted runtime", revisionActor(actorIP, actorNickname)); err != nil {
		s.log.Warn("create adopted runtime revision failed", "runtime", adopted.RuntimeName, "err", err)
	}
	adopted, err = store.GetRuntime(r.Context(), adopted.RuntimeName)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	s.logAdminAction(r, "runtime.adopt", "runtime", adopted.RuntimeName)
	writeJSON(w, http.StatusOK, adopted)
}

func (s *Server) handleAdminRuntimeClone(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	revisions, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	sourceName := strings.ToLower(strings.TrimSpace(r.PathValue("name")))
	if _, err := store.GetRuntime(r.Context(), sourceName); err != nil {
		if !errors.Is(err, runtimestore.ErrRuntimeNotFound) {
			writeRuntimeError(w, err)
			return
		}
		if _, err := store.EnsureObservedRuntime(r.Context(), sourceName); err != nil {
			writeRuntimeError(w, err)
			return
		}
	}
	source, err := store.GetRuntime(r.Context(), sourceName)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	var request AdminRuntimeCloneRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.NewName = strings.ToLower(strings.TrimSpace(request.NewName))
	if request.NewName == "" {
		writeErrorCode(w, errs.CodeBadRequest, "new_name is required", false)
		return
	}
	if s.runtimeNameInUse(r.Context(), request.NewName) {
		writeErrorCode(w, errs.CodeRuntimeExists, "a runtime with this name already exists", false)
		return
	}
	executionKind := runtimestore.ExecutionRunner
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() {
		executionKind = runtimestore.ExecutionContainer
	}
	created, err := store.CreateRuntime(r.Context(), runtimestore.CreateRuntimeInput{
		Name:          request.NewName,
		DisplayName:   request.DisplayName,
		Description:   request.Description,
		SourceKind:    runtimestore.SourceManaged,
		ExecutionKind: executionKind,
		WorkspaceKind: runtimestore.WorkspaceManagedRoot,
	})
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if err := manager.EnsureWorkspace(created.RuntimeName); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeWorkspaceError(w, err)
		return
	}
	if err := s.copyRuntimeWorkspace(manager, source, created.RuntimeName); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeWorkspaceError(w, err)
		return
	}
	actorIP, actorNickname := s.bindingActor(r)
	if err := s.ensureInitialRevision(r.Context(), created, manager, revisions, "Cloned from "+source.RuntimeName, revisionActor(actorIP, actorNickname)); err != nil {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
		writeErrorCode(w, errs.CodeInternal, "create cloned runtime revision failed", true)
		return
	}
	created, err = store.GetRuntime(r.Context(), created.RuntimeName)
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() && created.ExecutionKind == runtimestore.ExecutionContainer {
		if _, err := containers.Ensure(r.Context(), created); err != nil {
			s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
			writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
			return
		}
	}
	s.logAdminAction(r, "runtime.clone", "runtime", created.RuntimeName, "source", source.RuntimeName)
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleAdminRuntimeImport(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	revisions, ok := s.revisionStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime revisions are not configured", false)
		return
	}
	var request AdminRuntimeImportRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.Name = strings.ToLower(strings.TrimSpace(request.Name))
	request.SourcePath = strings.TrimSpace(request.SourcePath)
	source, err := runtimeimport.ResolveSource(request.SourcePath, s.cfg.RuntimeImportRoots)
	if errors.Is(err, runtimeimport.ErrImportDisabled) {
		writeErrorCode(w, errs.CodeNotImplemented, "host path import is not configured", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	if s.runtimeNameInUse(r.Context(), request.Name) {
		writeErrorCode(w, errs.CodeRuntimeExists, "a runtime with this name already exists", false)
		return
	}
	executionKind := runtimestore.ExecutionRunner
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() {
		executionKind = runtimestore.ExecutionContainer
	}
	created, err := store.CreateRuntime(r.Context(), runtimestore.CreateRuntimeInput{
		Name:          request.Name,
		DisplayName:   request.DisplayName,
		Description:   request.Description,
		SourceKind:    runtimestore.SourceManaged,
		ExecutionKind: executionKind,
		WorkspaceKind: runtimestore.WorkspaceManagedRoot,
	})
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	cleanup := func() {
		s.cleanupRuntime(r.Context(), store, manager, created.RuntimeName)
	}
	if err := manager.EnsureWorkspace(created.RuntimeName); err != nil {
		cleanup()
		writeWorkspaceError(w, err)
		return
	}
	summary, err := runtimeimport.ImportDirectory(source, created.RuntimeName, manager)
	if err != nil {
		cleanup()
		if errors.Is(err, runtimeimport.ErrNoImportableFiles) {
			writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
			return
		}
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	actorIP, actorNickname := s.bindingActor(r)
	if err := s.ensureInitialRevision(r.Context(), created, manager, revisions, "Imported from "+request.SourcePath, revisionActor(actorIP, actorNickname)); err != nil {
		cleanup()
		writeErrorCode(w, errs.CodeInternal, "create imported runtime revision failed", true)
		return
	}
	created, err = store.GetRuntime(r.Context(), created.RuntimeName)
	if err != nil {
		cleanup()
		writeRuntimeError(w, err)
		return
	}
	if containers, ok := s.runtimeContainer(); ok && containers.Enabled() && created.ExecutionKind == runtimestore.ExecutionContainer {
		if _, err := containers.Ensure(r.Context(), created); err != nil {
			cleanup()
			writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
			return
		}
	}
	s.logAdminAction(r, "runtime.import", "runtime", created.RuntimeName, "source", request.SourcePath,
		"imported_files", summary.ImportedFiles, "skipped_files", summary.SkippedFiles)
	writeJSON(w, http.StatusCreated, AdminRuntimeImportResponse{
		Runtime:       created,
		ImportedFiles: summary.ImportedFiles,
		SkippedFiles:  summary.SkippedFiles,
	})
}

func (s *Server) handleAdminRuntimeAssist(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	manager, ok := s.workspaceManager()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime workspaces are not configured", false)
		return
	}
	if s.cfg.Assistant == nil {
		writeErrorCode(w, errs.CodeAssistantNotConfigured,
			"configure a default model provider to use Runtime AI", false)
		return
	}
	var request AdminRuntimeAssistRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.Instruction = strings.TrimSpace(request.Instruction)
	if request.Instruction == "" {
		writeErrorCode(w, errs.CodeBadRequest, "instruction is required", false)
		return
	}
	if len(request.Instruction) > 4000 {
		writeErrorCode(w, errs.CodeBadRequest, "instruction must be at most 4000 characters", false)
		return
	}
	runtime, err := store.GetRuntime(r.Context(), r.PathValue("name"))
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if !runtime.Editable {
		writeErrorCode(w, errs.CodeRuntimeReadOnly, "runtime has no editable workspace", false)
		return
	}
	path := strings.TrimSpace(request.Path)
	if path == "" {
		path = runtime.Entrypoint
	}
	file, err := manager.ReadFile(runtime.RuntimeName, path)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	suggestion, err := s.cfg.Assistant.SuggestRuntime(r.Context(), request.Instruction, file.Content)
	if errors.Is(err, assistant.ErrNotConfigured) {
		writeErrorCode(w, errs.CodeAssistantNotConfigured,
			"configure a default model provider and secret to use Runtime AI", false)
		return
	}
	if err != nil {
		s.log.Warn("runtime assistant failed", "runtime", runtime.RuntimeName, "path", path, "err", err)
		writeErrorCode(w, errs.CodeAssistantFailed, "Runtime AI request failed", true)
		return
	}
	if int64(len(suggestion.Content)) > manager.MaxFileBytes() {
		writeErrorCode(w, errs.CodeRuntimeFileTooLarge, "AI proposal exceeds the file size limit", false)
		return
	}
	patch, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(file.Content),
		B:        difflib.SplitLines(suggestion.Content),
		FromFile: "a/" + path,
		ToFile:   "b/" + path,
		Context:  3,
	})
	s.logAdminAction(r, "runtime.assist", "runtime", runtime.RuntimeName, "path", path,
		"provider", suggestion.Provider, "model", suggestion.Model)
	writeJSON(w, http.StatusOK, AdminRuntimeAssistResponse{
		Path:     path,
		Content:  suggestion.Content,
		Diff:     patch,
		Provider: suggestion.Provider,
		Model:    suggestion.Model,
	})
}

func (s *Server) runtimeContainer() (RuntimeContainerManager, bool) {
	if s.cfg.RuntimeContainers == nil {
		return nil, false
	}
	return s.cfg.RuntimeContainers, true
}

func (s *Server) runtimeForContainer(w http.ResponseWriter, r *http.Request) (runtimestore.Runtime, RuntimeContainerManager, bool) {
	containers, ok := s.runtimeContainer()
	if !ok || !containers.Enabled() {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime containers are not configured", false)
		return runtimestore.Runtime{}, nil, false
	}
	runtimeStore, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return runtimestore.Runtime{}, nil, false
	}
	runtime, err := runtimeStore.GetRuntime(r.Context(), r.PathValue("name"))
	if err != nil {
		writeRuntimeError(w, err)
		return runtimestore.Runtime{}, nil, false
	}
	if runtime.ExecutionKind != runtimestore.ExecutionContainer {
		writeErrorCode(w, errs.CodeBadRequest, "runtime is not container-backed", false)
		return runtimestore.Runtime{}, nil, false
	}
	return runtime, containers, true
}

func (s *Server) handleAdminRuntimeContainerStatus(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	status, err := containers.Status(r.Context(), runtime.RuntimeName)
	if errors.Is(err, runtimecontainer.ErrNotFound) {
		writeJSON(w, http.StatusOK, runtimecontainer.Status{
			RuntimeName: runtime.RuntimeName,
			State:       "missing",
		})
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleAdminRuntimeContainerStart(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	status, err := containers.Ensure(r.Context(), runtime)
	if err != nil {
		writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
		return
	}
	s.logAdminAction(r, "runtime.container.start", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleAdminRuntimeContainerStop(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	if err := containers.Stop(r.Context(), runtime.RuntimeName); err != nil && !errors.Is(err, runtimecontainer.ErrNotFound) {
		writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
		return
	}
	s.logAdminAction(r, "runtime.container.stop", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, map[string]any{"stopped": true})
}

func (s *Server) handleAdminRuntimeContainerRestart(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	status, err := containers.Restart(r.Context(), runtime)
	if err != nil {
		writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
		return
	}
	s.logAdminAction(r, "runtime.container.restart", "runtime", runtime.RuntimeName)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleAdminRuntimeContainerLogs(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runtime, containers, ok := s.runtimeForContainer(w, r)
	if !ok {
		return
	}
	tail := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("tail")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 2000 {
			writeErrorCode(w, errs.CodeBadRequest, "tail must be between 1 and 2000", false)
			return
		}
		tail = parsed
	}
	logs, err := containers.Logs(r.Context(), runtime.RuntimeName, tail)
	if errors.Is(err, runtimecontainer.ErrNotFound) {
		writeErrorCode(w, errs.CodeRuntimeContainerNotFound, "runtime container not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeRuntimeContainerFailed, err.Error(), true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runtime_name": runtime.RuntimeName, "logs": logs})
}

func (s *Server) ensureInitialRevision(ctx context.Context, runtime runtimestore.Runtime, manager *workspace.Manager, revisions RuntimeRevisionStore, message, actor string) error {
	existing, err := revisions.ListRuntimeRevisions(ctx, runtime.RuntimeName, 1)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}
	snapshot, err := manager.Snapshot(runtime.RuntimeName)
	if err != nil {
		return err
	}
	if len(snapshot.Files) == 0 {
		return nil
	}
	created, err := revisions.CreateRuntimeRevision(ctx, register.RuntimeRevisionInput{
		RuntimeName: runtime.RuntimeName,
		SourceHash:  snapshot.Hash,
		SourcePath:  snapshot.Path,
		Manifest:    manifestJSON(snapshot),
		Message:     message,
		FileCount:   len(snapshot.Files),
		TotalBytes:  snapshot.TotalBytes,
		CreatedBy:   actor,
	})
	if err != nil {
		return err
	}
	if _, _, err := revisions.ActivateRuntimeRevision(ctx, runtime.RuntimeName, created.RevisionID, actor); err != nil {
		return err
	}
	if store, ok := s.runtimeStore(); ok {
		if err := store.SetActiveRevision(ctx, runtime.RuntimeName, created.RevisionID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) copyRuntimeWorkspace(manager *workspace.Manager, source runtimestore.Runtime, target string) error {
	copied := false
	if source.Editable && source.WorkspaceKind == runtimestore.WorkspaceManagedRoot {
		tree, err := manager.Tree(source.RuntimeName)
		if err != nil {
			return err
		}
		for _, file := range tree.Files {
			content, err := manager.ReadFile(source.RuntimeName, file.Path)
			if err != nil {
				return err
			}
			if _, err := manager.WriteFile(target, file.Path, content.Content, ""); err != nil {
				return err
			}
			copied = true
		}
	}
	if copied {
		return nil
	}
	if _, err := manager.WriteFile(target, source.Entrypoint, runtimeproject.PythonTemplate, ""); err != nil {
		return err
	}
	_, err := manager.WriteFile(target, runtimeproject.GuideFilename, runtimeproject.GuideFor(source.Entrypoint), "")
	return err
}

func (s *Server) logAdminAction(r *http.Request, action string, attrs ...any) {
	requestID := requestIDFromContext(r.Context())
	if requestID == "" {
		requestID = r.Header.Get("X-Request-ID")
	}
	args := make([]any, 0, len(attrs)+4)
	args = append(args, "action", action)
	args = append(args, attrs...)
	args = append(args, "request_id", requestID)
	s.log.Info("admin action", args...)
	if s.cfg.Audit == nil {
		return
	}
	detail := make(map[string]any, len(attrs)/2+1)
	for index := 0; index+1 < len(attrs); index += 2 {
		detail[fmt.Sprint(attrs[index])] = attrs[index+1]
	}
	detail["request_id"] = requestID
	targetType, targetID := auditTarget(attrs)
	actorIP, actorNickname := s.bindingActor(r)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.cfg.Audit.Append(ctx, auditstore.Entry{
		ActorIP: actorIP, ActorNickname: actorNickname,
		Action: action, TargetType: targetType, TargetID: targetID,
		RequestID: requestID, Detail: detail,
	}); err != nil {
		s.log.Warn("append audit log failed", "action", action, "err", err)
	}
}

func auditTarget(attrs []any) (string, string) {
	values := make(map[string]string, len(attrs)/2)
	for index := 0; index+1 < len(attrs); index += 2 {
		values[fmt.Sprint(attrs[index])] = fmt.Sprint(attrs[index+1])
	}
	for _, candidate := range []struct {
		key        string
		targetType string
	}{
		{"pair_id", "runtime_pair"},
		{"run_id", "run"},
		{"mcp_name", "mcp"},
		{"revision_id", "runtime_revision"},
		{"runtime", "runtime"},
		{"app_id", "app"},
		{"process", "managed_process"},
		{"provider", "model_provider"},
		{"name", "object"},
	} {
		if value := strings.TrimSpace(values[candidate.key]); value != "" {
			return candidate.targetType, value
		}
	}
	return "", ""
}

func (s *Server) runtimeNameInUse(ctx context.Context, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	store, ok := s.runtimeStore()
	if ok {
		if _, err := store.GetRuntime(ctx, name); err == nil {
			return true
		}
	}
	return s.runtimeIsLive(name)
}

func (s *Server) runtimeIsLive(name string) bool {
	if s.cfg.Daemons == nil {
		return false
	}
	for _, daemon := range s.cfg.Daemons.List() {
		if strings.EqualFold(strings.TrimSpace(daemon.RuntimeName), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}

func (s *Server) cleanupRuntime(ctx context.Context, store RuntimeStore, manager *workspace.Manager, name string) {
	if err := store.DeleteRuntime(ctx, name); err != nil {
		s.log.Warn("cleanup runtime failed", "runtime", name, "err", err)
	}
	if err := manager.RemoveWorkspace(name); err != nil {
		s.log.Warn("cleanup runtime workspace failed", "runtime", name, "err", err)
	}
}

func writeRuntimeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, runtimestore.ErrRuntimeNotFound):
		writeErrorCode(w, errs.CodeRuntimeNotFound, "runtime not found", false)
	case errors.Is(err, runtimestore.ErrRuntimeExists):
		writeErrorCode(w, errs.CodeRuntimeExists, "runtime already exists", false)
	case errors.Is(err, runtimestore.ErrInvalidRuntime):
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
	default:
		writeErrorCode(w, errs.CodeInternal, "runtime operation failed", true)
	}
}
