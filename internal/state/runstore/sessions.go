// Levier — runstore
//
// Split from store.go (P8R.3).
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EnsureSession creates a session if absent and validates its ownership.
func (s *Store) EnsureSession(ctx context.Context, sessionID, appID, tenantID string) (Session, error) {
	if s == nil || s.pool == nil {
		return Session{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || appID == "" {
		return Session{}, fmt.Errorf("%w: session_id and app_id are required", ErrInvalidRun)
	}
	if tenantID == "" {
		tenantID = DefaultTenantID
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (session_id, app_id, tenant_id, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', now(), now())
		ON CONFLICT (session_id) DO NOTHING
	`, sessionID, appID, tenantID); err != nil {
		return Session{}, fmt.Errorf("ensure session: %w", err)
	}
	session, err := s.GetSession(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	if session.AppID != appID || session.TenantID != tenantID {
		return Session{}, ErrSessionConflict
	}
	if session.Status == "expired" {
		return Session{}, ErrSessionClosed
	}
	return session, nil
}

const sessionColumns = `
	session_id, app_id, tenant_id, status, current_run_id, last_daemon_id,
	created_at, updated_at, expires_at`

// SetSessionDaemon records which daemon currently holds a session's state.
//
// Session content lives on the runtime, so this is what makes the next run land
// on the daemon that has the conversation instead of an empty one.
func (s *Store) SetSessionDaemon(ctx context.Context, sessionID, daemonID string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || daemonID == "" {
		return fmt.Errorf("%w: session_id and daemon_id are required", ErrInvalidRun)
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET last_daemon_id = $2, updated_at = now()
		WHERE session_id = $1
	`, sessionID, daemonID); err != nil {
		return fmt.Errorf("set session daemon: %w", err)
	}
	return nil
}

// AcquireSessionRun makes runID the single active run of sessionID.
//
// The sessions.current_run_id column is a lease: a session may have only one
// run in flight at a time. Two runs of the same session writing the same
// conversation concurrently would not merge into one history, they would branch
// it, so the second run must wait instead of starting on top of the first.
//
// The check and the write run in one transaction with the session row locked,
// which makes this a compare-and-swap: concurrent callers serialize on the row
// and exactly one wins while the current holder is still active. A holder that
// has already finished (any terminal status) does not block the next run, so a
// crashed or completed run never wedges its session.
//
// It returns false when another active run still holds the session; the caller
// must keep its run queued and retry later.
func (s *Store) AcquireSessionRun(ctx context.Context, sessionID, runID string) (bool, error) {
	if s == nil || s.pool == nil {
		return false, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || runID == "" {
		return false, fmt.Errorf("%w: session_id and run_id are required", ErrInvalidRun)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("acquire session run: begin: %w", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	var current string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(current_run_id, '')
		FROM sessions
		WHERE session_id = $1
		FOR UPDATE
	`, sessionID).Scan(&current); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrSessionNotFound
		}
		return false, fmt.Errorf("acquire session run: lock session: %w", err)
	}
	if current != "" && current != runID {
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM runs
				WHERE run_id = $1
				  AND status IN ('queued', 'assigned', 'running', 'waiting')
			)
		`, current).Scan(&active); err != nil {
			return false, fmt.Errorf("acquire session run: check holder: %w", err)
		}
		if active {
			return false, nil
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sessions
		SET current_run_id = $2, updated_at = now()
		WHERE session_id = $1
	`, sessionID, runID); err != nil {
		return false, fmt.Errorf("acquire session run: update: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("acquire session run: commit: %w", err)
	}
	return true, nil
}

// ReleaseSessionRun frees a session's lease when runID still holds it.
//
// It is idempotent and safe to call for a run that never held the lease. A
// missing release is not fatal: AcquireSessionRun reclaims the lease once the
// holder is terminal. Releasing keeps current_run_id honest for readers.
func (s *Store) ReleaseSessionRun(ctx context.Context, sessionID, runID string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || runID == "" {
		return fmt.Errorf("%w: session_id and run_id are required", ErrInvalidRun)
	}
	if _, err := s.pool.Exec(ctx, `
		UPDATE sessions
		SET current_run_id = NULL, updated_at = now()
		WHERE session_id = $1 AND current_run_id = $2
	`, sessionID, runID); err != nil {
		return fmt.Errorf("release session run: %w", err)
	}
	return nil
}

// GetSession returns one longterm session.
func (s *Store) GetSession(ctx context.Context, sessionID string) (Session, error) {
	if s == nil || s.pool == nil {
		return Session{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" {
		return Session{}, fmt.Errorf("runstore: session_id is required")
	}
	session, err := scanSession(s.pool.QueryRow(ctx, `
		SELECT `+sessionColumns+`
		FROM sessions
		WHERE session_id = $1
	`, sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrSessionNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session: %w", err)
	}
	return session, nil
}

// ListSessions returns sessions owned by one app in a tenant.
func (s *Store) ListSessions(ctx context.Context, appID, tenantID string, limit int) ([]Session, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runstore: postgres pool is nil")
	}
	if appID == "" {
		return nil, fmt.Errorf("%w: app_id is required", ErrInvalidRun)
	}
	if tenantID == "" {
		tenantID = DefaultTenantID
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+sessionColumns+`
		FROM sessions
		WHERE app_id = $1 AND tenant_id = $2
		ORDER BY updated_at DESC, session_id DESC
		LIMIT $3
	`, appID, tenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	sessions := make([]Session, 0, limit)
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("list sessions: scan: %w", err)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions: rows: %w", err)
	}
	return sessions, nil
}

// CloseSession marks a session expired when it has no active runs.
func (s *Store) CloseSession(ctx context.Context, sessionID, appID, tenantID string) (Session, error) {
	if s == nil || s.pool == nil {
		return Session{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" || appID == "" {
		return Session{}, fmt.Errorf("%w: session_id and app_id are required", ErrInvalidRun)
	}
	if tenantID == "" {
		tenantID = DefaultTenantID
	}
	session, err := scanSession(s.pool.QueryRow(ctx, `
		UPDATE sessions s
		SET status = 'expired',
		    expires_at = now(),
		    updated_at = now()
		WHERE s.session_id = $1
		  AND s.app_id = $2
		  AND s.tenant_id = $3
		  AND s.status <> 'expired'
		  AND NOT EXISTS (
		    SELECT 1
		    FROM runs r
		    WHERE r.session_id = s.session_id
		      AND r.status IN ('queued', 'assigned', 'running', 'waiting')
		  )
		RETURNING `+sessionColumns,
		sessionID, appID, tenantID,
	))
	if err == nil {
		return session, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Session{}, fmt.Errorf("close session: %w", err)
	}

	current, getErr := s.GetSession(ctx, sessionID)
	if errors.Is(getErr, ErrSessionNotFound) {
		return Session{}, ErrSessionNotFound
	}
	if getErr != nil {
		return Session{}, getErr
	}
	if current.AppID != appID || current.TenantID != tenantID {
		return Session{}, ErrSessionNotFound
	}
	if current.Status == "expired" {
		return current, nil
	}
	var active bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM runs
			WHERE session_id = $1
			  AND status IN ('queued', 'assigned', 'running', 'waiting')
		)
	`, sessionID).Scan(&active); err != nil {
		return Session{}, fmt.Errorf("close session: check active runs: %w", err)
	}
	if active {
		return Session{}, ErrSessionActive
	}
	return Session{}, fmt.Errorf("close session: concurrent update")
}

func scanSession(row pgx.Row) (Session, error) {
	var session Session
	var currentRunID pgtype.Text
	var expiresAt pgtype.Timestamptz
	if err := row.Scan(
		&session.SessionID,
		&session.AppID,
		&session.TenantID,
		&session.Status,
		&currentRunID,
		&session.LastDaemonID,
		&session.CreatedAt,
		&session.UpdatedAt,
		&expiresAt,
	); err != nil {
		return Session{}, err
	}
	if currentRunID.Valid {
		session.CurrentRunID = currentRunID.String
	}
	if expiresAt.Valid {
		value := expiresAt.Time
		session.ExpiresAt = &value
	}
	return session, nil
}

// ListSessionEvents returns session events across runs in stable order.
func (s *Store) ListSessionEvents(
	ctx context.Context,
	sessionID string,
	afterAttempt int32,
	afterSeq int64,
	limit int,
) ([]Event, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runstore: postgres pool is nil")
	}
	if sessionID == "" {
		return nil, fmt.Errorf("%w: session_id is required", ErrInvalidEvent)
	}
	if afterAttempt < 0 || afterSeq < 0 {
		return nil, fmt.Errorf("%w: after values must be non-negative", ErrInvalidEvent)
	}
	limit = eventLimit(limit)
	rows, err := s.pool.Query(ctx, `
		SELECT e.run_id, e.attempt, e.seq, e.source, e.type, e.name, e.schema_version, e.payload, e.ts_ms
		FROM run_events e
		JOIN runs r ON r.run_id = e.run_id
		WHERE r.session_id = $1
		  AND (e.attempt > $2 OR (e.attempt = $2 AND e.seq > $3))
		ORDER BY r.created_at, r.run_id, e.attempt, e.seq
		LIMIT $4
	`, sessionID, afterAttempt, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("list session events: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0, limit)
	for rows.Next() {
		var event Event
		if err := rows.Scan(
			&event.RunID,
			&event.Attempt,
			&event.Seq,
			&event.Source,
			&event.Type,
			&event.Name,
			&event.SchemaVersion,
			&event.Payload,
			&event.TSMs,
		); err != nil {
			return nil, fmt.Errorf("list session events: scan: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list session events: %w", err)
	}
	return events, nil
}
