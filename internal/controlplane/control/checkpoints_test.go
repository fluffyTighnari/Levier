// Levier - control checkpoint handling tests.
// Copyright 2026 The Levier Authors.

package control

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/protocol"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakeCheckpointStore struct {
	saved    runstore.Checkpoint
	get      runstore.Checkpoint
	runSaved runstore.Checkpoint
	runGet   runstore.Checkpoint
	err      error
}

func (f *fakeCheckpointStore) SaveCheckpoint(_ context.Context, checkpoint runstore.Checkpoint) error {
	f.saved = checkpoint
	return f.err
}

func (f *fakeCheckpointStore) GetCheckpoint(_ context.Context, _, _, _ string) (runstore.Checkpoint, error) {
	if f.err != nil {
		return runstore.Checkpoint{}, f.err
	}
	if len(f.get.State) == 0 {
		return runstore.Checkpoint{}, runstore.ErrCheckpointNotFound
	}
	return f.get, nil
}

func (f *fakeCheckpointStore) SaveRunCheckpoint(_ context.Context, checkpoint runstore.Checkpoint) error {
	f.runSaved = checkpoint
	return f.err
}

func (f *fakeCheckpointStore) GetRunCheckpoint(_ context.Context, _ string) (runstore.Checkpoint, error) {
	if f.err != nil {
		return runstore.Checkpoint{}, f.err
	}
	if len(f.runGet.State) == 0 {
		return runstore.Checkpoint{}, runstore.ErrCheckpointNotFound
	}
	return f.runGet, nil
}

func TestHandleCheckpointPersistsState(t *testing.T) {
	run := newRun()
	run.SessionID = "session-1"
	run.Attempt = 1
	run.LeaseEpoch = 2
	runs := &fakeRuns{run: run}
	checkpoints := &fakeCheckpointStore{}
	registry := observe.NewRegistry()
	ctrl := New(runs, &fakeHub{}, Config{Checkpoints: checkpoints, Metrics: registry})

	env, err := protocol.NewRun(run.RunID, 1, 2, &runtimev1.Checkpoint{
		SessionId:         "session-1",
		EventSeqWatermark: 7,
		State:             []byte(`{"step":3}`),
	})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	ctrl.HandleEnvelope("daemon-1", env)

	// A session run keeps its state on the run: the conversation lives on the
	// runtime, and what the platform resumes is this run's own attempt.
	if checkpoints.runSaved.RunID != run.RunID ||
		checkpoints.runSaved.EventWatermark != 7 ||
		string(checkpoints.runSaved.State) != `{"step":3}` {
		t.Fatalf("saved checkpoint = %+v", checkpoints.runSaved)
	}
	if checkpoints.saved.RunID != "" {
		t.Fatalf("session-domain checkpoint was written: %+v", checkpoints.saved)
	}
	var metrics bytes.Buffer
	if err := registry.WritePrometheus(&metrics); err != nil {
		t.Fatalf("WritePrometheus() error = %v", err)
	}
	for _, want := range []string{
		`levier_checkpoints_saved_total{runtime="normal",tenant="default"} 1`,
		`levier_checkpoint_size_bytes{runtime="normal",tenant="default"} 10`,
	} {
		if !strings.Contains(metrics.String(), want) {
			t.Fatalf("metrics do not contain %q:\n%s", want, metrics.String())
		}
	}
}

func TestResumeCheckpointLoadsState(t *testing.T) {
	run := newRun()
	run.SessionID = "session-1"
	checkpoints := &fakeCheckpointStore{runGet: runstore.Checkpoint{
		RunID:          run.RunID,
		State:          []byte(`{"step":8}`),
		EventWatermark: 9,
	}}
	ctrl := New(&fakeRuns{run: run}, &fakeHub{}, Config{Checkpoints: checkpoints})

	resume, err := ctrl.resumeCheckpoint(context.Background(), run)
	if err != nil {
		t.Fatalf("resumeCheckpoint() error = %v", err)
	}
	if resume == nil || resume.GetEventSeqWatermark() != 9 || string(resume.GetState()) != `{"step":8}` {
		t.Fatalf("resume = %+v", resume)
	}
}

func TestHandleCheckpointStoresRunScopedState(t *testing.T) {
	run := newRun()
	run.SessionID = ""
	run.Attempt = 1
	run.LeaseEpoch = 2
	runs := &fakeRuns{run: run}
	checkpoints := &fakeCheckpointStore{}
	ctrl := New(runs, &fakeHub{}, Config{Checkpoints: checkpoints})

	env, err := protocol.NewRun(run.RunID, 1, 2, &runtimev1.Checkpoint{
		EventSeqWatermark: 4,
		State:             []byte(`{"step":1}`),
	})
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	ctrl.HandleEnvelope("daemon-1", env)

	if checkpoints.runSaved.RunID != run.RunID ||
		checkpoints.runSaved.SessionID != "" ||
		checkpoints.runSaved.EventAttempt != 1 ||
		checkpoints.runSaved.EventWatermark != 4 ||
		string(checkpoints.runSaved.State) != `{"step":1}` {
		t.Fatalf("run checkpoint = %+v", checkpoints.runSaved)
	}
	if checkpoints.saved.RunID != "" {
		t.Fatalf("session checkpoint written for a run with no session: %+v", checkpoints.saved)
	}
}

func TestResumeCheckpointLoadsRunScopedState(t *testing.T) {
	run := newRun()
	run.SessionID = ""
	checkpoints := &fakeCheckpointStore{runGet: runstore.Checkpoint{
		RunID:          run.RunID,
		AppID:          run.AppID,
		TenantID:       run.TenantID,
		State:          []byte(`{"step":2}`),
		EventAttempt:   1,
		EventWatermark: 5,
	}}
	ctrl := New(&fakeRuns{run: run}, &fakeHub{}, Config{Checkpoints: checkpoints})

	resume, err := ctrl.resumeCheckpoint(context.Background(), run)
	if err != nil {
		t.Fatalf("resumeCheckpoint() error = %v", err)
	}
	if resume == nil {
		t.Fatal("resumeCheckpoint() = nil, want a run-scoped checkpoint")
	}
	if resume.GetSessionId() != "" {
		t.Fatalf("session id = %q, want empty for a run-scoped checkpoint", resume.GetSessionId())
	}
	if resume.GetEventSeqWatermark() != 5 || string(resume.GetState()) != `{"step":2}` {
		t.Fatalf("resume = %+v", resume)
	}
}

func TestResumeCheckpointMissingIsNotAnError(t *testing.T) {
	run := newRun()
	run.SessionID = "session-1"
	checkpoints := &fakeCheckpointStore{err: runstore.ErrCheckpointNotFound}
	ctrl := New(&fakeRuns{run: run}, &fakeHub{}, Config{Checkpoints: checkpoints})

	resume, err := ctrl.resumeCheckpoint(context.Background(), run)
	if err != nil || resume != nil {
		t.Fatalf("resumeCheckpoint() = %+v, %v", resume, err)
	}
	if !errors.Is(checkpoints.err, runstore.ErrCheckpointNotFound) {
		t.Fatal("unexpected fake checkpoint error")
	}
}
