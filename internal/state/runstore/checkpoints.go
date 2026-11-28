// Levier - run-scoped checkpoint persistence.
// Copyright 2026 The Levier Authors.

package runstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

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
