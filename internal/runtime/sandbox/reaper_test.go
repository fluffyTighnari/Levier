// Levier — internal/runtime/sandbox
//
// Reaper tests: terminal reclamation, label/age orphan sweeps, and error paths.
//
// Copyright 2026 The Levier Authors.
package sandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

type fakeLister struct {
	containers []sandbox.ManagedContainer
	err        error
}

func (f *fakeLister) ListManaged(context.Context) ([]sandbox.ManagedContainer, error) {
	if f.err != nil {
		return nil, f.err
	}
	return append([]sandbox.ManagedContainer(nil), f.containers...), nil
}

type fakeStopper struct {
	stopped []string
	err     error
}

func (f *fakeStopper) Stop(_ context.Context, id string) error {
	if f.err != nil {
		return f.err
	}
	f.stopped = append(f.stopped, id)
	return nil
}

func managedContainer(id, runID string, created time.Time) sandbox.ManagedContainer {
	return sandbox.ManagedContainer{
		ID:        id,
		RunID:     runID,
		Labels:    map[string]string{sandbox.LabelManaged: sandbox.ManagedSandbox, sandbox.LabelRun: runID},
		Status:    sandbox.StatusRunning,
		CreatedAt: created,
	}
}

func newReaper(t *testing.T, lister sandbox.ContainerLister, stopper sandbox.ContainerStopper, lookup sandbox.RunLookup, now time.Time, maxAge time.Duration) *sandbox.Reaper {
	t.Helper()
	reaper, err := sandbox.NewReaper(sandbox.ReaperConfig{
		Containers: lister,
		Stopper:    stopper,
		RunLookup:  lookup,
		OrphanAge:  30 * time.Minute,
		MaxAge:     maxAge,
		Now:        func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewReaper() error = %v", err)
	}
	return reaper
}

func TestReaperReclaimsTerminalRunContainers(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		managedContainer("cid-terminal", "run-done", now.Add(-time.Minute)),
		managedContainer("cid-active", "run-live", now.Add(-time.Minute)),
	}}
	stopper := &fakeStopper{}
	lookup := func(_ context.Context, runID string) (sandbox.RunState, error) {
		if runID == "run-done" {
			return sandbox.RunState{Found: true, Terminal: true}, nil
		}
		return sandbox.RunState{Found: true, Terminal: false}, nil
	}

	result, err := newReaper(t, lister, stopper, lookup, now, 0).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Scanned != 2 || result.Stopped != 1 || result.Terminal != 1 || result.Orphans != 0 {
		t.Fatalf("Reap() = %+v, want one terminal reclaim", result)
	}
	if len(stopper.stopped) != 1 || stopper.stopped[0] != "cid-terminal" {
		t.Fatalf("stopped = %v, want [cid-terminal]", stopper.stopped)
	}
}

func TestReaperSweepsOrphansByLabelAndAge(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	fresh := now.Add(-time.Minute)

	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		// Run row vanished and the container is old: orphan.
		managedContainer("cid-gone-old", "run-gone", old),
		// Run row vanished but the container is new: grace it.
		managedContainer("cid-gone-fresh", "run-gone-fresh", fresh),
		// No run label at all, old: orphan.
		{ID: "cid-unlabelled", Labels: map[string]string{sandbox.LabelManaged: sandbox.ManagedSandbox}, Status: sandbox.StatusRunning, CreatedAt: old},
		// Active run, fresh: keep.
		managedContainer("cid-live", "run-live", fresh),
		// Active run but the container already exited and is old: leak.
		{ID: "cid-exited", RunID: "run-live", Labels: map[string]string{sandbox.LabelManaged: sandbox.ManagedSandbox, sandbox.LabelRun: "run-live"}, Status: sandbox.StatusStopped, CreatedAt: old},
	}}
	stopper := &fakeStopper{}
	lookup := func(_ context.Context, runID string) (sandbox.RunState, error) {
		if runID == "run-live" {
			return sandbox.RunState{Found: true}, nil
		}
		return sandbox.RunState{Found: false}, nil
	}

	result, err := newReaper(t, lister, stopper, lookup, now, 0).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Orphans != 3 || result.Terminal != 0 || result.Stopped != 3 {
		t.Fatalf("Reap() = %+v, want three orphan reclaims", result)
	}
	want := map[string]bool{"cid-gone-old": true, "cid-unlabelled": true, "cid-exited": true}
	if len(stopper.stopped) != len(want) {
		t.Fatalf("stopped = %v, want %v", stopper.stopped, want)
	}
	for _, id := range stopper.stopped {
		if !want[id] {
			t.Fatalf("stopped = %v, unexpected %q", stopper.stopped, id)
		}
	}
}

