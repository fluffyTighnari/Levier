// Levier — internal/ops/quota
//
// Run admission control.
//
// Copyright 2026 The Levier Authors.
package quota

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrExceeded reports that an App may not start another run right now.
var ErrExceeded = errors.New("run quota exceeded")

// Counter counts the runs a quota decision depends on.
type Counter interface {
	CountActiveRuns(ctx context.Context, tenantID, appID string) (int, error)
	CountRunsSince(ctx context.Context, tenantID, appID string, since time.Time) (int, error)
}

// Limits is the configured ceiling. Zero means "no limit" for that dimension.
type Limits struct {
	MaxConcurrentRuns int
	RunsPerMinute     int
}

// Policy enforces per-App limits on top of a Counter.
//
// It is deliberately per App rather than per tenant: an App is the thing that
// consumes capacity, and a tenant limit would let one noisy App starve the rest.
type Policy struct {
	counter Counter
	limits  Limits
	now     func() time.Time
}

// New returns a policy. A nil counter or empty limits make it a no-op, so a
// deployment that does not configure quotas keeps admitting runs.
func New(counter Counter, limits Limits) *Policy {
	return &Policy{counter: counter, limits: limits, now: time.Now}
}

// Enabled reports whether any limit is configured.
func (p *Policy) Enabled() bool {
	return p != nil && p.counter != nil &&
		(p.limits.MaxConcurrentRuns > 0 || p.limits.RunsPerMinute > 0)
}

// AllowRun implements the App HTTP admission hook.
func (p *Policy) AllowRun(ctx context.Context, tenantID, appID string) error {
	if !p.Enabled() {
		return nil
	}
	if p.limits.MaxConcurrentRuns > 0 {
		active, err := p.counter.CountActiveRuns(ctx, tenantID, appID)
		if err != nil {
			return fmt.Errorf("quota: count active runs: %w", err)
		}
		if active >= p.limits.MaxConcurrentRuns {
			return fmt.Errorf(
				"%w: app has %d active runs, the limit is %d",
				ErrExceeded, active, p.limits.MaxConcurrentRuns,
			)
		}
	}
	if p.limits.RunsPerMinute > 0 {
		since := p.now().Add(-time.Minute)
		recent, err := p.counter.CountRunsSince(ctx, tenantID, appID, since)
		if err != nil {
			return fmt.Errorf("quota: count recent runs: %w", err)
		}
		if recent >= p.limits.RunsPerMinute {
			return fmt.Errorf(
				"%w: app started %d runs in the last minute, the limit is %d",
				ErrExceeded, recent, p.limits.RunsPerMinute,
			)
		}
	}
	return nil
}
