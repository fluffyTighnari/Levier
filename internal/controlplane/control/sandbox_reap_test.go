// Levier — internal/controlplane/control
//
// Sandbox reaper run-lookup adapter tests.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"
	"testing"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type reapRunStore struct {
	run runstore.Run
	err error
}

func (s reapRunStore) GetRun(context.Context, string) (runstore.Run, error) {
	if s.err != nil {
		return runstore.Run{}, s.err
	}
	return s.run, nil
}

func TestSandboxRunLookupMapsTerminalState(t *testing.T) {
	cases := []struct {
		name string
		run  runstore.Run
		err  error
		want sandbox.RunState
	}{
		{name: "terminal", run: runstore.Run{Status: runstore.StatusCompleted}, want: sandbox.RunState{Found: true, Terminal: true}},
		{name: "waiting is not terminal", run: runstore.Run{Status: runstore.StatusWaiting}, want: sandbox.RunState{Found: true, Terminal: false}},
		{name: "missing is an orphan", err: runstore.ErrRunNotFound, want: sandbox.RunState{Found: false}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := SandboxRunLookup(reapRunStore{run: testCase.run, err: testCase.err})(context.Background(), "run-1")
			if err != nil {
				t.Fatalf("lookup error = %v", err)
			}
			if got != testCase.want {
				t.Fatalf("lookup = %+v, want %+v", got, testCase.want)
			}
		})
	}
}

func TestSandboxRunLookupPropagatesStoreErrors(t *testing.T) {
	storeErr := errors.New("database unavailable")
	_, err := SandboxRunLookup(reapRunStore{err: storeErr})(context.Background(), "run-1")
	if !errors.Is(err, storeErr) {
		t.Fatalf("lookup error = %v, want %v", err, storeErr)
	}
}
