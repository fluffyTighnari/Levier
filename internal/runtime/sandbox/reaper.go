// Levier — internal/runtime/sandbox
//
// Reclaim sandbox containers whose run reached a terminal state and sweep
// orphaned containers by label and age.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"fmt"
	"time"
)

// DefaultOrphanAge is how long a managed container may linger without a run
// that still needs it before the reaper removes it.
const DefaultOrphanAge = 30 * time.Minute

// ManagedContainer is one sandbox container as the container engine reports it.
//
// The reaper works from labels, not from in-memory bookkeeping, so a control
// plane that was just restarted can still find every container it ever created.
type ManagedContainer struct {
	ID        string
	RunID     string
	Labels    map[string]string
	Status    Status
	CreatedAt time.Time
}

// Running reports whether the container is alive.
func (c ManagedContainer) Running() bool { return c.Status == StatusRunning }

// ContainerLister lists every managed sandbox container the engine holds.
type ContainerLister interface {
	ListManaged(ctx context.Context) ([]ManagedContainer, error)
}

// ContainerStopper force-removes one container. A missing container is not an
// error, so a sweep may retry safely.
type ContainerStopper interface {
	Stop(ctx context.Context, id string) error
}

// RunState is what the reaper needs to know about the run that owns a
// container. It deliberately avoids importing the run store so the sandbox
// package stays a runtime concern.
type RunState struct {
	// Found reports whether the run row still exists.
	Found bool
	// Terminal reports whether the run reached a final state, so its container
	// can never be used again.
	Terminal bool
}

// RunLookup resolves the state of the run labelled on a container. A missing
// run is not an error: it is reported as RunState{Found: false}.
type RunLookup func(ctx context.Context, runID string) (RunState, error)

// ReaperConfig wires a replayable sweep.
type ReaperConfig struct {
	// Containers lists containers by the levier.managed label.
	Containers ContainerLister
	// Stopper removes one container.
	Stopper ContainerStopper
	// RunLookup reports whether a container's run still needs the container.
	// Optional: when nil, only age bounds the container.
	RunLookup RunLookup
	// OrphanAge is how long a container without a live run may linger. Zero
	// uses DefaultOrphanAge.
	OrphanAge time.Duration
	// MaxAge is an absolute upper bound for any managed container. Zero
	// disables it. It is the last line of defence when run state is lost.
	MaxAge time.Duration
	// Now overrides the clock in tests. Nil uses time.Now.
	Now func() time.Time
}

// Reaper reconciles the engine's managed containers with run state.
//
// It is what makes a sandbox disposable: a terminal or vanished run's container
// is removed instead of surviving until someone notices it.
type Reaper struct {
	containers ContainerLister
	stopper    ContainerStopper
	lookup     RunLookup
	orphanAge  time.Duration
	maxAge     time.Duration
	now        func() time.Time
}

// NewReaper validates the required ports and applies defaults.
func NewReaper(cfg ReaperConfig) (*Reaper, error) {
	if cfg.Containers == nil {
		return nil, fmt.Errorf("sandbox reaper: container lister is required")
	}
	if cfg.Stopper == nil {
		return nil, fmt.Errorf("sandbox reaper: container stopper is required")
	}
	orphanAge := cfg.OrphanAge
	if orphanAge <= 0 {
		orphanAge = DefaultOrphanAge
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Reaper{
		containers: cfg.Containers,
		stopper:    cfg.Stopper,
		lookup:     cfg.RunLookup,
		orphanAge:  orphanAge,
		maxAge:     cfg.MaxAge,
		now:        now,
	}, nil
}

// ReapResult reports one sweep.
type ReapResult struct {
	// Scanned is how many managed containers the engine returned.
	Scanned int
	// Stopped is how many containers were removed.
	Stopped int
	// Terminal is how many were removed because their run was final.
	Terminal int
	// Orphans is how many were removed because they aged out.
	Orphans int
	// Errors counts per-container lookups or removals that failed. One bad
	// container does not abort the rest of the sweep.
	Errors int
}

type reclaimReason int

const (
	reclaimNone reclaimReason = iota
	reclaimTerminal
	reclaimOrphan
)

// Reap lists managed containers once and removes the reclaimable ones.
//
// A listing failure is returned because the sweep could not see the world. A
// single lookup or removal failure is counted in Errors and the sweep continues.
func (r *Reaper) Reap(ctx context.Context) (ReapResult, error) {
	containers, err := r.containers.ListManaged(ctx)
	if err != nil {
		return ReapResult{}, fmt.Errorf("sandbox reaper: list managed containers: %w", err)
	}
	now := r.now().UTC()
	result := ReapResult{Scanned: len(containers)}
	for _, container := range containers {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		reason, err := r.classify(ctx, container, now)
		if err != nil {
			result.Errors++
			continue
		}
		if reason == reclaimNone {
			continue
		}
		if err := r.stopper.Stop(ctx, container.ID); err != nil {
			result.Errors++
			continue
		}
		result.Stopped++
		switch reason {
		case reclaimTerminal:
			result.Terminal++
		case reclaimOrphan:
			result.Orphans++
		}
	}
	return result, nil
}

// classify decides whether one container is reclaimable. An unknown or
// still-active run keeps the container until the age bounds trip.
func (r *Reaper) classify(ctx context.Context, container ManagedContainer, now time.Time) (reclaimReason, error) {
	// Defensive: a lister that returns unfiltered results must not make the
	// reaper kill a container it does not own.
	if container.Labels[LabelManaged] != ManagedSandbox {
		return reclaimNone, nil
	}

	age := time.Duration(0)
	if !container.CreatedAt.IsZero() {
		age = now.Sub(container.CreatedAt)
		if age < 0 {
			age = 0
		}
	}

	if r.lookup != nil && container.RunID != "" {
		state, err := r.lookup(ctx, container.RunID)
		if err != nil {
			return reclaimNone, err
		}
		if state.Found && state.Terminal {
			// The run will never touch this container again.
			return reclaimTerminal, nil
		}
		if !state.Found && age >= r.orphanAge {
			// The run row is gone; nothing can prove the container is still
			// wanted. Grace the age so a launch that races the run insert is
			// not killed.
			return reclaimOrphan, nil
		}
	}

	// A container with no run label can never be dispatched to; age it out.
	if container.RunID == "" {
		if age >= r.orphanAge {
			return reclaimOrphan, nil
		}
		return reclaimNone, nil
	}

	// An exited container whose run never reached terminal is a leak. The run
	// would need a fresh container to continue, so this one is safe to drop.
	if container.Status == StatusStopped && age >= r.orphanAge {
		return reclaimOrphan, nil
	}

	// Hard cap: even if run state claims the container is active, it cannot
	// live forever. This is what a restarted control plane relies on when it
	// has lost the in-memory credential and the run was requeued.
	if r.maxAge > 0 && age >= r.maxAge {
		return reclaimOrphan, nil
	}
	return reclaimNone, nil
}
