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
