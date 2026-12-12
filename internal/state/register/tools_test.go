// Levier — tool catalog tests.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"testing"
)

func TestListTools(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()
	app, _, _, err := registry.RegisterApp(ctx, "tool-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	if _, err := registry.ReplaceLocalTools(ctx, app.AppID, []ToolInput{{
		Name: "local_tool", Description: "local", SchemaJSON: `{"type":"object"}`, TimeoutMS: 1000,
	}}); err != nil {
		t.Fatalf("ReplaceLocalTools() error = %v", err)
	}
	if _, err := registry.UpsertGlobalTool(ctx, GlobalToolInput{
		Name: "global_tool", Description: "global", SchemaJSON: `{"type":"object"}`,
		ExecutorRef: "http", TimeoutMS: 2000, ACL: []string{app.AppID}, Approval: ApprovalHuman,
	}); err != nil {
		t.Fatalf("UpsertGlobalTool() error = %v", err)
	}

	local, err := registry.ListTools(ctx, "local", app.AppID)
	if err != nil {
		t.Fatalf("ListTools(local) error = %v", err)
	}
	if len(local) != 1 || local[0].Name != "local_tool" || local[0].AppName != "tool-app" ||
		local[0].AppID != app.AppID || local[0].Version == 0 {
		t.Fatalf("local tools = %+v", local)
	}

	global, err := registry.ListTools(ctx, "global", "")
	if err != nil {
		t.Fatalf("ListTools(global) error = %v", err)
	}
	if len(global) != 1 || global[0].Name != "global_tool" || global[0].Approval != ApprovalHuman {
		t.Fatalf("global tools = %+v", global)
	}

	all, err := registry.ListTools(ctx, "", "")
	if err != nil || len(all) != 2 {
		t.Fatalf("ListTools(all) = %+v, %v", all, err)
	}
	if _, err := registry.ListTools(ctx, "bad", ""); err == nil {
		t.Fatal("ListTools(bad scope) error = nil")
	}
}
