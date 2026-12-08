// Levier â€” control
//
// Split from control.go (P8R.3).
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/protocol"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// HandleDaemonOffline requeues runs owned by a lost daemon.
func (c *Control) HandleDaemonOffline(daemonID string) {
	c.clearDaemonCapabilities(daemonID)
	ctx := context.Background()
	runs, err := c.runs.ListActiveRunsForDaemon(ctx, daemonID)
	if err != nil {
		c.log.Warn("control list daemon runs failed", "daemon_id", daemonID, "err", err)
		return
	}
	for _, run := range runs {
		c.requeueRun(ctx, run, "daemon lost")
	}
}

// RecoverQueued runs at startup to re-arm queued runs that have no active task.
func (c *Control) RecoverQueued(ctx context.Context) error {
	if c.cfg.Tasks == nil {
		return nil
	}
	runs, err := c.runs.ListActiveRuns(ctx)
	if err != nil {
		return fmt.Errorf("list active runs: %w", err)
	}
	repaired := 0
	for _, run := range runs {
		if run.Status != runstore.StatusQueued {
			continue
		}
		if err := c.ensureRunTasks(ctx, run); err != nil {
			c.log.Warn("control recover queued run failed", "run_id", run.RunID, "err", err)
			continue
		}
		repaired++
	}
	if repaired > 0 {
		c.log.Info("control recovered queued runs", "count", repaired)
	}
	return nil
}

// RecoverActive runs after the daemon reconnect grace period and requeues
// assigned/running runs whose daemon is not connected.
func (c *Control) RecoverActive(ctx context.Context) error {
	runs, err := c.runs.ListActiveRuns(ctx)
	if err != nil {
		return fmt.Errorf("list active runs: %w", err)
	}
	recovered := 0
	for _, run := range runs {
		if run.Status != runstore.StatusAssigned && run.Status != runstore.StatusRunning {
			continue
		}
		if c.cfg.DaemonAvailable != nil && c.cfg.DaemonAvailable(run.AssignedDaemonID) {
			continue
		}
		c.requeueRun(ctx, run, "startup recovery")
		recovered++
	}
	if recovered > 0 {
		c.log.Info("control recovered active runs", "count", recovered)
	}
	return nil
}

func (c *Control) ensureRunTasks(ctx context.Context, run runstore.Run) error {
	if c.cfg.Tasks == nil {
		return nil
	}
	if _, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(run.RunID, workflow.TaskDispatch, time.Time{}, 0)); err != nil {
		return err
	}
	timeoutAt := run.CreatedAt
	if timeoutAt.IsZero() {
		timeoutAt = time.Now()
	}
	runTimeout := time.Duration(run.RunTimeoutMS) * time.Millisecond
	if runTimeout <= 0 {
		runTimeout = 30 * time.Minute
	}
	timeoutAt = timeoutAt.Add(runTimeout)
	if timeoutAt.Before(time.Now()) {
		timeoutAt = time.Now()
	}
	_, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(run.RunID, workflow.TaskTimeout, timeoutAt, 0))
	return err
}

// ReconcileDaemon compares Hello.running_runs with persisted run state.
func (c *Control) ReconcileDaemon(info connection.DaemonInfo) {
	c.recordDaemonCapabilities(info)
	ctx := context.Background()
	c.scheduleQueuedRuns(ctx, info)
	runs, err := c.runs.ListActiveRunsForDaemon(ctx, info.DaemonID)
	if err != nil {
		c.log.Warn("control reconcile list failed", "daemon_id", info.DaemonID, "err", err)
		return
	}
	running := make(map[string]connection.RunRef, len(info.RunningRuns))
	for _, run := range info.RunningRuns {
		running[run.RunID] = run
	}
	cancelIDs := make([]string, 0)
	requeue := make([]runstore.Run, 0)
	failTools := make([]runstore.Run, 0)
	for _, run := range runs {
		if runstore.TerminalStatus(run.Status) {
			if _, ok := running[run.RunID]; ok {
				cancelIDs = append(cancelIDs, run.RunID)
				failTools = append(failTools, run)
				delete(running, run.RunID)
			}
			continue
		}
		reported, ok := running[run.RunID]
		if !ok {
			if run.Status == runstore.StatusRunning || assignedBeforeHello(run, info) {
				requeue = append(requeue, run)
			}
			continue
		}
		if reported.LeaseEpoch != run.LeaseEpoch {
			cancelIDs = append(cancelIDs, run.RunID)
			requeue = append(requeue, run)
		}
		delete(running, run.RunID)
	}
	for runID := range running {
		cancelIDs = append(cancelIDs, runID)
	}
	if len(cancelIDs) > 0 {
		envelope, err := protocol.New(&runtimev1.Reconcile{CancelRunIds: cancelIDs})
		if err != nil {
			c.log.Warn("control build reconcile failed", "daemon_id", info.DaemonID, "err", err)
		} else if err := c.transport.Send(info.DaemonID, envelope); err != nil {
			c.log.Warn("control send reconcile failed", "daemon_id", info.DaemonID, "err", err)
		}
	}
	for _, run := range requeue {
		c.requeueRun(ctx, run, "daemon reconcile")
	}
	for _, run := range failTools {
		c.cancelLocalTools(run.AppID, run.RunID, string(errs.CodeRunCancelled), "run already terminal")
	}
}

