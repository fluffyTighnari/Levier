// Levier — operator run timeline.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

const (
	defaultTimelineLimit = 200
	maxTimelineLimit     = 1000
)

// ToolInvocationLister is the optional runstore subset used by the timeline.
type ToolInvocationLister interface {
	ListToolInvocations(ctx context.Context, runID string, limit int) ([]runstore.ToolInvocation, error)
}

// AdminTimelineRunView is the operator run projection with a redacted input,
// params, and model projection.
type AdminTimelineRunView struct {
	AdminRunView
	Input         json.RawMessage `json:"input,omitempty"`
	Params        json.RawMessage `json:"params,omitempty"`
	Model         json.RawMessage `json:"model,omitempty"`
	RunTimeoutMS  int             `json:"run_timeout_ms"`
	ToolTimeoutMS int             `json:"tool_timeout_ms"`
}

// AdminToolInvocationView is one tool execution in the timeline.
type AdminToolInvocationView struct {
	InvocationID string          `json:"invocation_id"`
	ToolName     string          `json:"tool_name"`
	Status       string          `json:"status"`
	Result       json.RawMessage `json:"result,omitempty"`
	Error        json.RawMessage `json:"error,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	CompletedAt  *time.Time      `json:"completed_at,omitempty"`
}

// AdminTimelineResponse is the stable operator timeline payload.
type AdminTimelineResponse struct {
	Run                      AdminTimelineRunView      `json:"run"`
	Events                   []RunEventView            `json:"events"`
	ToolInvocations          []AdminToolInvocationView `json:"tool_invocations"`
	HasMore                  bool                      `json:"has_more"`
	NextCursor               string                    `json:"next_cursor,omitempty"`
	ToolInvocationsTruncated bool                      `json:"tool_invocations_truncated,omitempty"`
}

type timelineCursor struct {
	Attempt int   `json:"attempt"`
	Seq     int64 `json:"seq"`
}

func (s *Server) handleAdminTimeline(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	runID := r.PathValue("run_id")
	run, err := s.runs.GetRun(r.Context(), runID)
	if errors.Is(err, runstore.ErrRunNotFound) {
		writeErrorCode(w, errs.CodeRunNotFound, "run not found", false)
		return
	}
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "get run failed", true)
		return
	}

	afterAttempt, err := queryInt32(r.URL.Query().Get("after_attempt"))
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "after_attempt must be a non-negative integer", false)
		return
	}
	afterSeq, err := queryInt64(r.URL.Query().Get("after_seq"))
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, "after_seq must be a non-negative integer", false)
		return
	}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		decoded, decodeErr := decodeTimelineCursor(cursor)
		if decodeErr != nil || decoded.Attempt > int(^uint32(0)>>1) {
			writeErrorCode(w, errs.CodeBadRequest, "invalid cursor", false)
			return
		}
		afterAttempt = int32(decoded.Attempt)
		afterSeq = decoded.Seq
	}
	limit, err := queryAdminLimit(r.URL.Query().Get("limit"), defaultTimelineLimit, maxTimelineLimit)
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	toolLimit, err := queryAdminLimit(r.URL.Query().Get("tool_limit"), defaultTimelineLimit, maxTimelineLimit)
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}

	tasks := []workflow.Task(nil)
	if lister, ok := s.queue.(TaskLister); ok {
		tasks, err = lister.ListTasks(r.Context(), workflow.TaskFilter{
			RunID: run.RunID,
			Limit: 100,
		})
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "list run tasks failed", true)
			return
		}
	}

	eventRequestLimit := limit
	if eventRequestLimit < maxTimelineLimit {
		eventRequestLimit++
	}
	events, err := s.runs.ListEvents(r.Context(), run.RunID, afterAttempt, afterSeq, eventRequestLimit)
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list events failed", true)
		return
	}
	eventsMore := len(events) > limit
	if eventsMore {
		events = events[:limit]
	}
	eventViews := make([]RunEventView, 0, len(events))
	for _, event := range events {
		eventViews = append(eventViews, RunEventView{
			RunID:         event.RunID,
			Attempt:       int32(event.Attempt),
			Seq:           event.Seq,
			Source:        event.Source,
			EventType:     event.Type,
			Name:          event.Name,
			SchemaVersion: event.SchemaVersion,
			Data:          observe.RedactJSON(event.Payload),
			TSMillis:      event.TSMs,
		})
	}

	var tools []runstore.ToolInvocation
	if lister, ok := s.runs.(ToolInvocationLister); ok {
		toolRequestLimit := toolLimit
		if toolRequestLimit < 1000 {
			toolRequestLimit++
		}
		tools, err = lister.ListToolInvocations(r.Context(), run.RunID, toolRequestLimit)
		if err != nil {
			writeErrorCode(w, errs.CodeInternal, "list tool invocations failed", true)
			return
		}
	}
	toolsTruncated := len(tools) > toolLimit
	if toolsTruncated {
		tools = tools[:toolLimit]
	}
	toolViews := make([]AdminToolInvocationView, 0, len(tools))
	for _, tool := range tools {
		toolViews = append(toolViews, AdminToolInvocationView{
			InvocationID: tool.InvocationID,
			ToolName:     tool.ToolName,
			Status:       tool.Status,
			Result:       observe.RedactJSON(tool.ResultJSON),
			Error:        observe.RedactJSON(tool.ErrorJSON),
			CreatedAt:    tool.CreatedAt,
			CompletedAt:  tool.CompletedAt,
		})
	}

	runView := AdminTimelineRunView{
		AdminRunView:  adminRunView(run, tasks),
		Input:         observe.RedactJSON(run.Input),
		Params:        observe.RedactJSON(run.Params),
		Model:         observe.RedactJSON(run.Model),
		RunTimeoutMS:  run.RunTimeoutMS,
		ToolTimeoutMS: run.ToolTimeoutMS,
	}
	response := AdminTimelineResponse{
		Run:                      runView,
		Events:                   eventViews,
		ToolInvocations:          toolViews,
		HasMore:                  eventsMore || toolsTruncated,
		ToolInvocationsTruncated: toolsTruncated,
	}
	if eventsMore && len(events) > 0 {
		last := events[len(events)-1]
		response.NextCursor = encodeTimelineCursor(last.Attempt, last.Seq)
	}
	writeJSON(w, http.StatusOK, response)
}

func encodeTimelineCursor(attempt int, seq int64) string {
	encoded, _ := json.Marshal(timelineCursor{Attempt: attempt, Seq: seq})
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeTimelineCursor(value string) (timelineCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return timelineCursor{}, fmt.Errorf("invalid cursor")
	}
	var cursor timelineCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.Attempt < 0 || cursor.Seq < 0 {
		return timelineCursor{}, fmt.Errorf("invalid cursor")
	}
	return cursor, nil
}
