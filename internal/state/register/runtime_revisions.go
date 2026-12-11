// Levier — immutable Runtime revision metadata.
//
// Snapshot bytes live on the workspace volume. PostgreSQL stores only the
// content hash, manifest summary, status, and actor metadata needed to list,
// diff, and activate revisions.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

const (
	// RuntimeRevisionDraft is a snapshot that has not been activated.
	RuntimeRevisionDraft = "draft"
	// RuntimeRevisionActive is the revision currently selected for the Runtime.
	RuntimeRevisionActive = "active"
	// RuntimeRevisionSuperseded is a revision that was active before another
	// revision replaced it. It remains immutable and can be activated again.
	RuntimeRevisionSuperseded = "superseded"
)

// ErrRuntimeRevisionNotFound reports an unknown revision for a Runtime.
var ErrRuntimeRevisionNotFound = errors.New("register: runtime revision not found")

// RuntimeRevision is one immutable workspace snapshot.
type RuntimeRevision struct {
	RevisionID  string          `json:"revision_id"`
	RuntimeName string          `json:"runtime_name"`
	ParentID    string          `json:"parent_id,omitempty"`
	SourceHash  string          `json:"source_hash"`
	SourcePath  string          `json:"source_path"`
	Manifest    json.RawMessage `json:"manifest"`
	Message     string          `json:"message,omitempty"`
	FileCount   int             `json:"file_count"`
	TotalBytes  int64           `json:"total_bytes"`
	Status      string          `json:"status"`
	CreatedAt   time.Time       `json:"created_at"`
	CreatedBy   string          `json:"created_by,omitempty"`
	AppliedAt   *time.Time      `json:"applied_at,omitempty"`
	AppliedBy   string          `json:"applied_by,omitempty"`
}

// RuntimeRevisionInput is the metadata persisted for a new snapshot.
type RuntimeRevisionInput struct {
	RuntimeName string
	ParentID    string
	SourceHash  string
	SourcePath  string
	Manifest    json.RawMessage
	Message     string
	FileCount   int
	TotalBytes  int64
	CreatedBy   string
}

const runtimeRevisionColumns = `
	revision_id, runtime_name, COALESCE(parent_id, ''), source_hash, source_path,
	manifest_json, message, file_count, total_bytes, status, created_at, created_by,
	applied_at, applied_by`

// CreateRuntimeRevision records one immutable snapshot. Reusing a source hash
// creates a distinct revision row, which lets operators name the same tree in
// different drafts without duplicating snapshot bytes.
func (r *Registry) CreateRuntimeRevision(ctx context.Context, input RuntimeRevisionInput) (RuntimeRevision, error) {
	if r == nil || r.pool == nil {
		return RuntimeRevision{}, fmt.Errorf("register: postgres pool is nil")
	}
	input.RuntimeName = strings.TrimSpace(input.RuntimeName)
	input.ParentID = strings.TrimSpace(input.ParentID)
	input.SourceHash = strings.TrimSpace(input.SourceHash)
	input.SourcePath = strings.TrimSpace(input.SourcePath)
	input.CreatedBy = strings.TrimSpace(input.CreatedBy)
	input.Message = strings.TrimSpace(input.Message)
	if input.RuntimeName == "" || input.SourceHash == "" || input.SourcePath == "" {
		return RuntimeRevision{}, fmt.Errorf("register: runtime_name, source_hash, and source_path are required")
	}
	if input.FileCount < 0 || input.TotalBytes < 0 {
		return RuntimeRevision{}, fmt.Errorf("register: revision counts must not be negative")
	}
	if len(input.Manifest) == 0 {
		input.Manifest = json.RawMessage(`{}`)
	}
	if input.ParentID != "" {
		var parentRuntime string
		err := r.pool.QueryRow(ctx,
			`SELECT runtime_name FROM runtime_revisions WHERE revision_id = $1`,
			input.ParentID,
		).Scan(&parentRuntime)
		if errors.Is(err, pgx.ErrNoRows) {
			return RuntimeRevision{}, fmt.Errorf("register: parent revision %q not found", input.ParentID)
		}
		if err != nil {
			return RuntimeRevision{}, fmt.Errorf("get parent revision: %w", err)
		}
		if parentRuntime != input.RuntimeName {
			return RuntimeRevision{}, fmt.Errorf("register: parent revision belongs to another runtime")
		}
	}
	now := time.Now().UTC()
	revision, err := scanRuntimeRevision(r.pool.QueryRow(ctx, `
		INSERT INTO runtime_revisions (
			revision_id, runtime_name, parent_id, source_hash, source_path,
			manifest_json, message, file_count, total_bytes, status, created_at, created_by
		) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6::jsonb, $7, $8, $9, 'draft', $10, $11)
		RETURNING `+runtimeRevisionColumns,
		"rev_"+id.New(), input.RuntimeName, input.ParentID, input.SourceHash,
		input.SourcePath, string(input.Manifest), input.Message, input.FileCount,
		input.TotalBytes, now, input.CreatedBy,
	))
	if err != nil {
		return RuntimeRevision{}, fmt.Errorf("create runtime revision: %w", err)
	}
	return revision, nil
}

