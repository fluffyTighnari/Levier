// Levier — internal/state/register
//
// App registration and API-key tests.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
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

func TestRegisterAppAndAuthenticate(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()

	app, key, created, err := registry.RegisterApp(ctx, "my-app", true)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	if !created || key == "" || !strings.HasPrefix(key, "mw_") {
		t.Fatalf("created=%v key=%q", created, key)
	}
	if app.AppID == "" || app.Name != "my-app" || !app.Multiagent || app.Status != "active" {
		t.Fatalf("app = %+v", app)
	}
	if app.APIKeyHash == key || app.APIKeyHash == "" {
		t.Fatal("API key was stored in plaintext or not hashed")
	}

	authenticated, err := registry.AuthenticateAPIKey(ctx, key)
	if err != nil {
		t.Fatalf("AuthenticateAPIKey() error = %v", err)
	}
	if authenticated.AppID != app.AppID {
		t.Fatalf("authenticated app = %q, want %q", authenticated.AppID, app.AppID)
	}
	if _, err := registry.AuthenticateAPIKey(ctx, "mw_wrong"); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("wrong key error = %v", err)
	}

	duplicate, duplicateKey, duplicateCreated, err := registry.RegisterApp(ctx, "my-app", false)
	if err != nil {
		t.Fatalf("duplicate RegisterApp() error = %v", err)
	}
	if duplicateCreated || duplicateKey != "" || duplicate.AppID != app.AppID {
		t.Fatalf("duplicate = %+v key=%q created=%v", duplicate, duplicateKey, duplicateCreated)
	}
}

func TestUpdateAndRotateApp(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()
	app, key, _, err := registry.RegisterApp(ctx, "before", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	if _, err := registry.UpdateApp(ctx, app.AppID, "after", true); err != nil {
		t.Fatalf("UpdateApp() error = %v", err)
	}
	updated, err := registry.GetApp(ctx, app.AppID)
	if err != nil || updated.Name != "after" || !updated.Multiagent {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	byName, err := registry.GetAppByName(ctx, "after")
	if err != nil || byName.AppID != app.AppID {
		t.Fatalf("GetAppByName() = %+v, %v", byName, err)
	}

	newKey, err := registry.RotateAPIKey(ctx, app.AppID)
	if err != nil {
		t.Fatalf("RotateAPIKey() error = %v", err)
	}
	if newKey == "" || newKey == key {
		t.Fatalf("new key = %q", newKey)
	}
	if _, err := registry.AuthenticateAPIKey(ctx, key); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("old key error = %v", err)
	}
	if _, err := registry.AuthenticateAPIKey(ctx, newKey); err != nil {
		t.Fatalf("new key error = %v", err)
	}
}

func TestAppStatusAndDelete(t *testing.T) {
	pool := testPool(t)
	registry := New(pool)
	ctx := context.Background()

	app, key, _, err := registry.RegisterApp(ctx, "lifecycle-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	disabled, err := registry.SetAppStatus(ctx, app.AppID, "disabled")
	if err != nil || disabled.Status != "disabled" {
		t.Fatalf("SetAppStatus(disabled) = %+v, %v", disabled, err)
	}
	if _, err := registry.AuthenticateAPIKey(ctx, key); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("disabled app authenticated: %v", err)
	}
	active, err := registry.SetAppStatus(ctx, app.AppID, "active")
	if err != nil || active.Status != "active" {
		t.Fatalf("SetAppStatus(active) = %+v, %v", active, err)
	}
	if _, err := registry.AuthenticateAPIKey(ctx, key); err != nil {
		t.Fatalf("re-enabled app authentication = %v", err)
	}

	runs := runstore.New(pool)
	if _, err := runs.CreateRun(ctx, runstore.Run{
		RunID: "run-" + id.New(), AppID: app.AppID, TenantID: app.TenantID, RuntimeName: "echo1",
	}); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if err := registry.DeleteApp(ctx, app.AppID); !errors.Is(err, ErrAppHasRuns) {
		t.Fatalf("DeleteApp(with runs) error = %v", err)
	}

	empty, _, _, err := registry.RegisterApp(ctx, "empty-app", false)
	if err != nil {
		t.Fatalf("RegisterApp(empty) error = %v", err)
	}
	if err := registry.DeleteApp(ctx, empty.AppID); err != nil {
		t.Fatalf("DeleteApp(empty) error = %v", err)
	}
	if _, err := registry.GetApp(ctx, empty.AppID); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("deleted app lookup error = %v", err)
	}
	if err := registry.DeleteApp(ctx, empty.AppID); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("missing app delete error = %v", err)
	}
}

func TestRegisterAppInTenantScopesNames(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()

	first, firstKey, firstCreated, err := registry.RegisterAppInTenant(ctx, "tenant-a", "same-name", false)
	if err != nil {
		t.Fatalf("RegisterAppInTenant(tenant-a) error = %v", err)
	}
	if !firstCreated || firstKey == "" || first.TenantID != "tenant-a" {
		t.Fatalf("first = %+v key=%q created=%v", first, firstKey, firstCreated)
	}

	second, secondKey, secondCreated, err := registry.RegisterAppInTenant(ctx, "tenant-b", "same-name", false)
	if err != nil {
		t.Fatalf("RegisterAppInTenant(tenant-b) error = %v", err)
	}
	if !secondCreated || secondKey == "" || second.TenantID != "tenant-b" {
		t.Fatalf("second = %+v key=%q created=%v", second, secondKey, secondCreated)
	}
	if first.AppID == second.AppID {
		t.Fatal("tenant-scoped duplicate names returned the same App")
	}

	byName, err := registry.GetAppByNameInTenant(ctx, "tenant-a", "same-name")
	if err != nil || byName.AppID != first.AppID {
		t.Fatalf("GetAppByNameInTenant() = %+v, %v", byName, err)
	}
}
