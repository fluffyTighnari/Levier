// Levier — runstore
//
// Run counting for quota decisions.
//
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"fmt"
	"time"
)

// CountActiveRuns returns how many runs of one App are not terminal yet.
//
// "Active" is the same set the reaper and the App Gateway treat as in flight:
// queued, assigned, running, and waiting. A paused run still holds a slot, which
// is what a concurrency quota is meant to bound.
func (s *Store) CountActiveRuns(ctx context.Context, tenantID, appID string) (int, error) {
	if s == nil || s.pool == nil {
		return 0, fmt.Errorf("runstore: postgres pool is nil")
	}
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM runs
		WHERE tenant_id = $1 AND app_id = $2
		  AND status IN ('queued', 'assigned', 'running', 'waiting')
	`, tenantID, appID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("runstore: count active runs: %w", err)
	}
	return count, nil
}

// CountRunsSince returns how many runs one App created at or after since.
func (s *Store) CountRunsSince(
	ctx context.Context,
	tenantID, appID string,
	since time.Time,
) (int, error) {
	if s == nil || s.pool == nil {
		return 0, fmt.Errorf("runstore: postgres pool is nil")
	}
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM runs
		WHERE tenant_id = $1 AND app_id = $2 AND created_at >= $3
	`, tenantID, appID, since).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("runstore: count recent runs: %w", err)
	}
	return count, nil
}
