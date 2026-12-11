// Levier — internal/ops/runtimeimport
//
// Legacy console project migration tests.
//
// Copyright 2026 The Levier Authors.
package runtimeimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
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
	schema := strings.ToLower("mw_test_" + id.New())
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	quoted := pgx.Identifier{schema}.Sanitize()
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

func TestMigrateLegacyProjects(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	runtimes := runtimestore.New(pool)
	revisions := register.New(pool)

	content := "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    return 'migrated'\n"
	hash := sha256.Sum256([]byte(content))
	hashText := hex.EncodeToString(hash[:])
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime_projects
			(runtime_name, display_name, description, template, entrypoint)
		VALUES ('legacy', 'Legacy Runtime', 'from the old project store', 'python', 'runtime.py')
	`); err != nil {
		t.Fatalf("insert legacy project: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime_files
			(runtime_name, path, content, content_hash, size_bytes)
		VALUES ('legacy', 'runtime.py', $1, $2, $3)
	`, content, hashText, len(content)); err != nil {
		t.Fatalf("insert legacy file: %v", err)
	}

	if err := MigrateLegacyProjects(ctx, pool, manager, runtimes, revisions, nil); err != nil {
		t.Fatalf("MigrateLegacyProjects() error = %v", err)
	}
	runtime, err := runtimes.GetRuntime(ctx, "legacy")
	if err != nil || runtime.ActiveRevisionID == "" {
		t.Fatalf("runtime = %+v, %v", runtime, err)
	}
	file, err := manager.ReadFile("legacy", "runtime.py")
	if err != nil || file.Content != content {
		t.Fatalf("workspace file = %+v, %v", file, err)
	}
	list, err := revisions.ListRuntimeRevisions(ctx, "legacy", 10)
	if err != nil || len(list) != 1 || list[0].Status != register.RuntimeRevisionActive {
		t.Fatalf("revisions = %+v, %v", list, err)
	}

	// A second import must not create another revision or rewrite the file.
	if err := MigrateLegacyProjects(ctx, pool, manager, runtimes, revisions, nil); err != nil {
		t.Fatalf("second MigrateLegacyProjects() error = %v", err)
	}
	list, err = revisions.ListRuntimeRevisions(ctx, "legacy", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("revisions after second import = %+v, %v", list, err)
	}
}
