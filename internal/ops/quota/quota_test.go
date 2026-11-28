// Levier — internal/ops/quota
//
// Admission control tests.
//
// Copyright 2026 The Levier Authors.
package quota

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeCounter struct {
	active int
	recent int
	err    error
	since  time.Time
}

func (f *fakeCounter) CountActiveRuns(context.Context, string, string) (int, error) {
	return f.active, f.err
}

func (f *fakeCounter) CountRunsSince(_ context.Context, _, _ string, since time.Time) (int, error) {
	f.since = since
	return f.recent, f.err
}

func TestPolicyWithNoLimitsAdmitsEverything(t *testing.T) {
	counter := &fakeCounter{active: 99, recent: 99}
	policy := New(counter, Limits{})
	if policy.Enabled() {
		t.Fatal("a policy without limits reports itself enabled")
	}
	if err := policy.AllowRun(context.Background(), "t", "app"); err != nil {
		t.Fatalf("AllowRun() error = %v", err)
	}
}

func TestPolicyEnforcesConcurrentRuns(t *testing.T) {
	counter := &fakeCounter{active: 2}
	policy := New(counter, Limits{MaxConcurrentRuns: 2})

	err := policy.AllowRun(context.Background(), "t", "app")
	if !errors.Is(err, ErrExceeded) {
		t.Fatalf("AllowRun() error = %v, want ErrExceeded", err)
	}
	if !strings.Contains(err.Error(), "active runs") {
		t.Fatalf("error = %q, want the active count", err)
	}

	counter.active = 1
	if err := policy.AllowRun(context.Background(), "t", "app"); err != nil {
		t.Fatalf("AllowRun() below the limit error = %v", err)
	}
}

func TestPolicyEnforcesRunsPerMinute(t *testing.T) {
	counter := &fakeCounter{recent: 3}
	policy := New(counter, Limits{RunsPerMinute: 3})
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	policy.now = func() time.Time { return now }

	err := policy.AllowRun(context.Background(), "t", "app")
	if !errors.Is(err, ErrExceeded) {
		t.Fatalf("AllowRun() error = %v, want ErrExceeded", err)
	}
	if want := now.Add(-time.Minute); !counter.since.Equal(want) {
		t.Fatalf("window start = %s, want %s", counter.since, want)
	}
}

func TestPolicySurfacesCounterErrors(t *testing.T) {
	broken := &fakeCounter{err: errors.New("database down")}
	policy := New(broken, Limits{MaxConcurrentRuns: 1})

	err := policy.AllowRun(context.Background(), "t", "app")
	if err == nil || errors.Is(err, ErrExceeded) {
		// A broken counter must not look like a quota refusal: that would hide an
		// outage behind a 429.
		t.Fatalf("AllowRun() error = %v, want a wrapped counter error", err)
	}
}