func (c *Control) recordDaemonCapabilities(info connection.DaemonInfo) {
	if c == nil || c.metrics == nil {
		return
	}
	runtimeName := info.RuntimeName
	if runtimeName == "" {
		runtimeName = "unknown"
	}
	runtimeType := strings.ToLower(strings.TrimPrefix(info.RuntimeType.String(), "RUNTIME_TYPE_"))
	if runtimeType == "" || runtimeType == "unspecified" {
		runtimeType = "unknown"
	}
	values := make(map[string]string, len(info.Capabilities))
	for key, value := range info.Capabilities {
		values[key] = value
	}
	c.capabilitiesMu.Lock()
	previous := c.capabilities[info.DaemonID]
	c.capabilities[info.DaemonID] = daemonCapabilities{
		runtimeName: runtimeName,
		runtimeType: runtimeType,
		values:      values,
	}
	c.capabilitiesMu.Unlock()

	for key := range previous.values {
		c.setCapabilityMetric(info.DaemonID, previous.runtimeName, previous.runtimeType, key, false)
	}
	for key, value := range values {
		c.setCapabilityMetric(info.DaemonID, runtimeName, runtimeType, key, capabilityEnabled(value))
	}
}

func (c *Control) clearDaemonCapabilities(daemonID string) {
	if c == nil || c.metrics == nil {
		return
	}
	c.capabilitiesMu.Lock()
	previous, ok := c.capabilities[daemonID]
	delete(c.capabilities, daemonID)
	c.capabilitiesMu.Unlock()
	if !ok {
		return
	}
	for key := range previous.values {
		c.setCapabilityMetric(daemonID, previous.runtimeName, previous.runtimeType, key, false)
	}
}

func (c *Control) setCapabilityMetric(daemonID, runtimeName, runtimeType, capability string, enabled bool) {
	value := 0.0
	if enabled {
		value = 1
	}
	c.metrics.Set(observe.MetricRuntimeCapabilities, "Advertised Runtime capabilities by daemon.", map[string]string{
		"daemon_id":    daemonID,
		"runtime":      runtimeName,
		"runtime_type": runtimeType,
		"capability":   capability,
	}, value)
}

func capabilityEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// assignedBeforeHello reports whether an assigned run predates the daemon's
// current stream. Runs assigned after Hello are left alone so a concurrent
// dispatch is not mistaken for a lost run.
func assignedBeforeHello(run runstore.Run, info connection.DaemonInfo) bool {
	if run.Status != runstore.StatusAssigned {
		return false
	}
	if run.AssignedAt == nil || info.ConnectedAt.IsZero() {
		return true
	}
	return !run.AssignedAt.After(info.ConnectedAt)
}

// scheduleQueuedRuns re-arms runs left queued while no daemon was available.
// Enqueue is idempotent while a retry is pending, and creates a new task once
// the previous one is dead, so a daemon reconnect recovers the backlog.
func (c *Control) scheduleQueuedRuns(ctx context.Context, info connection.DaemonInfo) {
	if c.cfg.Tasks == nil {
		return
	}
	runs, err := c.runs.ListQueuedRuns(ctx)
	if err != nil {
		c.log.Warn("control list queued runs failed", "daemon_id", info.DaemonID, "err", err)
		return
	}
	scheduled := 0
	for _, run := range runs {
		if info.RuntimeType != runtimev1.RuntimeType_RUNTIME_TYPE_UNSPECIFIED &&
			runtimeType(run.Runtime) != info.RuntimeType {
			continue
		}
		if _, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(
			run.RunID, workflow.TaskRetry, time.Time{}, 0,
		)); err != nil {
			c.log.Warn("control enqueue queued run failed", "run_id", run.RunID, "err", err)
			continue
		}
		scheduled++
	}
	if scheduled > 0 {
		c.log.Info("control scheduled queued runs",
			"daemon_id", info.DaemonID,
			"count", scheduled,
		)
	}
}

