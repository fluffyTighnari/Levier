// Levier - internal/controlplane/control
//
// Session placement retry behaviour.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"
	"testing"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// A daemon that is restarting looks exactly like one that is gone, so a session
// run has to wait a few attempts before it gives up on the conversation.
func TestHandleWaitsForARestartingSessionDaemon(t *testing.T) {
	runs := &fakeRuns{run: newRun()}
	runs.run.Runtime = "longterm"
	runs.run.RequiredCaps = []string{"session"}
	runs.run.SessionID = "session-1"
	sessions := &fakeSessions{session: runstore.Session{
		SessionID: "session-1", LastDaemonID: "daemon-restarting",
	}}
	hub := &fakeHub{}
	ctrl := New(runs, hub, Config{AckTimeout: time.Second, Sessions: sessions})

	task := testTask()
	task.Attempt = 1
	err := ctrl.Handle(context.Background(), task, workflow.Lease{})
	if !errors.Is(err, errSessionDaemonPending) {
		t.Fatalf("Handle() error = %v, want errSessionDaemonPending", err)
	}

	current, _ := runs.GetRun(context.Background(), "run-1")
	if current.Status == runstore.StatusFailed {
		t.Fatal("the run was failed while its daemon could still come back")
	}
	if len(runs.events) != 0 {
		t.Fatalf("a retry wrote events: %+v", runs.events)
	}
}

// A session may have only one run in flight. A second run stays queued (a
// retryable deferral, not a failure) until the holder releases the lease, then
// it dispatches without overwriting the first run.
func TestHandleQueuesSecondRunOfAHeldSession(t *testing.T) {
	run := newRun()
	run.Runtime = "longterm"
	run.RequiredCaps = []string{"session"}
	run.SessionID = "session-1"
	runs := &fakeRuns{run: run}
	sessions := &fakeSessions{session: runstore.Session{
		SessionID: "session-1", LastDaemonID: "daemon-1",
	}}
	// Another run of the same session already holds the lease.
	leases := &fakeSessionLeases{holder: "run-first"}
	hub := &fakeHub{daemonID: "daemon-1"}
	ctrl := New(runs, hub, Config{
		AckTimeout: time.Second, Sessions: sessions, SessionLeases: leases,
	})

	err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{})
	if !errors.Is(err, errSessionLeaseHeld) {
		t.Fatalf("Handle() error = %v, want errSessionLeaseHeld", err)
	}
	if workflow.IsPermanent(err) {
		t.Fatal("lease contention must be retryable so the run can stay queued")
	}
	if runs.assignCalls != 0 || len(hub.sent) != 0 {
		t.Fatalf("a queued run was dispatched: assigns=%d sent=%d", runs.assignCalls, len(hub.sent))
	}
	current, _ := runs.GetRun(context.Background(), "run-1")
	if current.Status != runstore.StatusQueued {
		t.Fatalf("status = %q, want queued", current.Status)
	}

	// The holder finishes; its lease frees and the queued run proceeds.
	if err := leases.ReleaseSessionRun(context.Background(), "session-1", "run-first"); err != nil {
		t.Fatalf("ReleaseSessionRun() error = %v", err)
	}
	hub.onSend = func(env *runtimev1.Envelope) {
		go ctrl.HandleEnvelope("daemon-1", &runtimev1.Envelope{
			CorrelationId: env.GetMsgId(),
			Payload: &runtimev1.Envelope_TaskAck{
				TaskAck: &runtimev1.TaskAck{Accepted: true},
			},
		})
	}
	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if runs.assignCalls != 1 || len(hub.sent) != 1 {
		t.Fatalf("assigned=%d sent=%d, want one dispatch", runs.assignCalls, len(hub.sent))
	}
	if got := leases.held(); got != "run-1" {
		t.Fatalf("lease holder = %q, want run-1", got)
	}
}
