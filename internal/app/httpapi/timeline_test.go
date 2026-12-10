// Levier — operator timeline tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type timelineFakeStore struct {
	*fakeStore
	tools []runstore.ToolInvocation
}

func (s *timelineFakeStore) ListToolInvocations(_ context.Context, _ string, limit int) ([]runstore.ToolInvocation, error) {
	result := s.tools
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func TestAdminTimeline(t *testing.T) {
	store := newFakeStore()
	run := runstore.Run{
		RunID:         "run-timeline",
		AppID:         "app-1",
		TenantID:      "default",
		Runtime:       "normal",
		RuntimeName:   "echo1",
		Status:        "failed",
		Attempt:       1,
		Input:         json.RawMessage(`[{"role":"user","content":"hello","api_key":"super-secret"}]`),
		Params:        json.RawMessage(`{"max_steps":8,"token":"super-secret"}`),
		Model:         json.RawMessage(`{"provider":"deepseek","api_key":"super-secret"}`),
		RunTimeoutMS:  1000,
		ToolTimeoutMS: 100,
	}
	store.runs[run.RunID] = run
	store.events = []runstore.Event{
		{
			RunID: run.RunID, Attempt: 1, Seq: 1, Source: "daemon", Type: "RUN_STATUS",
			Payload: json.RawMessage(`{"status":"running","api_key":"super-secret"}`), TSMs: 1000,
		},
		{
			RunID: run.RunID, Attempt: 1, Seq: 2, Source: "daemon", Type: "TOOL_CALL_END",
			Payload: json.RawMessage(`{"tool":"counter_add","result":{"token":"super-secret"}}`), TSMs: 2000,
		},
	}
	completed := time.UnixMilli(2500)
	storeTools := []runstore.ToolInvocation{
		{
			InvocationID: "inv-1", RunID: run.RunID, ToolName: "counter_add", Status: "completed",
			ResultJSON: json.RawMessage(`{"value":3,"token":"super-secret"}`), CreatedAt: time.UnixMilli(1500),
			CompletedAt: &completed,
		},
		{
			InvocationID: "inv-2", RunID: run.RunID, ToolName: "counter_get", Status: "failed",
			ErrorJSON: json.RawMessage(`{"code":"TOOL_EXEC_ERROR","message":"boom","api_key":"super-secret"}`),
			CreatedAt: time.UnixMilli(2000),
		},
	}
	server := NewServer(&timelineFakeStore{fakeStore: store, tools: storeTools}, &fakeQueue{}, Config{
		AdminToken: "admin-token",
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodGet, httpServer.URL+"/admin/runs/"+run.RunID+"/timeline?limit=1", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := readAll(resp)
	if strings.Contains(string(body), "super-secret") {
		t.Fatalf("timeline leaked a secret: %s", body)
	}
	var timeline AdminTimelineResponse
	if err := json.Unmarshal(body, &timeline); err != nil {
		t.Fatalf("decode timeline: %v (%s)", err, body)
	}
	if timeline.Run.RunID != run.RunID || timeline.Run.Status != "failed" {
		t.Fatalf("run = %+v", timeline.Run)
	}
	if len(timeline.Events) != 1 || timeline.Events[0].Seq != 1 {
		t.Fatalf("events = %+v", timeline.Events)
	}
	if !timeline.HasMore || timeline.NextCursor == "" {
		t.Fatalf("has_more=%v next_cursor=%q", timeline.HasMore, timeline.NextCursor)
	}
	if len(timeline.ToolInvocations) != 2 {
		t.Fatalf("tool invocations = %+v", timeline.ToolInvocations)
	}
	if !strings.Contains(string(timeline.Run.Input), observeRedacted) {
		t.Fatalf("input was not redacted: %s", timeline.Run.Input)
	}
	if !strings.Contains(string(timeline.ToolInvocations[0].Result), observeRedacted) {
		t.Fatalf("tool result was not redacted: %s", timeline.ToolInvocations[0].Result)
	}

	second := request(t, http.MethodGet,
		httpServer.URL+"/admin/runs/"+run.RunID+"/timeline?limit=1&cursor="+timeline.NextCursor,
		"admin-token", nil)
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second page status = %d", second.StatusCode)
	}
	secondBody, _ := readAll(second)
	var secondTimeline AdminTimelineResponse
	if err := json.Unmarshal(secondBody, &secondTimeline); err != nil {
		t.Fatalf("decode second timeline: %v", err)
	}
	if len(secondTimeline.Events) != 1 || secondTimeline.Events[0].Seq != 2 {
		t.Fatalf("second events = %+v", secondTimeline.Events)
	}
	if secondTimeline.HasMore {
		t.Fatalf("second page has_more = true")
	}

	truncated := request(t, http.MethodGet,
		httpServer.URL+"/admin/runs/"+run.RunID+"/timeline?limit=10&tool_limit=1",
		"admin-token", nil)
	if truncated.StatusCode != http.StatusOK {
		t.Fatalf("truncated status = %d", truncated.StatusCode)
	}
	truncatedBody, _ := readAll(truncated)
	var truncatedTimeline AdminTimelineResponse
	if err := json.Unmarshal(truncatedBody, &truncatedTimeline); err != nil {
		t.Fatalf("decode truncated timeline: %v", err)
	}
	if !truncatedTimeline.ToolInvocationsTruncated || len(truncatedTimeline.ToolInvocations) != 1 {
		t.Fatalf("tool truncation = %+v", truncatedTimeline)
	}

	missing := request(t, http.MethodGet, httpServer.URL+"/admin/runs/unknown/timeline", "admin-token", nil)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status = %d", missing.StatusCode)
	}
	unauthorized := request(t, http.MethodGet, httpServer.URL+"/admin/runs/"+run.RunID+"/timeline", "", nil)
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	badCursor := request(t, http.MethodGet,
		httpServer.URL+"/admin/runs/"+run.RunID+"/timeline?cursor=not-base64", "admin-token", nil)
	if badCursor.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad cursor status = %d", badCursor.StatusCode)
	}
	badCursor.Body.Close()

	emptyStore := newFakeStore()
	emptyStore.runs["run-empty"] = runstore.Run{
		RunID:       "run-empty",
		AppID:       "app-1",
		Runtime:     "normal",
		RuntimeName: "echo1",
		Status:      "queued",
	}
	emptyServer := NewServer(emptyStore, &fakeQueue{}, Config{AdminToken: "admin-token"})
	emptyHTTP := httptest.NewServer(emptyServer.Handler())
	t.Cleanup(emptyHTTP.Close)
	emptyResp := request(t, http.MethodGet, emptyHTTP.URL+"/admin/runs/run-empty/timeline", "admin-token", nil)
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("empty timeline status = %d", emptyResp.StatusCode)
	}
	emptyBody, _ := readAll(emptyResp)
	var emptyTimeline AdminTimelineResponse
	if err := json.Unmarshal(emptyBody, &emptyTimeline); err != nil {
		t.Fatalf("decode empty timeline: %v", err)
	}
	if len(emptyTimeline.Events) != 0 || len(emptyTimeline.ToolInvocations) != 0 || emptyTimeline.HasMore {
		t.Fatalf("empty timeline = %+v", emptyTimeline)
	}
}

const observeRedacted = "[REDACTED]"

func readAll(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
