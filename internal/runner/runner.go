// Levier — runner reconciliation loop.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/platform/version"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// Runner connects one approved host spec catalog to the control plane.
type Runner struct {
	cfg       Config
	client    *Client
	manager   *Manager
	workspace *workspace.Manager
	sandbox   *sandboxExecutor
	logger    *slog.Logger

	sandboxMu     sync.Mutex
	sandboxActive int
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
	workspaceManager, err := workspace.New(cfg.Sandbox.WorkspaceRoot, workspace.Options{})
	if err != nil {
		return nil, fmt.Errorf("runner workspace: %w", err)
	}
	manager := NewManager(cfg.Specs, NewOSLauncher(), logger)
	manager.SetPreflightServer(cfg.Server)
	manager.SetRestartGuard(func(revisionID string) error {
		_, approved, err := workspaceManager.RevisionApproval(revisionID)
		if err != nil {
			return err
		}
		if !approved {
			return fmt.Errorf("revision %s is not approved on this host", revisionID)
		}
		return nil
	})
	manager.SetCheckout(func(runtimeName, sourceHash string) error {
		return workspaceManager.CheckoutRevision(runtimeName, sourceHash)
	})
	return &Runner{
		cfg:       cfg,
		client:    client,
		manager:   manager,
		workspace: workspaceManager,
		sandbox:   newSandboxExecutor(workspaceManager, cfg.Sandbox),
		logger:    logger,
	}, nil
}

// Run registers, heartbeats, reconciles desired state, and uploads logs.
func (r *Runner) Run(ctx context.Context) error {
	lockPath := runnerLockPath(r.cfg.RunnerID)
	release, err := acquireRunnerLock(lockPath)
	if err != nil {
		return err
	}
	defer release()

	interval := r.cfg.Interval.Std()
	if interval <= 0 {
		interval = 2 * time.Second
	}
	registered := false
	for {
		if !registered {
			var err error
			var tasks []runnerstore.SandboxTask
			var appInitTasks []runnerstore.AppInitTask
			var runtimeInitTasks []runnerstore.RuntimeInitTask
			interval, tasks, appInitTasks, runtimeInitTasks, err = r.register(ctx)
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
			r.dispatchSandbox(ctx, tasks)
			r.dispatchAppInit(ctx, appInitTasks)
			r.dispatchRuntimeInit(ctx, runtimeInitTasks)
			r.logger.Info("runner registered",
				"runner_id", r.cfg.RunnerID,
				"specs", len(r.cfg.Specs),
				"heartbeat_interval", interval)
		}

		if !sleepContext(ctx, interval) {
			r.shutdown()
			return nil
		}
		desired, tasks, appInitTasks, runtimeInitTasks, err := r.heartbeat(ctx)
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
		r.manager.RecheckBlocked()
		r.dispatchSandbox(ctx, tasks)
		r.dispatchAppInit(ctx, appInitTasks)
		r.dispatchRuntimeInit(ctx, runtimeInitTasks)
		r.flushLogs(ctx)
	}
}

