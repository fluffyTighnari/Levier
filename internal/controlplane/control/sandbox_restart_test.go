// Levier — internal/controlplane/control
//
// Restart recovery: a fresh control plane adopts containers by label instead of
// launching a duplicate for a run the same engine already serves.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"
	"testing"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

// A control plane that restarts after launching a container but before its
// daemon completes Hello must not launch a second one. The engine's labels are
// the durable record, so the restarted launcher adopts the existing container;
// the reaper still reclaims it once the run no longer needs it.
func TestSandboxLauncherAdoptsContainerAcrossRestart(t *testing.T) {
	ctx := context.Background()
	provider := newAcceptanceProvider()
	run := newSandboxRun("run-1", capability.Sandbox)
	request := sandboxPlacementRequest()

	previous := newRestartLauncher(t, provider)
	if err := previous.EnsureDispatch(ctx, run, request); err != nil {
		t.Fatalf("previous EnsureDispatch() error = %v", err)
	}
	if provider.launchCount() != 1 {
		t.Fatalf("launches = %d after the first launch, want one", provider.launchCount())
	}
	containerID := provider.containerID(1)

	// The new process has no in-memory launch record or token; only the
	// container and its labels survived.
	restarted := newRestartLauncher(t, provider)
	if err := restarted.EnsureDispatch(ctx, run, request); err != nil {
		t.Fatalf("restarted EnsureDispatch() error = %v", err)
	}
	if provider.launchCount() != 1 {
		t.Fatalf("launches = %d after restart, want the existing container adopted", provider.launchCount())
	}
	// Repeated misses while the adopted container boots still do not duplicate.
	if err := restarted.EnsureDispatch(ctx, run, request); err != nil {
		t.Fatalf("second restarted EnsureDispatch() error = %v", err)
	}
	if provider.launchCount() != 1 {
		t.Fatalf("launches = %d after repeated misses, want one", provider.launchCount())
	}
	if _, err := provider.Inspect(ctx, containerID); err != nil {
		t.Fatalf("adopted container %s is gone: %v", containerID, err)
	}

	// The reaper is the final fallback: once the run is terminal the adopted
	// container is removed even though this process never launched it.
	terminal := func(context.Context, string) (sandbox.RunState, error) {
		return sandbox.RunState{Found: true, Terminal: true}, nil
	}
	reaper := newAcceptanceReaper(t, provider, terminal, nil)
	result, err := reaper.Reap(ctx)
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Stopped != 1 || result.Terminal != 1 {
		t.Fatalf("Reap() = %+v, want the adopted container reclaimed", result)
	}
	if _, err := provider.Inspect(ctx, containerID); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("container %s survived the reap: %v", containerID, err)
	}
}

// A leftover container that stopped while the control plane was down cannot
// serve the run. It is removed and exactly one replacement is launched instead
// of reusing a dead instance.
func TestSandboxLauncherReplacesStoppedContainerAfterRestart(t *testing.T) {
	ctx := context.Background()
	provider := newAcceptanceProvider()
	run := newSandboxRun("run-1", capability.Sandbox)
	request := sandboxPlacementRequest()

	previous := newRestartLauncher(t, provider)
	if err := previous.EnsureDispatch(ctx, run, request); err != nil {
		t.Fatalf("previous EnsureDispatch() error = %v", err)
	}
	stoppedID := provider.containerID(1)
	provider.mu.Lock()
	provider.status[stoppedID] = sandbox.StatusStopped
	provider.mu.Unlock()

	restarted := newRestartLauncher(t, provider)
	if err := restarted.EnsureDispatch(ctx, run, request); err != nil {
		t.Fatalf("restarted EnsureDispatch() error = %v", err)
	}
	if provider.launchCount() != 2 {
		t.Fatalf("launches = %d, want one replacement for the stopped container", provider.launchCount())
	}
	if _, err := provider.Inspect(ctx, stoppedID); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("stopped container %s was not removed: %v", stoppedID, err)
	}
	if _, err := provider.Inspect(ctx, provider.containerID(2)); err != nil {
		t.Fatalf("replacement container is not running: %v", err)
	}
}

// When the engine cannot list managed containers the launcher cannot prove no
// duplicate exists, so it reports the error and defers instead of guessing.
func TestSandboxLauncherReportsListFailureAfterRestart(t *testing.T) {
	provider := &failingListerProvider{
		acceptanceProvider: newAcceptanceProvider(),
		listErr:            errors.New("engine unavailable"),
	}
	launcher := newRestartLauncher(t, provider.acceptanceProvider)
	launcher.lister = provider

	run := newSandboxRun("run-1", capability.Sandbox)
	if err := launcher.EnsureDispatch(context.Background(), run, sandboxPlacementRequest()); err == nil {
		t.Fatal("EnsureDispatch() error = nil, want the listing failure")
	}
	if provider.launchCount() != 0 {
		t.Fatalf("launches = %d after a listing failure, want zero", provider.launchCount())
	}
}

// failingListerProvider is an engine whose managed-container listing fails while
// launch/inspect/stop still work.
type failingListerProvider struct {
	*acceptanceProvider
	listErr error
}

func (p *failingListerProvider) ListManaged(context.Context) ([]sandbox.ManagedContainer, error) {
	return nil, p.listErr
}

func newRestartLauncher(t *testing.T, provider *acceptanceProvider) *SandboxLauncher {
	t.Helper()
	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider: provider,
		Tokens:   newFakeTokenRegistrar(),
		Image:    "levier-react:test",
		NewToken: func() (string, error) { return "token-1", nil },
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}
	return launcher
}
