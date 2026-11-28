// Levier - resume a waiting longterm run.
// Copyright 2026 The Levier Authors.

package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/runtime/gateway"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// approvalDecision reads a permission reply out of a resume payload.

// approvalDecision reads {"approve": true|false} from a resume payload. Anything
// else (a plain answer, a free-form reply) is not a permission decision.
func approvalDecision(resume json.RawMessage) (bool, bool) {
	var payload struct {
		Approve *bool `json:"approve"`
	}
	if err := json.Unmarshal(resume, &payload); err != nil || payload.Approve == nil {
		return false, false
	}
	return *payload.Approve, true
}

// ResumeRun requeues a waiting run and schedules its next dispatch attempt.
func (c *Control) ResumeRun(ctx context.Context, runID string, resume json.RawMessage) (runstore.Run, error) {
	c.waitingMu.Lock()
	defer c.waitingMu.Unlock()

	run, err := c.runs.GetRun(ctx, runID)
	if err != nil {
		return runstore.Run{}, err
	}
	if run.Status != runstore.StatusWaiting {
		return run, runstore.ErrRunNotResumable
	}
	// A waiting run may be waiting for a tool approval rather than for a plain
	// answer. Stamp that decision before requeueing, so the retried call finds
	// it. Nobody decided (the payload is not a permission reply) is not an
	// error: the runtime treats an absent decision as "still waiting".
	if c.cfg.Approvals != nil && resume != nil {
		if approved, ok := approvalDecision(resume); ok {
			if _, err := c.cfg.Approvals.DecideApproval(ctx, runID, approved); err != nil &&
				!errors.Is(err, gateway.ErrNoPendingApproval) {
				return runstore.Run{}, fmt.Errorf("record tool approval: %w", err)
			}
		}
	}
	requeued, err := c.runs.RequeueRunWithResume(ctx, runID, resume)
	if err != nil {
		if errors.Is(err, runstore.ErrRunNotAssignable) {
			return runstore.Run{}, runstore.ErrRunNotResumable
		}
		return runstore.Run{}, fmt.Errorf("resume run: %w", err)
	}
	c.appendMWStatus(ctx, requeued, runstore.StatusQueued, "resume")
	if c.metrics != nil {
		labels := map[string]string{"tenant": requeued.TenantID, "runtime": requeued.Runtime}
		c.metrics.Inc(observe.MetricRunResumeTotal, "Waiting runs resumed by tenant and runtime.", labels)
		if !run.UpdatedAt.IsZero() {
			c.metrics.Observe(observe.MetricRunWaitingSeconds, "Time spent in the waiting state in seconds.", labels, time.Since(run.UpdatedAt).Seconds())
		}
	}
	if c.cfg.Tasks != nil {
		// Drop the pending wait deadline: the answer arrived before it expired.
		if _, err := c.cfg.Tasks.CancelRun(ctx, requeued.RunID, "resume"); err != nil {
			c.log.Warn("control cancel wait deadline failed",
				observe.FieldRunID, requeued.RunID,
				"err", err,
			)
		}
		if _, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(
			requeued.RunID, workflow.TaskDispatch, time.Time{}, 0,
		)); err != nil {
			return runstore.Run{}, fmt.Errorf("enqueue resumed run: %w", err)
		}
		timeoutAt := time.Now().Add(time.Duration(requeued.RunTimeoutMS) * time.Millisecond)
		if _, err := c.cfg.Tasks.Enqueue(ctx, workflow.NewTask(
			requeued.RunID, workflow.TaskTimeout, timeoutAt, 0,
		)); err != nil {
			return runstore.Run{}, fmt.Errorf("enqueue resumed run timeout: %w", err)
		}
	}
	c.log.Info("control run resumed",
		observe.FieldRunID, requeued.RunID,
		observe.FieldTraceID, requeued.TraceID,
		observe.FieldAppID, requeued.AppID,
		observe.FieldTenantID, requeued.TenantID,
		observe.FieldSessionID, requeued.SessionID,
	)
	return requeued, nil
}
