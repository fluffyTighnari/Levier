// Levier — internal/ops/maintenance
//
// Periodic retention.
//
// Copyright 2026 The Levier Authors.
package maintenance

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultRunInterval is how often retention runs when it is enabled and no
// interval is configured.
const DefaultRunInterval = time.Hour

// Runner repeatedly applies a retention policy.
type Runner struct {
	Policy   Policy
	Interval time.Duration
	// OnResult is called after each pass; it must not block.
	OnResult func(Result, error)
}

// Run applies the policy until ctx is cancelled.
//
// Retention used to be a manual verb, which meant sessions and terminal runs
// grew without bound in any deployment that never remembered to run it. A ticker
// makes "expires" true by default once retention is enabled.
func (r Runner) Run(ctx context.Context, pool *pgxpool.Pool) error {
	interval := r.Interval
	if interval <= 0 {
		interval = DefaultRunInterval
	}
	if !r.Policy.Enabled {
		return nil
	}
	if _, err := r.Policy.Normalize(); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		result, err := Prune(ctx, pool, r.Policy, true)
		r.report(result, err)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (r Runner) report(result Result, err error) {
	if r.OnResult == nil {
		return
	}
	r.OnResult(result, err)
}
