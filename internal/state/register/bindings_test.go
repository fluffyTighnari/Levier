// Levier — internal/state/register
//
// Default-Runtime binding tests.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"errors"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

func TestAppBinding(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()
	app, _, _, err := registry.RegisterApp(ctx, "bound-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}

	if _, err := registry.GetAppBinding(ctx, app.AppID); !errors.Is(err, ErrAppBindingNotFound) {
		t.Fatalf("GetAppBinding() error = %v, want ErrAppBindingNotFound", err)
	}

	binding, err := registry.UpsertAppBinding(ctx, app.AppID, " echo1 ", "203.0.113.5", "alice")
	if err != nil {
		t.Fatalf("UpsertAppBinding() error = %v", err)
	}
	if binding.RuntimeName != "echo1" || binding.AppName != "bound-app" || binding.TenantID != runstore.DefaultTenantID {
		t.Fatalf("binding = %+v", binding)
	}
	if binding.UpdatedByIP != "203.0.113.5" || binding.UpdatedByNickname != "alice" {
		t.Fatalf("actor = %+v", binding)
	}

	updated, err := registry.UpsertAppBinding(ctx, app.AppID, "react1", "", "")
	if err != nil {
		t.Fatalf("update binding: %v", err)
	}
	if updated.RuntimeName != "react1" {
		t.Fatalf("updated runtime = %q", updated.RuntimeName)
	}

	bindings, err := registry.ListAppBindings(ctx, runstore.DefaultTenantID)
	if err != nil {
		t.Fatalf("ListAppBindings() error = %v", err)
	}
	if len(bindings) != 1 || bindings[0].AppID != app.AppID {
		t.Fatalf("bindings = %+v", bindings)
	}
	other, err := registry.ListAppBindings(ctx, "other-tenant")
	if err != nil {
		t.Fatalf("ListAppBindings(other) error = %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("other tenant bindings = %+v", other)
	}

	if _, err := registry.UpsertAppBinding(ctx, "missing-app", "echo1", "", ""); !errors.Is(err, runstore.ErrAppNotFound) {
		t.Fatalf("missing app error = %v", err)
	}
	if err := registry.DeleteAppBinding(ctx, app.AppID); err != nil {
		t.Fatalf("DeleteAppBinding() error = %v", err)
	}
	if _, err := registry.GetAppBinding(ctx, app.AppID); !errors.Is(err, ErrAppBindingNotFound) {
		t.Fatalf("GetAppBinding() after delete = %v", err)
	}
	if err := registry.DeleteAppBinding(ctx, app.AppID); !errors.Is(err, ErrAppBindingNotFound) {
		t.Fatalf("DeleteAppBinding() twice = %v", err)
	}
}
