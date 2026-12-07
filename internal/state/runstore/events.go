// Levier — runstore
//
// Split from store.go (P8R.3).
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// MWSeqBase is the first seq reserved for middleware-generated events.
const MWSeqBase int64 = 1 << 62

// EventGapWindow is the maximum accepted out-of-order seq gap.
const EventGapWindow int64 = 16

// AppendEvent inserts one event idempotently and advances the run projection.
// It validates the run lease epoch and reports out-of-window sequence gaps.
func (s *Store) AppendEvent(ctx context.Context, event Event) (AppendResult, error) {
	if s == nil || s.pool == nil {
		return AppendResult{}, fmt.Errorf("runstore: postgres pool is nil")
	}
	normalized, err := normalizeEvent(event)
	if err != nil {
		return AppendResult{}, err
	}

	// One statement instead of begin/lock/insert/update/commit.
	//
	// The four round trips were the whole cost of appending an event: at ~1ms per
	// trip this path measured 4-6ms per event, which is what capped the control
	// plane before the event loop even mattered. The CTE chain keeps every
	// guarantee the transaction gave — the row lock still serializes writers for
	// one run, the lease epoch is still checked under that lock, and the sequence
	// watermark still only moves forward — but a single statement is atomic on its
	// own, so it needs no explicit transaction.
	var leaseEpoch int64
	var lastAttempt int
	var lastSeq int64
	var inserted int64
	var found int64
	err = s.pool.QueryRow(ctx, `
		WITH target AS (
			SELECT lease_epoch, last_event_attempt, last_event_seq
			FROM runs
			WHERE run_id = $1
			FOR UPDATE
		), written AS (
			INSERT INTO run_events (run_id, attempt, seq, source, type, name, schema_version, payload, ts_ms)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9
			WHERE EXISTS (SELECT 1 FROM target WHERE target.lease_epoch = $10)
			ON CONFLICT (run_id, attempt, seq) DO NOTHING
			RETURNING 1
		), bumped AS (
			UPDATE runs r
			SET last_event_attempt = $2,
			    last_event_seq = $3,
			    updated_at = now()
			WHERE r.run_id = $1
			  AND $11 = 'daemon'
			  AND EXISTS (SELECT 1 FROM written)
			  AND ($2 > (SELECT last_event_attempt FROM target)
			       OR ($2 = (SELECT last_event_attempt FROM target)
			           AND $3 > (SELECT last_event_seq FROM target)))
			RETURNING 1
		)
		SELECT
			COALESCE((SELECT lease_epoch FROM target), 0),
			COALESCE((SELECT last_event_attempt FROM target), 0),
			COALESCE((SELECT last_event_seq FROM target), 0),
			COALESCE((SELECT count(*) FROM written), 0),
			(SELECT count(*) FROM target)
	`, normalized.RunID, normalized.Attempt, normalized.Seq, normalized.Source,
		normalized.Type, normalized.Name, normalized.SchemaVersion, normalized.Payload,
		normalized.TSMs, normalized.LeaseEpoch, normalized.Source,
	).Scan(&leaseEpoch, &lastAttempt, &lastSeq, &inserted, &found)
	if err != nil {
		return AppendResult{}, fmt.Errorf("append event: %w", err)
	}
	// A run's lease_epoch may legitimately be 0, so presence is the row count and
	// not a sentinel value.
	if found == 0 {
		return AppendResult{}, ErrRunNotFound
	}
	if normalized.LeaseEpoch != leaseEpoch {
		return AppendResult{Stale: true}, nil
	}

	result := AppendResult{Inserted: inserted > 0}
	if result.Inserted && normalized.Attempt == lastAttempt && normalized.Seq > lastSeq+1 {
		result.GapSize = normalized.Seq - lastSeq - 1
		result.Gap = result.GapSize > EventGapWindow
	}
	return result, nil
}

func eventLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	if limit > 1000 {
		return 1000
	}
	return limit
}

// ListEvents returns persisted events after (afterAttempt, afterSeq).
func (s *Store) ListEvents(
	ctx context.Context,
	runID string,
	afterAttempt int32,
	afterSeq int64,
	limit int,
) ([]Event, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runstore: postgres pool is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("%w: run_id is required", ErrInvalidEvent)
	}
	if afterAttempt < 0 || afterSeq < 0 {
		return nil, fmt.Errorf("%w: after values must be non-negative", ErrInvalidEvent)
	}
	limit = eventLimit(limit)
	rows, err := s.pool.Query(ctx, `
		SELECT run_id, attempt, seq, source, type, name, schema_version, payload, ts_ms
		FROM run_events
		WHERE run_id = $1
		  AND (attempt > $2 OR (attempt = $2 AND seq > $3))
		ORDER BY attempt, seq
		LIMIT $4
	`, runID, afterAttempt, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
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
			return nil, fmt.Errorf("list events: scan: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	return events, nil
}

func normalizeEvent(event Event) (Event, error) {
	if event.Ephemeral {
		return Event{}, ErrEphemeralEvent
	}
	if event.RunID == "" {
		return Event{}, fmt.Errorf("%w: run_id is required", ErrInvalidEvent)
	}
	if event.Attempt < 1 {
		return Event{}, fmt.Errorf("%w: attempt must be >= 1", ErrInvalidEvent)
	}
	if event.Seq < 1 {
		return Event{}, fmt.Errorf("%w: seq must be >= 1", ErrInvalidEvent)
	}
	if event.LeaseEpoch < 0 {
		return Event{}, fmt.Errorf("%w: lease_epoch must not be negative", ErrInvalidEvent)
	}
	if event.Source != "daemon" && event.Source != "mw" {
		return Event{}, fmt.Errorf("%w: source must be daemon or mw", ErrInvalidEvent)
	}
	if event.Source == "daemon" && event.Seq >= MWSeqBase {
		return Event{}, fmt.Errorf("%w: daemon seq must be below %d", ErrInvalidEvent, MWSeqBase)
	}
	if event.Source == "mw" && event.Seq < MWSeqBase {
		return Event{}, fmt.Errorf("%w: mw seq must be at least %d", ErrInvalidEvent, MWSeqBase)
	}
	if event.Type == "" {
		return Event{}, fmt.Errorf("%w: type is required", ErrInvalidEvent)
	}
	if event.Type == "CUSTOM" && event.Name == "" {
		return Event{}, fmt.Errorf("%w: custom event name is required", ErrInvalidEvent)
	}
	if event.Type != "CUSTOM" && (event.Name != "" || event.SchemaVersion != "") {
		return Event{}, fmt.Errorf("%w: event name is only valid for CUSTOM events", ErrInvalidEvent)
	}
	var err error
	event.Payload, err = normalizeJSON(event.Payload)
	if err != nil {
		return Event{}, fmt.Errorf("%w: payload: %v", ErrInvalidEvent, err)
	}
	if event.TSMs <= 0 {
		event.TSMs = time.Now().UnixMilli()
	}
	return event, nil
}

func normalizeJSON(value json.RawMessage) (json.RawMessage, error) {
	if len(value) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("invalid JSON")
	}
	return value, nil
}