func (c *Control) requeueRun(ctx context.Context, run runstore.Run, reason string) {
	requeued, err := c.runs.RequeueRun(ctx, run.RunID)
	if err != nil {
		if !errors.Is(err, runstore.ErrRunNotAssignable) {
			c.log.Warn("control requeue run failed", "run_id", run.RunID, "err", err)
		}
		return
	}
	c.appendMWStatus(ctx, requeued, runstore.StatusQueued, reason)
	c.transport.Release(run.AssignedDaemonID, run.RunID)
	c.cancelLocalTools(run.AppID, run.RunID, string(errs.CodeDaemonLost), reason)
	if c.cfg.Tasks != nil {
		if _, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(
			requeued.RunID, workflow.TaskRetry, time.Time{}, 0,
		)); err != nil {
			c.log.Warn("control enqueue retry failed", "run_id", run.RunID, "err", err)
		}
	}
	c.log.Info("control run requeued",
		observe.FieldRunID, run.RunID,
		observe.FieldTraceID, run.TraceID,
		observe.FieldAppID, run.AppID,
		observe.FieldAttempt, run.Attempt,
		"lease_epoch", run.LeaseEpoch,
		"reason", reason,
	)
}

// CancelRun cancels one non-terminal run and notifies its daemon.
func (c *Control) CancelRun(ctx context.Context, runID, reason string) (runstore.Run, error) {
	run, err := c.runs.GetRun(ctx, runID)
	if errors.Is(err, runstore.ErrRunNotFound) {
		return runstore.Run{}, err
	}
	if err != nil {
		return runstore.Run{}, fmt.Errorf("get run: %w", err)
	}
	if runstore.TerminalStatus(run.Status) {
		return run, nil
	}
	cancelled, err := c.runs.Transition(ctx, runstore.Transition{
		RunID:              run.RunID,
		ExpectedStatus:     run.Status,
		ToStatus:           runstore.StatusCancelled,
		ExpectedAttempt:    run.Attempt,
		ExpectedLeaseEpoch: run.LeaseEpoch,
	})
	if err != nil {
		if errors.Is(err, runstore.ErrRunNotAssignable) {
			current, _ := c.runs.GetRun(ctx, runID)
			return current, nil
		}
		return runstore.Run{}, fmt.Errorf("cancel run: %w", err)
	}
	c.sendCancel(ctx, cancelled, reason)
	c.appendMWStatus(ctx, cancelled, runstore.StatusCancelled, reason)
	c.transport.Release(run.AssignedDaemonID, run.RunID)
	c.cancelTasks(ctx, runID, reason)
	c.cancelLocalTools(run.AppID, runID, string(errs.CodeRunCancelled), reason)
	c.publishCompleted(run.AppID, runID, runstore.StatusCancelled, run.Attempt)
	c.releaseSessionLease(ctx, run)
	c.log.Info("control run cancelled",
		observe.FieldRunID, run.RunID,
		observe.FieldTraceID, run.TraceID,
		observe.FieldAppID, run.AppID,
		observe.FieldAttempt, run.Attempt,
		"lease_epoch", run.LeaseEpoch,
		"reason", reason,
	)
	return cancelled, nil
}

func (c *Control) handleTimeout(ctx context.Context, runID string) error {
	run, err := c.runs.GetRun(ctx, runID)
	if errors.Is(err, runstore.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get run: %w", err)
	}
	if runstore.TerminalStatus(run.Status) || run.Status == runstore.StatusWaiting {
		return nil
	}
	timedOut, err := c.runs.Transition(ctx, runstore.Transition{
		RunID:              run.RunID,
		ExpectedStatus:     run.Status,
		ToStatus:           runstore.StatusTimeout,
		ExpectedAttempt:    run.Attempt,
		ExpectedLeaseEpoch: run.LeaseEpoch,
	})
	if err != nil {
		if errors.Is(err, runstore.ErrRunNotAssignable) {
			return nil
		}
		return fmt.Errorf("timeout run: %w", err)
	}
	c.sendCancel(ctx, timedOut, "timeout")
	c.appendMWStatus(ctx, timedOut, runstore.StatusTimeout, "timeout")
	c.transport.Release(run.AssignedDaemonID, run.RunID)
	c.cancelTasks(ctx, runID, "timeout")
	c.cancelLocalTools(run.AppID, runID, string(errs.CodeRunTimeout), "run timed out")
	c.publishCompleted(run.AppID, runID, runstore.StatusTimeout, timedOut.Attempt)
	c.releaseSessionLease(ctx, run)
	c.log.Info("control run timed out",
		observe.FieldRunID, run.RunID,
		observe.FieldTraceID, run.TraceID,
		observe.FieldAppID, run.AppID,
		observe.FieldAttempt, run.Attempt,
		"lease_epoch", run.LeaseEpoch,
	)
	return nil
}

