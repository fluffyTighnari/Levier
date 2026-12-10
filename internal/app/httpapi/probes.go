// Levier — admin connectivity probe endpoints.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/fluffyTighnari/levier/internal/ops/mcpcheck"
	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
)

func (s *Server) handleAdminProbe(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.Probes == nil {
		writeErrorCode(w, errs.CodeNotImplemented, "connectivity probes are not configured", false)
		return
	}
	var request probe.Request
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	request.AppID = strings.TrimSpace(request.AppID)
	request.RuntimeName = strings.TrimSpace(request.RuntimeName)
	if request.AppID == "" && request.RuntimeName == "" {
		writeErrorCode(w, errs.CodeBadRequest, "app_id or runtime_name is required", false)
		return
	}
	result := s.cfg.Probes.Run(r.Context(), request)
	s.log.Info("admin action",
		"action", "probe",
		"app_id", result.AppID,
		"runtime_name", result.RuntimeName,
		"runtime_source", result.RuntimeSource,
		"ok", result.OK,
		"duration_ms", result.DurationMS,
		"request_id", r.Header.Get("X-Request-ID"),
	)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdminMCPCheck(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.MCPCheck == nil {
		writeErrorCode(w, errs.CodeNotImplemented, "MCP checks are not configured", false)
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeErrorCode(w, errs.CodeBadRequest, "MCP server name is required", false)
		return
	}
	result, err := s.cfg.MCPCheck.Check(r.Context(), name)
	switch {
	case errors.Is(err, register.ErrMCPServerNotFound):
		writeErrorCode(w, errs.CodeMCPNotFound, "MCP server not found", false)
		return
	case errors.Is(err, mcpcheck.ErrNotConfigured):
		writeErrorCode(w, errs.CodeNotImplemented, "MCP runtime address is not configured", false)
		return
	case err != nil:
		writeErrorCode(w, errs.CodeInternal, "MCP check failed", true)
		return
	}
	s.log.Info("admin action",
		"action", "mcp.check",
		"mcp_name", name,
		"reachable", result.Reachable,
		"tools", len(result.Tools),
		"duration_ms", result.DurationMS,
		"request_id", r.Header.Get("X-Request-ID"),
	)
	writeJSON(w, http.StatusOK, result)
}
