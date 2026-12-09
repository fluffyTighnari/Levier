// Levier - internal/controlplane/control
//
// Dispatch retry abstraction: the ensure hook on a resource-not-ready miss.
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// A selection miss is a resource that is not ready yet, not a failure. Control
// asks the ensure hook to bring the required runtime up and defers the run
// retryably; the retried dispatch then finds the new daemon and succeeds.
func TestHandleEnsuresAReadyDaemonOnAMiss(t *testing.T) {
	run := newRun()
	run.RequiredCaps = []string{"sandbox"}
	runs := &fakeRuns{run: run}
	hub := &fakeHub{} // no daemon is connected yet
	ensured := 0
	var ensuredRun string
	ctrl := New(runs, hub, Config{
		AckTimeout: time.Second,
		EnsureDispatch: func(_ context.Context, r runstore.Run, request PlacementRequest) error {
			ensured++
			ensuredRun = r.RunID
			if !slices.Contains(request.RequiredCapabilities, "sandbox") {
				t.Fatalf("ensure request capabilities = %v, want sandbox", request.RequiredCapabilities)
			}
			// Simulate launch-on-miss: the required daemon becomes available.
			hub.mu.Lock()
			hub.daemonID = "daemon-sandbox"
			hub.mu.Unlock()
			return nil
		},
	})

	err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{})
	if !isDispatchDeferred(err) {
		t.Fatalf("Handle() error = %v, want a retryable dispatch deferral", err)
	}
	if workflow.IsPermanent(err) {
		t.Fatal("a resource-not-ready miss must stay retryable")
	}
	if ensured != 1 || ensuredRun != "run-1" {
		t.Fatalf("ensure calls = %d run = %q, want one ensure for run-1", ensured, ensuredRun)
	}
	current, _ := runs.GetRun(context.Background(), "run-1")
	if current.Status == runstore.StatusFailed {
		t.Fatal("the run was failed before its resource was ready")
	}
	if runs.assignCalls != 0 || len(hub.sent) != 0 {
		t.Fatalf("a run with no daemon was dispatched: assigns=%d sent=%d", runs.assignCalls, len(hub.sent))
	}

	// The daemon from the ensure hook is now eligible; the retry dispatches.
	hub.onSend = func(env *runtimev1.Envelope) {
		go ctrl.HandleEnvelope("daemon-sandbox", &runtimev1.Envelope{
			CorrelationId: env.GetMsgId(),
			Payload: &runtimev1.Envelope_TaskAck{
				TaskAck: &runtimev1.TaskAck{Accepted: true},
			},
		})
	}
	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("second Handle() error = %v", err)
	}
	if runs.assignCalls != 1 || len(hub.sent) != 1 {
		t.Fatalf("assigned=%d sent=%d, want one dispatch once the daemon is ready", runs.assignCalls, len(hub.sent))
	}
	if runs.assignedTo != "daemon-sandbox" {
		t.Fatalf("assigned to %q, want daemon-sandbox", runs.assignedTo)
	}
	if ensured != 1 {
		t.Fatalf("ensure calls = %d after successful dispatch, want still one", ensured)
	}
}

// The session use case keeps its own retryable reason, but now it is carried by
// the common deferral shape rather than a one-off sentinel at the return site.
func TestSessionDaemonPendingIsADispatchDeferral(t *testing.T) {
	runs := &fakeRuns{run: newRun()}
	runs.run.Runtime = "longterm"
	runs.run.RequiredCaps = []string{"session"}
	runs.run.SessionID = "session-1"
	sessions := &fakeSessions{session: runstore.Session{
		SessionID: "session-1", LastDaemonID: "daemon-restarting",
	}}
	ctrl := New(runs, &fakeHub{}, Config{AckTimeout: time.Second, Sessions: sessions})

	task := testTask()
	task.Attempt = 1
	err := ctrl.Handle(context.Background(), task, workflow.Lease{})
	if !errors.Is(err, errSessionDaemonPending) {
		t.Fatalf("Handle() error = %v, want errSessionDaemonPending", err)
	}
	if !isDispatchDeferred(err) {
		t.Fatalf("Handle() error = %v, want a dispatch deferral", err)
	}
}
