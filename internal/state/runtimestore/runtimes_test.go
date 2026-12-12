// Levier — internal/state/runtimestore
//
// Canonical Runtime identity tests.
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

func TestObservedAndAdoptRuntime(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	observed, err := store.EnsureObservedRuntime(ctx, "Echo1")
	if err != nil {
		t.Fatalf("EnsureObservedRuntime() error = %v", err)
	}
	if observed.RuntimeName != "echo1" || observed.Editable ||
		observed.SourceKind != SourceExternal || observed.WorkspaceKind != WorkspaceRunnerPath {
		t.Fatalf("observed = %+v", observed)
	}
	again, err := store.EnsureObservedRuntime(ctx, "echo1")
	if err != nil || again.CreatedAt != observed.CreatedAt {
		t.Fatalf("second EnsureObservedRuntime() = %+v, %v", again, err)
	}
	adopted, err := store.AdoptRuntime(ctx, AdoptRuntimeInput{
		Name: "echo1", DisplayName: "Echo", Description: "adopted",
	})
	if err != nil {
		t.Fatalf("AdoptRuntime() error = %v", err)
	}
	if !adopted.Editable || adopted.WorkspaceKind != WorkspaceManagedRoot ||
		adopted.WorkspaceStatus != "ready" || adopted.DisplayName != "Echo" {
		t.Fatalf("adopted = %+v", adopted)
	}
	if _, err := store.AdoptRuntime(ctx, AdoptRuntimeInput{Name: "missing"}); !errors.Is(err, ErrRuntimeNotFound) {
		t.Fatalf("adopt missing error = %v", err)
	}
}

func TestContainerStateLifecycle(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	if _, err := store.CreateRuntime(ctx, CreateRuntimeInput{Name: "demo"}); err != nil {
		t.Fatalf("CreateRuntime() error = %v", err)
	}
	if err := store.SetContainerState(ctx, ContainerState{
		RuntimeName: "demo", Role: "runtime", DesiredState: "running",
		ContainerID: "container-1", RevisionID: "rev-1", ActualState: "running",
	}); err != nil {
		t.Fatalf("SetContainerState() error = %v", err)
	}
	if err := store.SetContainerState(ctx, ContainerState{
		RuntimeName: "demo", Role: "workspace", DesiredState: "stopped", ActualState: "stopped",
	}); err != nil {
		t.Fatalf("SetContainerState(workspace) error = %v", err)
	}
	states, err := store.ListContainerStates(ctx)
	if err != nil || len(states) != 2 {
		t.Fatalf("ListContainerStates() = %+v, %v", states, err)
	}
	if states[0].RuntimeName != "demo" || states[0].Role != "runtime" || states[0].DesiredState != "running" {
		t.Fatalf("states = %+v", states)
	}
	if err := store.SetContainerState(ctx, ContainerState{
		RuntimeName: "demo", Role: "runtime", DesiredState: "stopped", ActualState: "stopped",
	}); err != nil {
		t.Fatalf("update state error = %v", err)
	}
	states, _ = store.ListContainerStates(ctx)
	if states[0].DesiredState != "stopped" || states[0].ContainerID != "" {
		t.Fatalf("updated state = %+v", states[0])
	}
	if err := store.DeleteContainerState(ctx, "demo", "workspace"); err != nil {
		t.Fatalf("DeleteContainerState() error = %v", err)
	}
	states, _ = store.ListContainerStates(ctx)
	if len(states) != 1 {
		t.Fatalf("states after delete = %+v", states)
	}
	if err := store.DeleteRuntime(ctx, "demo"); err != nil {
		t.Fatalf("DeleteRuntime() error = %v", err)
	}
	states, _ = store.ListContainerStates(ctx)
	if len(states) != 0 {
		t.Fatalf("states after runtime delete = %+v", states)
	}
}

