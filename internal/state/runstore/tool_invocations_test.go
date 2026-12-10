// Levier — internal/state/runstore
//
// PostgreSQL tool invocation read tests.
//
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

func TestListToolInvocations(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	app := createApp(t, store)
	run, err := store.CreateRun(ctx, Run{
		RunID:       "run-" + id.New(),
		AppID:       app.AppID,
		Runtime:     "normal",
		RuntimeName: "echo1",
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	_, err = store.pool.Exec(ctx, `
		INSERT INTO tool_invocations
			(invocation_id, run_id, tool_name, status, result_json, created_at, completed_at)
		VALUES
			($1, $2, 'counter_add', 'completed', '{"value":3}', now() - interval '2 seconds', now() - interval '1 second'),
			($3, $2, 'counter_get', 'failed', NULL, now(), now())
	`, "inv-1-"+id.New(), run.RunID, "inv-2-"+id.New())
	if err != nil {
		t.Fatalf("insert invocations: %v", err)
	}

	invocations, err := store.ListToolInvocations(ctx, run.RunID, 10)
	if err != nil {
		t.Fatalf("ListToolInvocations() error = %v", err)
	}
	if len(invocations) != 2 {
		t.Fatalf("invocations = %d, want 2", len(invocations))
	}
	if invocations[0].ToolName != "counter_add" || invocations[1].ToolName != "counter_get" {
		t.Fatalf("order = %q, %q", invocations[0].ToolName, invocations[1].ToolName)
	}
	if string(invocations[0].ResultJSON) != `{"value":3}` {
		t.Fatalf("result = %s", invocations[0].ResultJSON)
	}
	if invocations[0].CompletedAt == nil {
		t.Fatal("completed_at is nil for completed invocation")
	}

	limited, err := store.ListToolInvocations(ctx, run.RunID, 1)
	if err != nil {
		t.Fatalf("ListToolInvocations(limit=1) error = %v", err)
	}
	if len(limited) != 1 || limited[0].ToolName != "counter_add" {
		t.Fatalf("limited = %+v", limited)
	}

	empty, err := store.ListToolInvocations(ctx, "run-"+id.New(), 10)
	if err != nil {
		t.Fatalf("ListToolInvocations(empty) error = %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty = %+v", empty)
	}

	var decoded any
	if err := json.Unmarshal(invocations[0].ResultJSON, &decoded); err != nil {
		t.Fatalf("decode result: %v", err)
	}
}
