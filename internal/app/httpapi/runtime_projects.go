// Levier — virtual Runtime project and AI editing surface.
//
// These endpoints are the console's primary Runtime authoring API. Files live
// in PostgreSQL; no host path or runner is involved.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

// RuntimeProjectStore is the virtual Runtime file-store subset.
type RuntimeProjectStore interface {
	CreateProject(ctx context.Context, name, displayName, description string) (runtimestore.Project, error)
	ListProjects(ctx context.Context) ([]runtimestore.Project, error)
	GetProject(ctx context.Context, name string) (runtimestore.Project, error)
	DeleteProject(ctx context.Context, name string) error
	ListFiles(ctx context.Context, name string) ([]runtimestore.FileInfo, error)
	GetFile(ctx context.Context, name, path string) (runtimestore.File, error)
	PutFile(ctx context.Context, name, path, content, baseHash string) (runtimestore.File, error)
}

// RuntimeAssistant generates a complete runtime.py proposal.
type RuntimeAssistant interface {
	SuggestRuntime(ctx context.Context, instruction, current string) (assistant.Suggestion, error)
}

// AdminRuntimeProjectCreateRequest is POST /admin/runtime-projects.
type AdminRuntimeProjectCreateRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminRuntimeProjectListResponse is GET /admin/runtime-projects.
type AdminRuntimeProjectListResponse struct {
	Projects []runtimestore.Project `json:"projects"`
}

// AdminRuntimeProjectTree is GET /admin/runtime-projects/{name}/files.
type AdminRuntimeProjectTree struct {
	Project       runtimestore.Project    `json:"project"`
	Files         []runtimestore.FileInfo `json:"files"`
	MaxFileBytes  int64                   `json:"max_file_bytes"`
	MaxTotalBytes int64                   `json:"max_total_bytes"`
	MaxFiles      int                     `json:"max_files"`
}

// AdminRuntimeProjectFileUpdate is PUT .../files/file.
type AdminRuntimeProjectFileUpdate struct {
	Content  string `json:"content"`
	BaseHash string `json:"base_hash"`
}

// AdminRuntimeProjectAssistRequest is POST .../assist.
type AdminRuntimeProjectAssistRequest struct {
	Instruction string `json:"instruction"`
	Path        string `json:"path,omitempty"`
}

// AdminRuntimeProjectAssistResponse is a proposal, not an applied change.
type AdminRuntimeProjectAssistResponse struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Diff     string `json:"diff"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

func (s *Server) runtimeProjectStore() (RuntimeProjectStore, bool) {
	if s.cfg.RuntimeProjects == nil {
		return nil, false
	}
	return s.cfg.RuntimeProjects, true
}

func (s *Server) handleAdminRuntimeProjectList(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	projects, err := store.ListProjects(r.Context())
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runtime projects failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminRuntimeProjectListResponse{Projects: projects})
}

func (s *Server) handleAdminRuntimeProjectCreate(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	var request AdminRuntimeProjectCreateRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	project, err := store.CreateProject(r.Context(), request.Name, request.DisplayName, request.Description)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, project)
}

func (s *Server) handleAdminRuntimeProjectGet(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	project, err := store.GetProject(r.Context(), r.PathValue("name"))
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (s *Server) handleAdminRuntimeProjectDelete(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	if err := store.DeleteProject(r.Context(), r.PathValue("name")); err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAdminRuntimeProjectTree(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	name := r.PathValue("name")
	project, err := store.GetProject(r.Context(), name)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	files, err := store.ListFiles(r.Context(), name)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, AdminRuntimeProjectTree{
		Project:       project,
		Files:         files,
		MaxFileBytes:  runtimestore.MaxFileBytes,
		MaxTotalBytes: runtimestore.MaxTotalBytes,
		MaxFiles:      runtimestore.MaxFiles,
	})
}

func (s *Server) handleAdminRuntimeProjectFileGet(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	file, err := store.GetFile(r.Context(), r.PathValue("name"), r.URL.Query().Get("path"))
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func (s *Server) handleAdminRuntimeProjectFilePut(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	var request AdminRuntimeProjectFileUpdate
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	file, err := store.PutFile(r.Context(), r.PathValue("name"),
		r.URL.Query().Get("path"), request.Content, request.BaseHash)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func (s *Server) handleAdminRuntimeProjectAssist(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.runtimeProjectStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime projects are not configured", false)
		return
	}
	if s.cfg.Assistant == nil {
		writeErrorCode(w, errs.CodeAssistantNotConfigured,
			"configure a default model provider to use Runtime AI", false)
		return
	}
	var request AdminRuntimeProjectAssistRequest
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
	name := r.PathValue("name")
	project, err := store.GetProject(r.Context(), name)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	path := strings.TrimSpace(request.Path)
	if path == "" {
		path = project.Entrypoint
	}
	file, err := store.GetFile(r.Context(), name, path)
	if err != nil {
		writeRuntimeProjectError(w, err)
		return
	}
	suggestion, err := s.cfg.Assistant.SuggestRuntime(r.Context(), request.Instruction, file.Content)
	if errors.Is(err, assistant.ErrNotConfigured) {
		writeErrorCode(w, errs.CodeAssistantNotConfigured,
			"configure a default model provider and secret to use Runtime AI", false)
		return
	}
	if err != nil {
		s.log.Warn("runtime assistant failed", "runtime", name, "path", path, "err", err)
		writeErrorCode(w, errs.CodeAssistantFailed, "Runtime AI request failed", true)
		return
	}
	if int64(len(suggestion.Content)) > runtimestore.MaxFileBytes {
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
	s.log.Info("admin action",
		"action", "runtime_project.assist",
		"runtime", name,
		"path", path,
		"provider", suggestion.Provider,
		"model", suggestion.Model,
		"request_id", r.Header.Get("X-Request-ID"),
	)
	writeJSON(w, http.StatusOK, AdminRuntimeProjectAssistResponse{
		Path:     path,
		Content:  suggestion.Content,
		Diff:     patch,
		Provider: suggestion.Provider,
		Model:    suggestion.Model,
	})
}

func writeRuntimeProjectError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, runtimestore.ErrProjectNotFound):
		writeErrorCode(w, errs.CodeRuntimeProjectNotFound, "runtime project not found", false)
	case errors.Is(err, runtimestore.ErrProjectExists):
		writeErrorCode(w, errs.CodeRuntimeProjectExists, "runtime project already exists", false)
	case errors.Is(err, runtimestore.ErrFileNotFound):
		writeErrorCode(w, errs.CodeRuntimeFileNotFound, "runtime file not found", false)
	case errors.Is(err, runtimestore.ErrFileConflict):
		writeErrorCode(w, errs.CodeRuntimeFileConflict, err.Error(), false)
	case errors.Is(err, runtimestore.ErrTooLarge):
		writeErrorCode(w, errs.CodeRuntimeFileTooLarge, err.Error(), false)
	case errors.Is(err, workspace.ErrInvalidPath):
		writeErrorCode(w, errs.CodeWorkspaceInvalidPath, err.Error(), false)
	case errors.Is(err, runtimestore.ErrInvalidProject), errors.Is(err, workspace.ErrInvalidRuntimeName):
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
	default:
		writeErrorCode(w, errs.CodeInternal, fmt.Sprintf("runtime project operation failed: %v", err), true)
	}
}