// GetRuntimeRevision returns one revision scoped to a Runtime.
func (r *Registry) GetRuntimeRevision(ctx context.Context, runtimeName, revisionID string) (RuntimeRevision, error) {
	if r == nil || r.pool == nil {
		return RuntimeRevision{}, fmt.Errorf("register: postgres pool is nil")
	}
	revision, err := scanRuntimeRevision(r.pool.QueryRow(ctx, `
		SELECT `+runtimeRevisionColumns+`
		FROM runtime_revisions
		WHERE runtime_name = $1 AND revision_id = $2
	`, strings.TrimSpace(runtimeName), strings.TrimSpace(revisionID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRevision{}, ErrRuntimeRevisionNotFound
	}
	if err != nil {
		return RuntimeRevision{}, fmt.Errorf("get runtime revision: %w", err)
	}
	return revision, nil
}

// ListRuntimeRevisions returns newest revisions first.
func (r *Registry) ListRuntimeRevisions(ctx context.Context, runtimeName string, limit int) ([]RuntimeRevision, error) {
	if r == nil || r.pool == nil {
		return nil, fmt.Errorf("register: postgres pool is nil")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+runtimeRevisionColumns+`
		FROM runtime_revisions
		WHERE runtime_name = $1
		ORDER BY created_at DESC, revision_id DESC
		LIMIT $2
	`, strings.TrimSpace(runtimeName), limit)
	if err != nil {
		return nil, fmt.Errorf("list runtime revisions: %w", err)
	}
	defer rows.Close()
	revisions := make([]RuntimeRevision, 0)
	for rows.Next() {
		revision, err := scanRuntimeRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("list runtime revisions: scan: %w", err)
		}
		revisions = append(revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list runtime revisions: rows: %w", err)
	}
	return revisions, nil
}

// GetActiveRuntimeRevision returns the currently selected revision, if any.
func (r *Registry) GetActiveRuntimeRevision(ctx context.Context, runtimeName string) (RuntimeRevision, error) {
	if r == nil || r.pool == nil {
		return RuntimeRevision{}, fmt.Errorf("register: postgres pool is nil")
	}
	revision, err := scanRuntimeRevision(r.pool.QueryRow(ctx, `
		SELECT `+runtimeRevisionColumns+`
		FROM runtime_revisions
		WHERE runtime_name = $1 AND status = 'active'
	`, strings.TrimSpace(runtimeName)))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRevision{}, ErrRuntimeRevisionNotFound
	}
	if err != nil {
		return RuntimeRevision{}, fmt.Errorf("get active runtime revision: %w", err)
	}
	return revision, nil
}

// ActivateRuntimeRevision switches the active revision marker. It does not
// copy files or restart a process; those are separate, locally approved steps.
// The previous active revision id is returned for auditing (empty when the
// target was already active).
func (r *Registry) ActivateRuntimeRevision(ctx context.Context, runtimeName, revisionID, actor string) (RuntimeRevision, string, error) {
	if r == nil || r.pool == nil {
		return RuntimeRevision{}, "", fmt.Errorf("register: postgres pool is nil")
	}
	runtimeName = strings.TrimSpace(runtimeName)
	revisionID = strings.TrimSpace(revisionID)
	actor = strings.TrimSpace(actor)
	if runtimeName == "" || revisionID == "" {
		return RuntimeRevision{}, "", fmt.Errorf("register: runtime_name and revision_id are required")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RuntimeRevision{}, "", fmt.Errorf("activate revision: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	rows, err := tx.Query(ctx, `
		SELECT revision_id, status
		FROM runtime_revisions
		WHERE runtime_name = $1
		FOR UPDATE
	`, runtimeName)
	if err != nil {
		return RuntimeRevision{}, "", fmt.Errorf("activate revision: lock: %w", err)
	}
	targetStatus := ""
	previous := ""
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			rows.Close()
			return RuntimeRevision{}, "", fmt.Errorf("activate revision: scan: %w", err)
		}
		if id == revisionID {
			targetStatus = status
		}
		if status == RuntimeRevisionActive && id != revisionID {
			previous = id
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return RuntimeRevision{}, "", fmt.Errorf("activate revision: rows: %w", err)
	}
	if targetStatus == "" {
		return RuntimeRevision{}, "", ErrRuntimeRevisionNotFound
	}
	if targetStatus == RuntimeRevisionActive {
		revision, err := r.GetRuntimeRevision(ctx, runtimeName, revisionID)
		return revision, "", err
	}
	if previous != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_revisions
			SET status = 'superseded'
			WHERE runtime_name = $1 AND status = 'active'
		`, runtimeName); err != nil {
			return RuntimeRevision{}, "", fmt.Errorf("activate revision: demote previous: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runtime_revisions
		SET status = 'active', applied_at = now(), applied_by = $3
		WHERE runtime_name = $1 AND revision_id = $2
	`, runtimeName, revisionID, actor); err != nil {
		return RuntimeRevision{}, "", fmt.Errorf("activate revision: update target: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeRevision{}, "", fmt.Errorf("activate revision: commit: %w", err)
	}
	revision, err := r.GetRuntimeRevision(ctx, runtimeName, revisionID)
	return revision, previous, err
}

func scanRuntimeRevision(row rowScanner) (RuntimeRevision, error) {
	var revision RuntimeRevision
	var manifest []byte
	err := row.Scan(
		&revision.RevisionID,
		&revision.RuntimeName,
		&revision.ParentID,
		&revision.SourceHash,
		&revision.SourcePath,
		&manifest,
		&revision.Message,
		&revision.FileCount,
		&revision.TotalBytes,
		&revision.Status,
		&revision.CreatedAt,
		&revision.CreatedBy,
		&revision.AppliedAt,
		&revision.AppliedBy,
	)
	if err != nil {
		return RuntimeRevision{}, err
	}
	if len(manifest) == 0 {
		manifest = []byte(`{}`)
	}
	revision.Manifest = json.RawMessage(manifest)
	return revision, nil
}
