// Levier — internal/controlplane/control
//
// Adapt run state to the sandbox reaper's terminal-state lookup.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// RunGetter is the subset of the run store the sandbox reaper needs.
type RunGetter interface {
	GetRun(ctx context.Context, runID string) (runstore.Run, error)
}

// SandboxRunLookup reports whether a sandbox container's run still needs it.
//
// A run that no longer exists is not an error: it is exactly what makes the
// container an orphan. A store error is returned so the reaper leaves the
// container alone rather than killing one on a transient database failure.
func SandboxRunLookup(store RunGetter) sandbox.RunLookup {
	return func(ctx context.Context, runID string) (sandbox.RunState, error) {
		run, err := store.GetRun(ctx, runID)
		if errors.Is(err, runstore.ErrRunNotFound) {
			return sandbox.RunState{Found: false}, nil
		}
		if err != nil {
			return sandbox.RunState{}, err
		}
		return sandbox.RunState{
			Found:    true,
			Terminal: runstore.TerminalStatus(run.Status),
		}, nil
	}
}