func TestReaperHardCapReclaimsActiveContainer(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		managedContainer("cid-old", "run-live", now.Add(-48*time.Hour)),
	}}
	stopper := &fakeStopper{}
	lookup := func(context.Context, string) (sandbox.RunState, error) {
		return sandbox.RunState{Found: true, Terminal: false}, nil
	}

	result, err := newReaper(t, lister, stopper, lookup, now, 24*time.Hour).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Orphans != 1 || len(stopper.stopped) != 1 {
		t.Fatalf("Reap() = %+v, stopped = %v, want the max-age container reclaimed", result, stopper.stopped)
	}
}

func TestReaperContinuesPastLookupErrors(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		managedContainer("cid-flaky", "run-flaky", now.Add(-time.Minute)),
		managedContainer("cid-done", "run-done", now.Add(-time.Minute)),
	}}
	stopper := &fakeStopper{}
	lookup := func(_ context.Context, runID string) (sandbox.RunState, error) {
		if runID == "run-flaky" {
			return sandbox.RunState{}, errors.New("database unavailable")
		}
		return sandbox.RunState{Found: true, Terminal: true}, nil
	}

	result, err := newReaper(t, lister, stopper, lookup, now, 0).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Errors != 1 || result.Terminal != 1 || len(stopper.stopped) != 1 || stopper.stopped[0] != "cid-done" {
		t.Fatalf("Reap() = %+v, stopped = %v, want the healthy container reclaimed", result, stopper.stopped)
	}
}

func TestReaperIgnoresContainersItDoesNotOwn(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		{ID: "cid-someone-else", Labels: map[string]string{sandbox.LabelManaged: "other"}, Status: sandbox.StatusStopped, CreatedAt: now.Add(-48 * time.Hour)},
	}}
	stopper := &fakeStopper{}

	result, err := newReaper(t, lister, stopper, nil, now, time.Hour).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Stopped != 0 || len(stopper.stopped) != 0 {
		t.Fatalf("Reap() = %+v, stopped = %v, want foreign containers untouched", result, stopper.stopped)
	}
}

func TestReaperReturnsListingFailure(t *testing.T) {
	lister := &fakeLister{err: errors.New("engine down")}
	reaper := newReaper(t, lister, &fakeStopper{}, nil, time.Now(), 0)
	if _, err := reaper.Reap(context.Background()); err == nil {
		t.Fatal("Reap() error = nil, want the listing failure")
	}
}

func TestReaperCountsRemovalFailures(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lister := &fakeLister{containers: []sandbox.ManagedContainer{
		managedContainer("cid-done", "run-done", now.Add(-time.Minute)),
	}}
	stopper := &fakeStopper{err: errors.New("remove failed")}
	lookup := func(context.Context, string) (sandbox.RunState, error) {
		return sandbox.RunState{Found: true, Terminal: true}, nil
	}

	result, err := newReaper(t, lister, stopper, lookup, now, 0).Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v, want per-container failures counted, not fatal", err)
	}
	if result.Errors != 1 || result.Stopped != 0 {
		t.Fatalf("Reap() = %+v, want one failed removal", result)
	}
}
