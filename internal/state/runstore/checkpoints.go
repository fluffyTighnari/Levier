// Levier - longterm session checkpoint persistence.
// Copyright 2026 The Levier Authors.

package runstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// SaveCheckpoint stores the latest opaque state for one session.
func (s *Store) SaveCheckpoint(ctx context.Context, checkpoint Checkpoint) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runstore: postgres pool is nil")
	}
	if checkpoint.SessionID == "" || checkpoint.AppID == "" || checkpoint.TenantID == "" {
		return fmt.Errorf("%w: session_id, app_id, and tenant_id are required", ErrInvalidRun)
	}
	if len(checkpoint.State) == 0 {
		return fmt.Errorf("%w: checkpoint state is required", ErrInvalidRun)
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (
			session_id, app_id, tenant_id, status, current_run_id,
			checkpoint_blob, event_attempt, event_watermark, created_at, updated_at
		) VALUES (
			$1, $2, $3, 'active', NULLIF($4, ''),
			$5, $6, $7, now(), now()
		)
		ON CONFLICT (session_id) DO UPDATE SET
			current_run_id = EXCLUDED.current_run_id,
			checkpoint_blob = EXCLUDED.checkpoint_blob,
			event_attempt = EXCLUDED.event_attempt,
			event_watermark = EXCLUDED.event_watermark,
			updated_at = now()
		WHERE sessions.app_id = EXCLUDED.app_id
		  AND sessions.tenant_id = EXCLUDED.tenant_id
		  AND sessions.status <> 'expired'
	`, checkpoint.SessionID, checkpoint.AppID, checkpoint.TenantID,
		checkpoint.RunID, checkpoint.State, checkpoint.EventAttempt, checkpoint.EventWatermark)
	if err != nil {
		return fmt.Errorf("save checkpoint: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrCheckpointConflict
	}
	return nil
}

// GetCheckpoint returns the latest checkpoint for one session.
func (s *Store) GetCheckpoint(
	ctx context.Context,
	sessionID, appID, tenantID string,
) (Checkpoint, error) {
	if s == nil || s.pool == nil {
		return Checkpoint{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || appID == "" || tenantID == "" {
		return Checkpoint{}, fmt.Errorf("%w: session_id, app_id, and tenant_id are required", ErrInvalidRun)
	}
	var checkpoint Checkpoint
	var runID pgtype.Text
	err := s.pool.QueryRow(ctx, `
		SELECT session_id, app_id, tenant_id, current_run_id,
		       checkpoint_blob, event_attempt, event_watermark, updated_at
		FROM sessions
		WHERE session_id = $1
		  AND app_id = $2
		  AND tenant_id = $3
		  AND checkpoint_blob IS NOT NULL
	`, sessionID, appID, tenantID).Scan(
		&checkpoint.SessionID,
		&checkpoint.AppID,
		&checkpoint.TenantID,
		&runID,
		&checkpoint.State,
		&checkpoint.EventAttempt,
		&checkpoint.EventWatermark,
		&checkpoint.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Checkpoint{}, ErrCheckpointNotFound
	}
	if err != nil {
		return Checkpoint{}, fmt.Errorf("get checkpoint: %w", err)
	}
	if runID.Valid {
		checkpoint.RunID = runID.String
	}
	return checkpoint, nil
}

// SaveRunCheckpoint stores the latest opaque state on the run row itself.
//
// This is the run-scoped domain: it survives a retry of the same run, but it
// disappears with the run, so no other run can read it. Callers use it when the
// run has no session to attach the state to.
func (s *Store) SaveRunCheckpoint(ctx context.Context, checkpoint Checkpoint) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runstore: postgres pool is nil")
	}
	if checkpoint.RunID == "" {
		return fmt.Errorf("%w: run_id is required", ErrInvalidRun)
	}
	if len(checkpoint.State) == 0 {
		return fmt.Errorf("%w: checkpoint state is required", ErrInvalidRun)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE runs
		SET checkpoint_blob = $2,
		    checkpoint_attempt = $3,
		    checkpoint_watermark = $4,
		    checkpoint_updated_at = now()
		WHERE run_id = $1
	`, checkpoint.RunID, checkpoint.State, checkpoint.EventAttempt, checkpoint.EventWatermark)
	if err != nil {
		return fmt.Errorf("save run checkpoint: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRunNotFound
	}
	return nil
}

// GetRunCheckpoint returns the run-scoped checkpoint for one run.
func (s *Store) GetRunCheckpoint(ctx context.Context, runID string) (Checkpoint, error) {
	if s == nil || s.pool == nil {
		return Checkpoint{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	if runID == "" {
		return Checkpoint{}, fmt.Errorf("%w: run_id is required", ErrInvalidRun)
	}
	var checkpoint Checkpoint
	var sessionID pgtype.Text
	err := s.pool.QueryRow(ctx, `
		SELECT run_id, app_id, tenant_id, session_id,
		       checkpoint_blob, checkpoint_attempt, checkpoint_watermark,
		       COALESCE(checkpoint_updated_at, updated_at)
		FROM runs
		WHERE run_id = $1
		  AND checkpoint_blob IS NOT NULL
	`, runID).Scan(
		&checkpoint.RunID,
		&checkpoint.AppID,
		&checkpoint.TenantID,
		&sessionID,
		&checkpoint.State,
		&checkpoint.EventAttempt,
		&checkpoint.EventWatermark,
		&checkpoint.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Checkpoint{}, ErrCheckpointNotFound
	}
	if err != nil {
		return Checkpoint{}, fmt.Errorf("get run checkpoint: %w", err)
	}
	if sessionID.Valid {
		checkpoint.SessionID = sessionID.String
	}
	return checkpoint, nil
}
