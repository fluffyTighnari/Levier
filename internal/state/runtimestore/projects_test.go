// Levier — internal/state/runtimestore
//
// Virtual Runtime project store tests.
//
// Copyright 2026 The Levier Authors.
package runtimestore

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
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

func TestRuntimeProjectLifecycle(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	project, err := store.CreateProject(ctx, "demo", "Demo Runtime", "Handles a simple goal")
	if err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}
	if project.RuntimeName != "demo" || project.Entrypoint != "runtime.py" || project.FileCount != 1 {
		t.Fatalf("project = %+v", project)
	}
	if _, err := store.CreateProject(ctx, "demo", "", ""); !errors.Is(err, ErrProjectExists) {
		t.Fatalf("duplicate project error = %v", err)
	}

	file, err := store.GetFile(ctx, "demo", "runtime.py")
	if err != nil {
		t.Fatalf("GetFile() error = %v", err)
	}
	if file.Content != runtimeproject.PythonTemplate {
		t.Fatalf("starter content = %q", file.Content)
	}
	if _, err := store.PutFile(ctx, "demo", "runtime.py", "x", ""); !errors.Is(err, ErrFileConflict) {
		t.Fatalf("create over existing error = %v", err)
	}
	updated, err := store.PutFile(ctx, "demo", "runtime.py", "print('hello')\n", file.Hash)
	if err != nil {
		t.Fatalf("PutFile(update) error = %v", err)
	}
	if updated.Hash == file.Hash || updated.Content != "print('hello')\n" {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := store.PutFile(ctx, "demo", "helpers/tool.py", "VALUE = 1\n", ""); err != nil {
		t.Fatalf("PutFile(create nested) error = %v", err)
	}
	files, err := store.ListFiles(ctx, "demo")
	if err != nil {
		t.Fatalf("ListFiles() error = %v", err)
	}
	if len(files) != 2 || files[1].Path != "runtime.py" {
		t.Fatalf("files = %+v", files)
	}
	project, err = store.GetProject(ctx, "demo")
	if err != nil || project.FileCount != 2 || project.TotalBytes == 0 {
		t.Fatalf("project stats = %+v, %v", project, err)
	}

	for _, path := range []string{"../escape", "/etc/passwd", `a\b`, ".env"} {
		if _, err := store.GetFile(ctx, "demo", path); err == nil {
			t.Fatalf("unsafe path %q was accepted", path)
		}
	}
	if _, err := store.PutFile(ctx, "demo", "big.py", strings.Repeat("x", int(MaxFileBytes)+1), ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized file error = %v", err)
	}

	if err := store.DeleteProject(ctx, "demo"); err != nil {
		t.Fatalf("DeleteProject() error = %v", err)
	}
	if _, err := store.GetProject(ctx, "demo"); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("deleted project error = %v", err)
	}
}
