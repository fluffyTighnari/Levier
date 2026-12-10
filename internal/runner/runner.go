// Levier — runner reconciliation loop.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/version"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// Runner connects one approved host spec catalog to the control plane.
type Runner struct {
	cfg     Config
	client  *Client
	manager *Manager
	logger  *slog.Logger
}

// NewRunner validates the configuration and builds a runner.
func NewRunner(cfg Config, logger *slog.Logger) (*Runner, error) {
	if err := cfg.ResolveToken(); err != nil {
		return nil, err
	}
	client, err := NewClient(cfg.Server, cfg.Token)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		cfg:     cfg,
		client:  client,
		manager: NewManager(cfg.Specs, NewOSLauncher(), logger),
		logger:  logger,
	}, nil
}

// Run registers, heartbeats, reconciles desired state, and uploads logs.
func (r *Runner) Run(ctx context.Context) error {
	interval := r.cfg.Interval.Std()
	if interval <= 0 {
		interval = 2 * time.Second
	}
	registered := false
	for {
		if !registered {
			var err error
			interval, err = r.register(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				r.logger.Warn("runner registration failed", "err", err, "retry_in", interval)
				if !sleepContext(ctx, interval) {
					r.shutdown()
					return nil
				}
				continue
			}
			registered = true
			r.logger.Info("runner registered",
				"runner_id", r.cfg.RunnerID,
				"specs", len(r.cfg.Specs),
				"heartbeat_interval", interval)
		}

		if !sleepContext(ctx, interval) {
			r.shutdown()
			return nil
		}
		desired, err := r.heartbeat(ctx)
		if err != nil {
			if ctx.Err() != nil {
				r.shutdown()
				return nil
			}
			r.logger.Warn("runner heartbeat failed", "err", err)
			var apiErr *APIError
			if errors.As(err, &apiErr) && (apiErr.Status == 404 || apiErr.Code == "RUNNER_NOT_FOUND") {
				registered = false
			}
			continue
		}
		r.manager.Apply(desired)
		r.flushLogs(ctx)
	}
}

func (r *Runner) register(ctx context.Context) (time.Duration, error) {
	hostname, _ := os.Hostname()
	intervalMS, desired, err := r.client.Register(ctx, runnerstore.Registration{
		RunnerID: r.cfg.RunnerID,
		Version:  version.Version,
		Hostname: hostname,
		Capabilities: map[string]string{
			"os":   runtime.GOOS,
			"arch": runtime.GOARCH,
		},
		Specs: r.manager.SpecInfos(),
	})
	if err != nil {
		return 2 * time.Second, err
	}
	r.manager.Apply(desired)
	return time.Duration(intervalMS) * time.Millisecond, nil
}

func (r *Runner) heartbeat(ctx context.Context) ([]runnerstore.ManagedProcess, error) {
	return r.client.Heartbeat(ctx, r.cfg.RunnerID, runnerstore.Heartbeat{
		RunnerID:  r.cfg.RunnerID,
		Version:   version.Version,
		Processes: r.manager.Statuses(),
	})
}

func (r *Runner) flushLogs(ctx context.Context) {
	for {
		entries := r.manager.DrainLogs(500)
		if len(entries) == 0 {
			return
		}
		if err := r.client.Logs(ctx, r.cfg.RunnerID, entries); err != nil {
			if ctx.Err() != nil {
				return
			}
			r.logger.Warn("runner log upload failed", "err", err, "lines", len(entries))
			return
		}
	}
}

func (r *Runner) shutdown() {
	r.manager.StopAll(5 * time.Second)
}

func sleepContext(ctx context.Context, duration time.Duration) bool {
	if duration <= 0 {
		duration = time.Second
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
