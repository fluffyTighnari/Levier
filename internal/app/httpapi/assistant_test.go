// Levier — run explanation endpoint tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakeRunAssistant struct {
	explanation assistant.Explanation
	err         error
	input       assistant.ExplainInput
}

func (f *fakeRunAssistant) SuggestRuntime(context.Context, string, string) (assistant.Suggestion, error) {
	return assistant.Suggestion{}, nil
}

func (f *fakeRunAssistant) ExplainRun(_ context.Context, input assistant.ExplainInput) (assistant.Explanation, error) {
	f.input = input
	return f.explanation, f.err
}

func TestAdminExplainRun(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	store.runs["run-failed"] = runstore.Run{
		RunID: "run-failed", AppID: "app-1", TenantID: "default",
		RuntimeName: "echo1", Status: "failed", Attempt: 2,
		CreatedAt: now, UpdatedAt: now.Add(time.Second),
	}
	store.events = []runstore.Event{{
		Attempt: 1, Seq: 1,
		Type: "RUN_STATUS", Name: "failed", Payload: json.RawMessage(`{"error":"tool timeout"}`),
	}}
	store.toolInvocations = []runstore.ToolInvocation{{
		InvocationID: "inv-1", RunID: "run-failed", ToolName: "slow_tool",
		Status: "failed", ErrorJSON: json.RawMessage(`{"code":"TOOL_TIMEOUT"}`),
	}}
	logs := &fakeLogSource{logs: []observe.LogEntry{{
		At: now, Level: "error", Message: "tool timed out",
		Attrs: map[string]any{"run_id": "run-failed"},
	}}}
	ai := &fakeRunAssistant{explanation: assistant.Explanation{
		Explanation: "The tool exceeded its timeout.",
		LikelyCause: "slow_tool is slower than tool_timeout_ms",
		NextSteps:   []string{"raise tool_timeout_ms", "profile slow_tool"},
		Citations:   []string{"event:RUN_STATUS/failed"},
	}}
	server := NewServer(store, &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Logs:       logs,
		Assistant:  ai,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/assistant/explain", "admin-token",
		[]byte(`{"run_id":"run-failed"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body assistant.Explanation
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode explanation: %v", err)
	}
	resp.Body.Close()
	if body.LikelyCause != ai.explanation.LikelyCause || len(body.NextSteps) != 2 {
		t.Fatalf("explanation = %+v", body)
	}
	if ai.input.RunID != "run-failed" || len(ai.input.Events) != 1 ||
		len(ai.input.Tools) != 1 || len(ai.input.Logs) != 1 {
		t.Fatalf("assistant input = %+v", ai.input)
	}
	if logs.filter.RunID != "run-failed" {
		t.Fatalf("log filter = %+v", logs.filter)
	}
}

func TestAdminExplainRunNotConfigured(t *testing.T) {
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{AdminToken: "admin-token"})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/assistant/explain", "admin-token",
		[]byte(`{"run_id":"run-1"}`))
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	resp.Body.Close()
}
