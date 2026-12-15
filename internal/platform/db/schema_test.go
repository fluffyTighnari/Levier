// Levier — internal/platform/db
//
// P5-37 schema and index tests.
//
// Copyright 2026 The Levier Authors.
package db

import (
	"context"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

func TestSchemaTablesIndexesAndConstraints(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	for _, index := range []string{
		"uq_tool_defs_local",
		"uq_tool_defs_global",
		"idx_tool_defs_scope",
		"idx_sessions_app_status",
		"idx_sessions_expires",
		"idx_tool_invocations_run",
		"idx_tool_invocations_status",
		"idx_runs_app_status",
		"idx_run_events_type",
		"idx_run_events_custom_name",
		"uq_apps_api_key_hash",
		"idx_apps_status",
		"uq_apps_tenant_name",
		"idx_apps_tenant_status",
		"idx_app_bindings_tenant",
		"idx_app_bindings_runtime",
		"idx_runners_status_lease",
		"idx_managed_processes_runner_kind",
		"idx_managed_processes_desired",
		"idx_managed_processes_app_id",
		"idx_app_connections_source",
		"idx_managed_process_logs_process",
		"idx_runs_tenant_status",
		"idx_sessions_tenant_app_status",
		"idx_app_mcp_refs_mcp",
		"idx_runs_terminal_updated",
		"idx_sessions_status_expires",
		"idx_runs_ops_created",
		"idx_runs_ops_app_created",
		"idx_runs_ops_daemon_created",
		"idx_run_tasks_ops_updated",
		"uq_model_providers_default",
	} {
		var exists bool
		if err := pool.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = current_schema() AND indexname = $1)",
			index,
		).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", index, err)
		}
		if !exists {
			t.Fatalf("index %q does not exist", index)
		}
	}

	// Session content moved to the runtime, so the platform must no longer have
	// anywhere to put it.
	for _, column := range []string{"checkpoint_blob", "event_attempt", "event_watermark"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema()
				  AND table_name = 'sessions'
				  AND column_name = $1
			)`, column).Scan(&exists); err != nil {
			t.Fatalf("check sessions.%s: %v", column, err)
		}
		if exists {
			t.Fatalf("sessions.%s still exists; the platform no longer stores it", column)
		}
	}

	for _, column := range []string{"name", "schema_version"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema()
				  AND table_name = 'run_events'
				  AND column_name = $1
			)`, column).Scan(&exists); err != nil {
			t.Fatalf("check run_events.%s: %v", column, err)
		}
		if !exists {
			t.Fatalf("run_events.%s is missing", column)
		}
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO tool_defs (tool_id, scope, app_id, name, schema_json)
		VALUES ('bad-local', 'local', NULL, 'bad', '{}')
	`); err == nil {
		t.Fatal("local tool without app_id was accepted")
	}

	appID := "app-schema-" + t.Name()
	if _, err := pool.Exec(ctx, `
		INSERT INTO apps (app_id, name, api_key_hash) VALUES ($1, $1, 'hash')
	`, appID); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO tool_defs (tool_id, scope, app_id, name, schema_json)
		VALUES ('local-1', 'local', $1, 'search', '{}')
	`, appID); err != nil {
		t.Fatalf("insert local tool: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO tool_defs (tool_id, scope, app_id, name, schema_json)
		VALUES ('local-2', 'local', $1, 'search', '{}')
	`, appID); err == nil {
		t.Fatal("duplicate local tool name was accepted")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO tool_defs (tool_id, scope, name, schema_json)
		VALUES ('global-1', 'global', 'fetch', '{}')
	`); err == nil {
		t.Fatal("global tool without executor_ref was accepted")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO tool_defs (tool_id, scope, name, schema_json, executor_ref)
		VALUES ('global-2', 'global', 'fetch', '{}', 'builtin:http')
	`); err != nil {
		t.Fatalf("insert global tool: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO sessions (session_id, app_id, status)
		VALUES ('session-1', $1, 'bogus')
	`, appID); err == nil {
		t.Fatal("invalid session status was accepted")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO sessions (session_id, app_id, status)
		VALUES ('session-1', $1, 'active')
	`, appID); err != nil {
		t.Fatalf("insert session: %v", err)
	}

	if _, err := pool.Exec(ctx,
		"INSERT INTO runs (run_id, app_id, status, attempt) VALUES ('run-bad', $1, 'bogus', 0)",
		appID,
	); err == nil {
		t.Fatal("invalid run status was accepted")
	}
}

// TestCheckpointSizeIsBoundedInTheDatabase keeps the storage budget enforceable
// no matter which code path writes the blob.
func TestCheckpointSizeIsBoundedInTheDatabase(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	var appID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO apps (app_id, tenant_id, name, api_key_hash)
		VALUES ('app-size', 'default', 'size-check', 'hash-size')
		RETURNING app_id
	`).Scan(&appID); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO runs (run_id, app_id, status, attempt) VALUES ('run-size', $1, 'queued', 0)
	`, appID); err != nil {
		t.Fatalf("insert run: %v", err)
	}

	oversized := make([]byte, (1<<20)+1)
	if _, err := pool.Exec(ctx,
		"UPDATE runs SET checkpoint_blob = $1 WHERE run_id = 'run-size'", oversized,
	); err == nil {
		t.Fatal("an oversized run checkpoint was accepted")
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO sessions (session_id, app_id, tenant_id, status, checkpoint_blob)
		VALUES ('session-size', $1, 'default', 'active', $2)
	`, appID, oversized); err == nil {
		t.Fatal("an oversized session checkpoint was accepted")
	}
}

// TestTaskTypeConstraintMatchesGoVocabulary keeps the two definitions of the
// task vocabulary in step. A new Go task type that the constraint rejects fails
// silently at runtime: the enqueue error only reaches a log line.
func TestTaskTypeConstraintMatchesGoVocabulary(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	var definition string
	if err := pool.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid)
		FROM pg_constraint
		WHERE conrelid = 'run_tasks'::regclass
		  AND conname = 'run_tasks_task_type_check'
	`).Scan(&definition); err != nil {
		t.Fatalf("read task type constraint: %v", err)
	}

	for _, taskType := range []workflow.TaskType{
		workflow.TaskDispatch,
		workflow.TaskRetry,
		workflow.TaskTimeout,
		workflow.TaskWaitTimeout,
		workflow.TaskReconcile,
	} {
		if !taskType.Valid() {
			t.Fatalf("task type %q reports itself invalid", taskType)
		}
		if !strings.Contains(definition, "'"+string(taskType)+"'") {
			t.Fatalf(
				"task type %q is missing from %s; add a migration that extends it",
				taskType, definition,
			)
		}
	}
}
