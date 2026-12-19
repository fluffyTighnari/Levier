// Levier — internal/platform/db
//
// PostgreSQL integration tests. Set MIDDLEWARE_TEST_DATABASE_URL to run.
//
// Copyright 2026 The Levier Authors.
package db

import (
	"context"
	"strings"
	"testing"
)

func TestOpenRequiresURL(t *testing.T) {
	if _, err := Open(context.Background(), Config{}); err == nil {
		t.Fatal("Open() error = nil, want error")
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("first Migrate() error = %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}

	var applied int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&applied); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	expected := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			expected++
		}
	}
	if applied != expected {
		t.Fatalf("applied migrations = %d, want %d", applied, expected)
	}

	for _, table := range []string{"apps", "app_bindings", "app_runtime_pairs", "tool_defs", "mcp_server_defs", "daemons", "runs", "run_events", "run_tasks", "sessions", "tool_invocations", "app_mcp_refs", "model_providers", "runners", "managed_processes", "managed_process_logs", "runtime_revisions", "sandbox_tasks", "runtime_projects", "runtime_files", "runtimes", "runtime_workspaces", "runtime_containers", "audit_log"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Fatalf("table %q was not created", table)
		}
	}
}
