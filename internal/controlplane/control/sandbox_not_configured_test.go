// Levier - control
//
// A sandbox run in a deployment without sandbox support fails clearly instead of
// cycling until the workflow gives up.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

func TestSandboxNotConfiguredFailsTheRun(t *testing.T) {
	run := newRun()
	run.RequiredCaps = []string{capability.Sandbox}
	runs := &fakeRuns{run: run}
	hub := &fakeHub{} // no daemon, no sandbox provider
	ctrl := New(runs, hub, Config{
		AckTimeout: time.Second,
		EnsureDispatch: func(context.Context, runstore.Run, PlacementRequest) error {
			return ErrSandboxNotConfigured
		},
	})

	err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{})
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil after failing the run", err)
	}
	if isDispatchDeferred(err) {
		t.Fatal("a missing sandbox provider must not defer for an endless retry")
	}
	current, _ := runs.GetRun(context.Background(), "run-1")
	if current.Status != runstore.StatusFailed {
		t.Fatalf("run status = %q, want failed", current.Status)
	}
}
