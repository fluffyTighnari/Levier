// Levier — run failure explanation HTTP surface.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// ExplainRunRequest is POST /admin/assistant/explain.
type ExplainRunRequest struct {
	RunID string `json:"run_id"`
}

func (s *Server) handleAdminExplainRun(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.Assistant == nil {
		writeErrorCode(w, errs.CodeAssistantNotConfigured, "assistant is not configured", false)
		return
	}
	var request ExplainRunRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	runID := strings.TrimSpace(request.RunID)
	if runID == "" {
		writeErrorCode(w, errs.CodeBadRequest, "run_id is required", false)
		return
	}
	run, err := s.runs.GetRun(r.Context(), runID)
	if errors.Is(err, runstore.ErrRunNotFound) {
		writeErrorCode(w, errs.CodeRunNotFound, "run not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get run failed", true)
		return
	}
	if !s.canAccessApp(r, run.AppID) {
		writeErrorCode(w, errs.CodeRunNotFound, "run not found", false)
		return
	}

	events, err := s.runs.ListEvents(r.Context(), run.RunID, 0, 0, 200)
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list run events failed", true)
		return
	}
	tools := []runstore.ToolInvocation(nil)
	if lister, ok := s.runs.(ToolInvocationLister); ok {
		tools, err = lister.ListToolInvocations(r.Context(), run.RunID, 100)
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "list tool invocations failed", true)
			return
		}
	}
	logs := []observe.LogEntry(nil)
	if s.cfg.Logs != nil {
		logs = s.cfg.Logs.List(observe.LogFilter{RunID: run.RunID, Limit: 100})
	}

	input := assistant.ExplainInput{
		RunID:       run.RunID,
		AppID:       run.AppID,
		TenantID:    run.TenantID,
		RuntimeName: run.RuntimeName,
		Status:      run.Status,
		Attempt:     int(run.Attempt),
		CreatedAt:   run.CreatedAt,
		UpdatedAt:   run.UpdatedAt,
		Events:      make([]assistant.ExplainEvent, 0, len(events)),
		Tools:       make([]assistant.ExplainTool, 0, len(tools)),
		Logs:        make([]assistant.ExplainLog, 0, len(logs)),
	}
	for _, event := range events {
		input.Events = append(input.Events, assistant.ExplainEvent{
			Type: event.Type, Name: event.Name, Payload: event.Payload,
		})
	}
	for _, tool := range tools {
		input.Tools = append(input.Tools, assistant.ExplainTool{
			Name: tool.ToolName, Status: tool.Status, Error: tool.ErrorJSON,
		})
	}
	for _, entry := range logs {
		input.Logs = append(input.Logs, assistant.ExplainLog{
			Level: entry.Level, Message: entry.Message, Attrs: entry.Attrs,
		})
	}

	explanation, err := s.cfg.Assistant.ExplainRun(r.Context(), input)
	if errors.Is(err, assistant.ErrNotConfigured) {
		writeErrorCode(w, errs.CodeAssistantNotConfigured,
			"assistant requires an enabled default model provider with a configured secret", false)
		return
	}
	if err != nil {
		s.log.Warn("run explain failed", "run", run.RunID, "err", err)
		writeErrorCode(w, errs.CodeAssistantFailed, "Run explanation failed", true)
		return
	}
	writeJSON(w, http.StatusOK, explanation)
}