func (r *Runner) register(ctx context.Context) (time.Duration, []runnerstore.SandboxTask, []runnerstore.AppInitTask, []runnerstore.RuntimeInitTask, error) {
	hostname, _ := os.Hostname()
	intervalMS, desired, tasks, appInitTasks, runtimeInitTasks, err := r.client.Register(ctx, runnerstore.Registration{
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
		return 2 * time.Second, nil, nil, nil, err
	}
	r.manager.Apply(desired)
	return time.Duration(intervalMS) * time.Millisecond, tasks, appInitTasks, runtimeInitTasks, nil
}

func (r *Runner) heartbeat(ctx context.Context) ([]runnerstore.ManagedProcess, []runnerstore.SandboxTask, []runnerstore.AppInitTask, []runnerstore.RuntimeInitTask, error) {
	return r.client.Heartbeat(ctx, r.cfg.RunnerID, runnerstore.Heartbeat{
		RunnerID:    r.cfg.RunnerID,
		Version:     version.Version,
		Processes:   r.manager.Statuses(),
		SandboxBusy: r.sandboxIsBusy(),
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

func (r *Runner) dispatchSandbox(ctx context.Context, tasks []runnerstore.SandboxTask) {
	if len(tasks) == 0 {
		return
	}
	r.sandboxMu.Lock()
	r.sandboxActive += len(tasks)
	r.sandboxMu.Unlock()

	go func() {
		var group sync.WaitGroup
		group.Add(len(tasks))
		for _, task := range tasks {
			task := task
			go func() {
				defer group.Done()
				r.logger.Info("sandbox task started", "task_id", task.TaskID, "revision", task.RevisionID)
				result := r.sandbox.Run(ctx, task)
				r.uploadSandboxResult(task, result)
			}()
		}
		group.Wait()
		r.sandboxMu.Lock()
		r.sandboxActive -= len(tasks)
		if r.sandboxActive < 0 {
			r.sandboxActive = 0
		}
		r.sandboxMu.Unlock()
	}()
}

func (r *Runner) dispatchAppInit(ctx context.Context, tasks []runnerstore.AppInitTask) {
	for _, task := range tasks {
		task := task
		go func() {
			r.logger.Info("app init task started", "task_id", task.TaskID, "app", task.AppName)
			result := r.RunAppInit(ctx, task)
			var err error
			for attempt := 0; attempt < 10; attempt++ {
				uploadCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				err = r.client.CompleteAppInitTask(uploadCtx, r.cfg.RunnerID, task.TaskID, result)
				cancel()
				if err == nil {
					break
				}
				if attempt < 9 && !sleepContext(ctx, 2*time.Second) {
					break
				}
			}
			if err != nil {
				r.logger.Error("app init result upload failed", "task_id", task.TaskID, "err", err)
				return
			}
			if result.Error != "" {
				r.logger.Warn("app init task failed", "task_id", task.TaskID, "err", result.Error)
				return
			}
			r.logger.Info("app init task completed", "task_id", task.TaskID,
				"credentials", result.CredentialsPath, "config", result.ProjectConfigPath)
		}()
	}
}

func (r *Runner) dispatchRuntimeInit(ctx context.Context, tasks []runnerstore.RuntimeInitTask) {
	for _, task := range tasks {
		task := task
		go func() {
			r.logger.Info("runtime init task started", "task_id", task.TaskID, "runtime", task.RuntimeName)
			result := r.RunRuntimeInit(ctx, task)
			var err error
			for attempt := 0; attempt < 10; attempt++ {
				uploadCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				err = r.client.CompleteRuntimeInitTask(uploadCtx, r.cfg.RunnerID, task.TaskID, result)
				cancel()
				if err == nil {
					break
				}
				if attempt < 9 && !sleepContext(ctx, 2*time.Second) {
					break
				}
			}
			if err != nil {
				r.logger.Error("runtime init result upload failed", "task_id", task.TaskID, "err", err)
				return
			}
			if result.Error != "" {
				r.logger.Warn("runtime init task failed", "task_id", task.TaskID, "err", result.Error)
				return
			}
			r.logger.Info("runtime init task completed", "task_id", task.TaskID,
				"entrypoint", result.EntrypointPath, "venv", result.VenvPath)
		}()
	}
}

func (r *Runner) uploadSandboxResult(task runnerstore.SandboxTask, result runnerstore.SandboxResult) {
	for attempt := 0; attempt < 10; attempt++ {
		attemptCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := r.client.CompleteSandboxTask(attemptCtx, r.cfg.RunnerID, task.TaskID, result)
		cancel()
		if err == nil {
			r.logger.Info("sandbox task completed",
				"task_id", task.TaskID,
				"mode", result.Mode,
				"exit_code", result.ExitCode,
				"duration_ms", result.DurationMS)
			return
		}
		if attempt == 9 {
			r.logger.Error("sandbox result upload failed", "task_id", task.TaskID, "err", err)
			return
		}
		time.Sleep(2 * time.Second)
	}
}

func (r *Runner) sandboxIsBusy() bool {
	r.sandboxMu.Lock()
	defer r.sandboxMu.Unlock()
	return r.sandboxActive > 0
}

func (r *Runner) shutdown() {
	r.manager.StopAll(5 * time.Second)
}

func runnerLockPath(runnerID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(runnerID)))
	return filepath.Join(os.TempDir(), "levier-runner-"+hex.EncodeToString(sum[:8])+".lock")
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
