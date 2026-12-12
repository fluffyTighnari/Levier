// Levier — internal/state/register
//
// App/Runtime pair tests.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"errors"
	"testing"
)

func TestAppRuntimePairs(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()
	app, _, _, err := registry.RegisterApp(ctx, "paired-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	pair, err := registry.UpsertAppRuntimePair(ctx, app.AppID, " echo1 ", 2)
	if err != nil {
		t.Fatalf("UpsertAppRuntimePair() error = %v", err)
	}
	if pair.RuntimeName != "echo1" || pair.AppName != "paired-app" || pair.Weight != 2 || !pair.Enabled {
		t.Fatalf("pair = %+v", pair)
	}
	updated, err := registry.UpsertAppRuntimePair(ctx, app.AppID, "echo1", 5)
	if err != nil || updated.PairID != pair.PairID || updated.Weight != 5 {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	weight := 9
	disabled := false
	updated, err = registry.UpdateAppRuntimePair(ctx, pair.PairID, &weight, &disabled)
	if err != nil || updated.Weight != 9 || updated.Enabled {
		t.Fatalf("UpdateAppRuntimePair() = %+v, %v", updated, err)
	}
	enabled := true
	updated, err = registry.UpdateAppRuntimePair(ctx, pair.PairID, nil, &enabled)
	if err != nil || updated.Weight != 9 || !updated.Enabled {
		t.Fatalf("UpdateAppRuntimePair(enable) = %+v, %v", updated, err)
	}
	if _, err := registry.UpdateAppRuntimePair(ctx, "missing", &weight, nil); !errors.Is(err, ErrAppRuntimePairNotFound) {
		t.Fatalf("missing pair update error = %v", err)
	}
	second, err := registry.UpsertAppRuntimePair(ctx, app.AppID, "react1", 1)
	if err != nil {
		t.Fatalf("UpsertAppRuntimePair(second) error = %v", err)
	}
	pairs, err := registry.ListAppRuntimePairs(ctx, app.AppID)
	if err != nil || len(pairs) != 2 {
		t.Fatalf("ListAppRuntimePairs() = %+v, %v", pairs, err)
	}
	all, err := registry.ListAppRuntimePairs(ctx, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("ListAppRuntimePairs(all) = %+v, %v", all, err)
	}
	got, err := registry.GetAppRuntimePair(ctx, second.PairID)
	if err != nil || got.RuntimeName != "react1" {
		t.Fatalf("GetAppRuntimePair() = %+v, %v", got, err)
	}
	if err := registry.DeleteAppRuntimePair(ctx, pair.PairID); err != nil {
		t.Fatalf("DeleteAppRuntimePair() error = %v", err)
	}
	if _, err := registry.GetAppRuntimePair(ctx, pair.PairID); !errors.Is(err, ErrAppRuntimePairNotFound) {
		t.Fatalf("deleted pair error = %v", err)
	}
	if err := registry.DeleteAppRuntimePair(ctx, "missing"); !errors.Is(err, ErrAppRuntimePairNotFound) {
		t.Fatalf("missing pair error = %v", err)
	}
}
