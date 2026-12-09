// Levier - sandbox runtime assembly for `levier serve`.
//
// Copyright 2026 The Levier Authors.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/controlplane/control"
	"github.com/fluffyTighnari/levier/internal/platform/config"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// sandboxRuntime is the production wiring for sandbox runs.
//
// It is non-nil even when sandbox is disabled: a deployment without a provider
// still needs a hook that rejects sandbox runs explicitly instead of leaving
// them queued forever.
type sandboxRuntime struct {
	EnsureDispatch func(ctx context.Context, run runstore.Run, request control.PlacementRequest) error
	Reaper         *sandbox.Reaper
}

// buildSandboxRuntime wires the Docker provider, launch-on-miss hook, and
// container reaper from configuration. A caller may inject a provider for tests;
// nil creates the real Docker client.
func buildSandboxRuntime(
	cfg config.SandboxConfig,
	tokens control.DaemonTokenRegistrar,
	runs control.RunGetter,
	provider ports.SandboxProvider,
	logger *slog.Logger,
) (*sandboxRuntime, error) {
	if !cfg.Enabled {
		return &sandboxRuntime{EnsureDispatch: sandboxNotConfigured}, nil
	}
	if tokens == nil {
		return nil, errors.New("sandbox: daemon token registrar is required when sandbox is enabled")
	}
	if runs == nil {
		return nil, errors.New("sandbox: run lookup is required when sandbox is enabled")
	}
	if provider == nil {
		docker, err := sandbox.NewDockerProvider(sandbox.DockerConfig{
			Host:       cfg.DockerHost,
			APIVersion: cfg.DockerAPIVersion,
		})
		if err != nil {
			return nil, fmt.Errorf("sandbox: create docker provider: %w", err)
		}
		provider = docker
	}

	launcher, err := control.NewSandboxLauncher(control.SandboxLaunchOptions{
		Provider:    provider,
		Tokens:      tokens,
		Image:       cfg.Image,
		GatewayAddr: cfg.GatewayAddr,
		Resources: sandbox.Resources{
			MemoryBytes: cfg.MemoryBytes,
			NanoCPUs:    cfg.NanoCPUs,
			PIDsLimit:   cfg.PIDsLimit,
		},
		Isolation: sandbox.Isolation{
			Network: sandbox.NetworkPolicy{Mode: cfg.Network},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("sandbox: create launcher: %w", err)
	}

	lister, ok := provider.(sandbox.ContainerLister)
	if !ok {
		return nil, errors.New("sandbox: provider cannot list managed containers")
	}
	reaper, err := sandbox.NewReaper(sandbox.ReaperConfig{
		Containers: lister,
		Stopper:    provider,
		RunLookup:  control.SandboxRunLookup(runs),
		OrphanAge:  cfg.OrphanAge.Std(),
		MaxAge:     cfg.MaxAge.Std(),
	})
	if err != nil {
		return nil, fmt.Errorf("sandbox: create reaper: %w", err)
	}

	if logger != nil {
		logger.Info("sandbox runtime enabled",
			"image", cfg.Image,
			"gateway_addr", cfg.GatewayAddr,
			"network", cfg.Network,
			"orphan_age", cfg.OrphanAge.Std(),
			"max_age", cfg.MaxAge.Std(),
		)
	}
	return &sandboxRuntime{EnsureDispatch: launcher.EnsureDispatch, Reaper: reaper}, nil
}

// sandboxNotConfigured rejects a sandbox run when the deployment has no sandbox
// provider. Non-sandbox runs are untouched.
func sandboxNotConfigured(
	_ context.Context,
	_ runstore.Run,
	request control.PlacementRequest,
) error {
	if !slices.Contains(request.RequiredCapabilities, capability.Sandbox) {
		return nil
	}
	return control.ErrSandboxNotConfigured
}

// startSandboxReaper sweeps managed containers on a ticker until shutdown.
func startSandboxReaper(
	ctx context.Context,
	reaper *sandbox.Reaper,
	interval time.Duration,
	logger *slog.Logger,
) {
	if reaper == nil {
		return
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			reapCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			result, err := reaper.Reap(reapCtx)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					logger.Warn("sandbox reaper failed", "err", err)
				}
				continue
			}
			if result.Stopped == 0 && result.Errors == 0 {
				continue
			}
			logger.Info("sandbox reaper reclaimed containers",
				"scanned", result.Scanned,
				"stopped", result.Stopped,
				"terminal", result.Terminal,
				"orphans", result.Orphans,
				"errors", result.Errors,
			)
		}
	}()
}
