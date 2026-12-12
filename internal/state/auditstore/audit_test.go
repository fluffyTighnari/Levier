// Levier — audit store tests.
//
// Copyright 2026 The Levier Authors.
package auditstore

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/testing/testutil"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testutil.EnvOrLegacy("LEVIER_TEST_POSTGRES", "MIDDLEWARE_TEST_POSTGRES") != "1" {
		t.Skip("LEVIER_TEST_POSTGRES is not set to 1")
	}
	dsn := testutil.EnvOrLegacy("LEVIER_TEST_DATABASE_URL", "MIDDLEWARE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEVIER_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	schema := strings.ToLower("audit_test_" + id.New())
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	quoted := `"` + schema + `"`
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		pool.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		pool.Close()
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	return pool
}

func TestAppendAndList(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	entries := []Entry{
		{
			ActorIP: "127.0.0.1", ActorNickname: "alice", Action: "app.status",
			TargetType: "app", TargetID: "app-1", RequestID: "req-1",
			Detail: map[string]any{"status": "disabled"},
		},
		{
			ActorIP: "127.0.0.2", ActorNickname: "bob", Action: "runtime.update",
			TargetType: "runtime", TargetID: "echo1",
			Detail: map[string]any{"max_concurrent_runs": 3},
		},
	}
	for _, entry := range entries {
		if err := store.Append(ctx, entry); err != nil {
			t.Fatalf("Append() error = %v", err)
		}
	}

	listed, err := store.List(ctx, Filter{Action: "app.st", TargetType: "app"})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed) != 1 || listed[0].TargetID != "app-1" || listed[0].ActorNickname != "alice" {
		t.Fatalf("listed = %+v", listed)
	}
	if listed[0].Detail["status"] != "disabled" {
		t.Fatalf("detail = %+v", listed[0].Detail)
	}

	byActor, err := store.List(ctx, Filter{Actor: "bob"})
	if err != nil || len(byActor) != 1 || byActor[0].Action != "runtime.update" {
		t.Fatalf("byActor = %+v, %v", byActor, err)
	}
}
