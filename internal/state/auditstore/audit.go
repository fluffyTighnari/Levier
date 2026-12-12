// Levier — durable operator audit log.
//
// Copyright 2026 The Levier Authors.
package auditstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

// Entry is one durable admin action record.
type Entry struct {
	ID            string         `json:"id"`
	At            time.Time      `json:"at"`
	ActorIP       string         `json:"actor_ip,omitempty"`
	ActorNickname string         `json:"actor_nickname,omitempty"`
	Action        string         `json:"action"`
	TargetType    string         `json:"target_type,omitempty"`
	TargetID      string         `json:"target_id,omitempty"`
	RequestID     string         `json:"request_id,omitempty"`
	Detail        map[string]any `json:"detail,omitempty"`
}

// Filter selects audit entries, newest first.
type Filter struct {
	Action     string
	TargetType string
	TargetID   string
	Actor      string
	Since      time.Time
	Limit      int
}

// Store persists audit entries in PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// New returns an audit store.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Append writes one audit entry.
func (s *Store) Append(ctx context.Context, entry Entry) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("auditstore: postgres pool is nil")
	}
	action := strings.TrimSpace(entry.Action)
	if action == "" {
		return fmt.Errorf("auditstore: action is required")
	}
	if entry.ID == "" {
		entry.ID = "audit_" + id.New()
	}
	detail := entry.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("auditstore: encode detail: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_log
			(id, at, actor_ip, actor_nickname, action, target_type, target_id, request_id, detail_json)
		VALUES ($1, COALESCE($2, now()), $3, $4, $5, $6, $7, $8, $9::jsonb)
	`, entry.ID, nullableTime(entry.At), entry.ActorIP, entry.ActorNickname,
		action, entry.TargetType, entry.TargetID, entry.RequestID, string(encoded))
	if err != nil {
		return fmt.Errorf("auditstore: append: %w", err)
	}
	return nil
}

// List returns matching entries newest first.
func (s *Store) List(ctx context.Context, filter Filter) ([]Entry, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("auditstore: postgres pool is nil")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	where := []string{"TRUE"}
	args := make([]any, 0, 6)
	if value := strings.TrimSpace(filter.Action); value != "" {
		args = append(args, "%"+value+"%")
		where = append(where, fmt.Sprintf("action ILIKE $%d", len(args)))
	}
	if value := strings.TrimSpace(filter.TargetType); value != "" {
		args = append(args, value)
		where = append(where, fmt.Sprintf("target_type = $%d", len(args)))
	}
	if value := strings.TrimSpace(filter.TargetID); value != "" {
		args = append(args, value)
		where = append(where, fmt.Sprintf("target_id = $%d", len(args)))
	}
	if value := strings.TrimSpace(filter.Actor); value != "" {
		args = append(args, "%"+value+"%")
		where = append(where, fmt.Sprintf("(actor_nickname ILIKE $%d OR actor_ip = $%d)", len(args), len(args)))
	}
	if !filter.Since.IsZero() {
		args = append(args, filter.Since)
		where = append(where, fmt.Sprintf("at >= $%d", len(args)))
	}
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, `
		SELECT id, at, actor_ip, actor_nickname, action, target_type, target_id, request_id, detail_json
		FROM audit_log
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY at DESC, id DESC
		LIMIT $`+fmt.Sprint(len(args)),
		args...)
	if err != nil {
		return nil, fmt.Errorf("auditstore: list: %w", err)
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		var entry Entry
		var detail []byte
		if err := rows.Scan(
			&entry.ID, &entry.At, &entry.ActorIP, &entry.ActorNickname,
			&entry.Action, &entry.TargetType, &entry.TargetID, &entry.RequestID, &detail,
		); err != nil {
			return nil, fmt.Errorf("auditstore: scan: %w", err)
		}
		if len(detail) > 0 {
			_ = json.Unmarshal(detail, &entry.Detail)
		}
		if entry.Detail == nil {
			entry.Detail = map[string]any{}
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("auditstore: rows: %w", err)
	}
	return entries, nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}
