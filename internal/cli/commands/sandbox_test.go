// Levier - sandbox wiring tests.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/controlplane/control"
	"github.com/fluffyTighnari/levier/internal/platform/config"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakeSandboxProvider struct {
	launched int
	stopped  []string
	lastSpec sandbox.Spec
}

func (p *fakeSandboxProvider) Launch(_ context.Context, spec sandbox.Spec) (string, error) {
	p.launched++
	p.lastSpec = spec
	return "container-1", nil
}

func (p *fakeSandboxProvider) Stop(_ context.Context, id string) error {
	p.stopped = append(p.stopped, id)
	return nil
}

func (p *fakeSandboxProvider) Inspect(_ context.Context, id string) (sandbox.Instance, error) {
	return sandbox.Instance{ID: id, Status: sandbox.StatusRunning}, nil
}

func (p *fakeSandboxProvider) ListManaged(_ context.Context) ([]sandbox.ManagedContainer, error) {
	return nil, nil
}

type fakeTokens struct {
	registered map[string]string
	revoked    []string
}

func (t *fakeTokens) RegisterDaemonToken(daemonID, token string) error {
	if t.registered == nil {
		t.registered = make(map[string]string)
	}
	t.registered[daemonID] = token
	return nil
}

func (t *fakeTokens) RevokeDaemonToken(daemonID string) {
	t.revoked = append(t.revoked, daemonID)
}

type fakeRunGetter struct{}

func (fakeRunGetter) GetRun(_ context.Context, runID string) (runstore.Run, error) {
	return runstore.Run{RunID: runID, Status: runstore.StatusRunning}, nil
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func sandboxPlacement() control.PlacementRequest {
	return control.PlacementRequest{RequiredCapabilities: []string{capability.Sandbox}}
}

func TestControlWiresEnsureDispatch(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		runtime, err := buildSandboxRuntime(config.SandboxConfig{Enabled: false}, nil, nil, nil, testLogger())
		if err != nil {
			t.Fatalf("buildSandboxRuntime: %v", err)
		}
		if runtime.EnsureDispatch == nil {
			t.Fatal("disabled sandbox must still wire a rejecting hook")
		}
		err = runtime.EnsureDispatch(context.Background(), runstore.Run{RunID: "run-1"}, sandboxPlacement())
		if !errors.Is(err, control.ErrSandboxNotConfigured) {
			t.Fatalf("EnsureDispatch error = %v, want ErrSandboxNotConfigured", err)
		}
		if err := runtime.EnsureDispatch(context.Background(), runstore.Run{RunID: "run-1"}, control.PlacementRequest{}); err != nil {
			t.Fatalf("EnsureDispatch without sandbox capability = %v, want nil", err)
		}
	})

	t.Run("enabled", func(t *testing.T) {
		provider := &fakeSandboxProvider{}
		tokens := &fakeTokens{}
		cfg := config.SandboxConfig{
			Enabled:      true,
			Image:        "levier/runtime:test",
			GatewayAddr:  "gateway:3522",
			Network:      config.DefaultSandboxNetwork,
			OrphanAge:    config.Duration(30 * time.Minute),
			ReapInterval: config.Duration(10 * time.Second),
		}
		runtime, err := buildSandboxRuntime(cfg, tokens, fakeRunGetter{}, provider, testLogger())
		if err != nil {
			t.Fatalf("buildSandboxRuntime: %v", err)
		}
		if runtime.EnsureDispatch == nil {
			t.Fatal("enabled sandbox must wire the launcher hook")
		}
		if runtime.Reaper == nil {
			t.Fatal("enabled sandbox must wire the reaper")
		}
		run := runstore.Run{RunID: "run-1", SessionID: "session-1"}
		if err := runtime.EnsureDispatch(context.Background(), run, sandboxPlacement()); err != nil {
			t.Fatalf("EnsureDispatch: %v", err)
		}
		if provider.launched != 1 {
			t.Fatalf("launched = %d, want 1", provider.launched)
		}
		if _, ok := tokens.registered["sandbox-run-1"]; !ok {
			t.Fatalf("registered tokens = %v, want sandbox-run-1", tokens.registered)
		}
		if got := provider.lastSpec.Isolation.Network.Mode; got != config.DefaultSandboxNetwork {
			t.Fatalf("launched network mode = %q, want %q", got, config.DefaultSandboxNetwork)
		}
		if got := provider.lastSpec.Env[sandbox.EnvSessionPath]; got != sandbox.SessionPath {
			t.Fatalf("launched %s = %q, want %q", sandbox.EnvSessionPath, got, sandbox.SessionPath)
		}
	})
}