// handleWaitTimeout expires a run that paused for an external decision and was
// never resumed. A run that moved on in the meantime is left alone.
func (c *Control) handleWaitTimeout(ctx context.Context, runID string) error {
	run, err := c.runs.GetRun(ctx, runID)
	if errors.Is(err, runstore.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get run: %w", err)
	}
	if run.Status != runstore.StatusWaiting {
		return nil
	}
	expired, err := c.runs.Transition(ctx, runstore.Transition{
		RunID:              run.RunID,
		ExpectedStatus:     runstore.StatusWaiting,
		ToStatus:           runstore.StatusTimeout,
		ExpectedAttempt:    run.Attempt,
		ExpectedLeaseEpoch: run.LeaseEpoch,
	})
	if err != nil {
		if errors.Is(err, runstore.ErrRunNotAssignable) {
			return nil
		}
		return fmt.Errorf("expire waiting run: %w", err)
	}
	c.appendMWStatus(ctx, expired, runstore.StatusTimeout, "wait_timeout")
	c.cancelLocalTools(run.AppID, runID, string(errs.CodeRunTimeout), "wait deadline expired")
	c.publishCompleted(run.AppID, runID, runstore.StatusTimeout, expired.Attempt)
	c.releaseSessionLease(ctx, run)
	c.log.Info("control run wait deadline expired",
		observe.FieldRunID, run.RunID,
		observe.FieldTraceID, run.TraceID,
		observe.FieldAppID, run.AppID,
		observe.FieldTenantID, run.TenantID,
		"waited_seconds", time.Since(run.UpdatedAt).Seconds(),
	)
	return nil
}

func (c *Control) sendCancel(ctx context.Context, run runstore.Run, reason string) {
	if run.AssignedDaemonID == "" || run.Attempt < 1 {
		return
	}
	envelope, err := protocol.NewRun(run.RunID, int32(run.Attempt), run.LeaseEpoch, &runtimev1.Cancel{Reason: reason})
	if err != nil {
		c.log.Warn("control build cancel failed", "run_id", run.RunID, "err", err)
		return
	}
	if err := c.transport.Send(run.AssignedDaemonID, envelope); err != nil {
		c.log.Warn("control send cancel failed", "run_id", run.RunID, "err", err)
	}
}

func (c *Control) cancelTasks(ctx context.Context, runID, reason string) {
	if c.cfg.Tasks != nil {
		if _, err := c.cfg.Tasks.CancelRun(ctx, runID, reason); err != nil {
			c.log.Warn("control cancel tasks failed", "run_id", runID, "err", err)
		}
	}
}

func (c *Control) cancelLocalTools(appID, runID, code, message string) {
	if c.cfg.LocalTools != nil && appID != "" {
		c.cfg.LocalTools.CancelLocalTools(appID, runID, code, message)
	}
}

// appendMWError records a control-plane refusal on the run's event stream, so
// the App sees why the run failed instead of a bare status.
func (c *Control) appendMWError(
	ctx context.Context,
	run runstore.Run,
	code, message string,
) {
	payload, err := json.Marshal(map[string]any{
		"code":      code,
		"message":   message,
		"retryable": false,
	})
	if err != nil {
		return
	}
	if _, err := c.runs.AppendMWEvent(ctx, runstore.Event{
		RunID:   run.RunID,
		Type:    "ERROR",
		Payload: payload,
	}); err != nil {
		c.log.Warn("control append mw error failed",
			observe.FieldRunID, run.RunID,
			"code", code,
			"err", err,
		)
	}
}

func (c *Control) appendMWStatus(
	ctx context.Context,
	run runstore.Run,
	status, reason string,
) {
	data := map[string]any{"status": status}
	if reason != "" {
		data["reason"] = reason
	}
	payload, err := json.Marshal(data)
	if err != nil {
		c.log.Warn("control encode mw event failed", "run_id", run.RunID, "err", err)
		return
	}
	event, err := c.runs.AppendMWEvent(ctx, runstore.Event{
		RunID:   run.RunID,
		Type:    "RUN_STATUS",
		Payload: payload,
	})
	if err != nil {
		c.log.Warn("control append mw event failed",
			observe.FieldRunID, run.RunID,
			observe.FieldTraceID, run.TraceID,
			"status", status,
			"reason", reason,
			"err", err,
		)
		return
	}
	if c.cfg.Publisher == nil || run.AppID == "" {
		return
	}
	message, err := json.Marshal(map[string]any{
		"type":       "event",
		"run_id":     run.RunID,
		"attempt":    event.Attempt,
		"seq":        event.Seq,
		"source":     event.Source,
		"event_type": event.Type,
		"data":       data,
		"ts_ms":      event.TSMs,
	})
	if err == nil {
		c.cfg.Publisher.Publish(run.AppID, run.RunID, message)
	}
}

func (c *Control) publishCompleted(appID, runID, status string, attempt int) {
	if c.cfg.Publisher == nil || appID == "" {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"type": "run_completed", "run_id": runID, "status": status, "attempt": attempt,
	})
	c.cfg.Publisher.Publish(appID, runID, payload)
}