func TestRuntimeIdentityLifecycle(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	runtime, err := store.CreateRuntime(ctx, CreateRuntimeInput{
		Name:        "Demo",
		Description: "canonical identity",
	})
	if err != nil {
		t.Fatalf("CreateRuntime() error = %v", err)
	}
	if runtime.RuntimeName != "demo" || runtime.SourceKind != SourceManaged ||
		runtime.ExecutionKind != ExecutionRunner || !runtime.Editable ||
		runtime.WorkspaceKind != WorkspaceManagedRoot || runtime.WorkspaceStatus != "ready" {
		t.Fatalf("runtime = %+v", runtime)
	}
	if _, err := store.CreateRuntime(ctx, CreateRuntimeInput{Name: "demo"}); !errors.Is(err, ErrRuntimeExists) {
		t.Fatalf("duplicate error = %v", err)
	}
	if _, err := store.CreateRuntime(ctx, CreateRuntimeInput{Name: "DEMO"}); !errors.Is(err, ErrRuntimeExists) {
		t.Fatalf("case duplicate error = %v", err)
	}
	if _, err := store.CreateRuntime(ctx, CreateRuntimeInput{Name: "bad name"}); !errors.Is(err, ErrInvalidRuntime) {
		t.Fatalf("invalid name error = %v", err)
	}
	if _, err := store.CreateRuntime(ctx, CreateRuntimeInput{Name: "bad-entry", Entrypoint: "../escape"}); !errors.Is(err, ErrInvalidRuntime) {
		t.Fatalf("invalid entrypoint error = %v", err)
	}

	found, err := store.GetRuntime(ctx, "DEMO")
	if err != nil || found.RuntimeName != "demo" {
		t.Fatalf("GetRuntime() = %+v, %v", found, err)
	}
	list, err := store.ListRuntimes(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListRuntimes() = %+v, %v", list, err)
	}
	if err := store.SetActiveRevision(ctx, "demo", "rev_initial"); err != nil {
		t.Fatalf("SetActiveRevision() error = %v", err)
	}
	found, err = store.GetRuntime(ctx, "demo")
	if err != nil || found.ActiveRevisionID != "rev_initial" {
		t.Fatalf("active revision = %+v, %v", found, err)
	}

	ensured, err := store.EnsureRuntime(ctx, CreateRuntimeInput{
		Name: "DEMO", DisplayName: "should not replace", SourceKind: SourceExternal,
	})
	if err != nil {
		t.Fatalf("EnsureRuntime() error = %v", err)
	}
	if ensured.DisplayName != "demo" || ensured.SourceKind != SourceManaged {
		t.Fatalf("EnsureRuntime() overwrote = %+v", ensured)
	}

	display := "Demo Runtime"
	description := "updated metadata"
	maxRuns := 3
	updated, err := store.UpdateRuntime(ctx, "DEMO", UpdateRuntimeInput{
		DisplayName:       &display,
		Description:       &description,
		MaxConcurrentRuns: &maxRuns,
		Labels:            map[string]string{"tier": "gold"},
	})
	if err != nil {
		t.Fatalf("UpdateRuntime() error = %v", err)
	}
	if updated.DisplayName != display || updated.Description != description ||
		updated.MaxConcurrentRuns != maxRuns || updated.Labels["tier"] != "gold" {
		t.Fatalf("updated runtime = %+v", updated)
	}
	if _, err := store.UpdateRuntime(ctx, "missing", UpdateRuntimeInput{}); !errors.Is(err, ErrRuntimeNotFound) {
		t.Fatalf("missing runtime update error = %v", err)
	}
	negative := -1
	if _, err := store.UpdateRuntime(ctx, "demo", UpdateRuntimeInput{MaxConcurrentRuns: &negative}); !errors.Is(err, ErrInvalidRuntime) {
		t.Fatalf("negative max runs error = %v", err)
	}

	if err := store.DeleteRuntime(ctx, "DEMO"); err != nil {
		t.Fatalf("DeleteRuntime() error = %v", err)
	}
	if _, err := store.GetRuntime(ctx, "demo"); !errors.Is(err, ErrRuntimeNotFound) {
		t.Fatalf("deleted runtime error = %v", err)
	}
}
