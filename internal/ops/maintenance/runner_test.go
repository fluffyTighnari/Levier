// Levier — internal/ops/maintenance
//
// Copyright 2026 The Levier Authors.
package maintenance

import (
	"context"
	"testing"
	"time"
)

func TestRunnerSkipsWhenRetentionIsDisabled(t *testing.T) {
	// No pool: a disabled runner must not touch the database at all.
	runner := Runner{Policy: Policy{Enabled: false}}
	if err := runner.Run(context.Background(), nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestRunnerRejectsAnInvalidPolicy(t *testing.T) {
	runner := Runner{Policy: Policy{Enabled: true, RunDays: 0, SessionDays: 7}}
	err := runner.Run(context.Background(), nil)
	if err == nil {
		t.Fatal("Run() accepted a policy without a run window")
	}
}

func TestRunnerReportsEachPassAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	passes := make(chan struct{}, 4)
	runner := Runner{
		Policy:   Policy{Enabled: true, RunDays: 1, SessionDays: 1, BatchSize: 10},
		Interval: time.Hour,
		OnResult: func(Result, error) { passes <- struct{}{} },
	}
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, nil) }()

	select {
	case <-passes:
	case <-time.After(2 * time.Second):
		t.Fatal("the first retention pass never ran")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() ignored cancellation")
	}
}
