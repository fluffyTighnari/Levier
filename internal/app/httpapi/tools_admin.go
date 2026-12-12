// Levier — admin tool catalog HTTP surface.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
)

// ToolLister is the admin tool catalog subset.
type ToolLister interface {
	ListTools(ctx context.Context, scope, appID string) ([]register.ToolInfo, error)
}

// AdminToolView is one admin-visible tool definition.
type AdminToolView struct {
	ToolID      string          `json:"tool_id"`
	Scope       string          `json:"scope"`
	AppID       string          `json:"app_id,omitempty"`
	AppName     string          `json:"app_name,omitempty"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	ExecutorRef string          `json:"executor_ref,omitempty"`
	TimeoutMS   int             `json:"timeout_ms"`
	ACL         []string        `json:"acl,omitempty"`
	Approval    string          `json:"approval"`
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// AdminToolListResponse is GET /admin/tools.
type AdminToolListResponse struct {
	Tools []AdminToolView `json:"tools"`
}

func (s *Server) handleAdminListTools(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	lister, ok := s.apps.(ToolLister)
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "tool catalog is not configured", false)
		return
	}
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope != "" && scope != "local" && scope != "global" {
		writeErrorCode(w, errs.CodeBadRequest, "scope must be local or global", false)
		return
	}
	appID := strings.TrimSpace(r.URL.Query().Get("app_id"))
	tools, err := lister.ListTools(r.Context(), scope, appID)
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list tools failed", true)
		return
	}
	views := make([]AdminToolView, 0, len(tools))
	for _, tool := range tools {
		views = append(views, AdminToolView{
			ToolID:      tool.ToolID,
			Scope:       tool.Scope,
			AppID:       tool.AppID,
			AppName:     tool.AppName,
			Name:        tool.Name,
			Description: tool.Description,
			Schema:      json.RawMessage(tool.SchemaJSON),
			ExecutorRef: tool.ExecutorRef,
			TimeoutMS:   tool.TimeoutMS,
			ACL:         tool.ACL,
			Approval:    tool.Approval,
			Version:     tool.Version,
			CreatedAt:   tool.CreatedAt,
			UpdatedAt:   tool.UpdatedAt,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, AdminToolListResponse{Tools: views})
}
