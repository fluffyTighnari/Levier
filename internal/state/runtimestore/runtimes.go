// Levier — canonical Runtime identity and workspace binding.
//
// A Runtime is one identity, one workspace, and one or more execution
// placements. This store owns the identity row; file contents live in the
// workspace manager, and revision metadata lives in the register package.
//
// Copyright 2026 The Levier Authors.
package runtimestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

const (
	// SourceManaged is a Runtime created and owned by the control plane.
	SourceManaged = "managed"
	// SourceExternal is a Runtime observed from a runner, binding, or daemon.
	SourceExternal = "external"
	// SourceBuiltin is an image-backed reference Runtime.
	SourceBuiltin = "builtin"

	// ExecutionRunner runs on a registered host runner.
	ExecutionRunner = "runner"
	// ExecutionContainer runs in a control-plane managed container.
	ExecutionContainer = "container"
	// ExecutionBuiltin runs as a packaged image with no editable workspace.
	ExecutionBuiltin = "builtin"

	// WorkspaceManagedRoot is the shared managed workspace root.
	WorkspaceManagedRoot = "managed-root"
	// WorkspaceHostPath is an adopted host or mounted directory.
	WorkspaceHostPath = "host-path"
	// WorkspaceRunnerPath is a workspace owned by a registered runner.
	WorkspaceRunnerPath = "runner-path"
)

var (
	// ErrRuntimeNotFound reports an unknown Runtime identity.
	ErrRuntimeNotFound = errors.New("runtimestore: runtime not found")
	// ErrRuntimeExists reports a duplicate case-insensitive Runtime name.
	ErrRuntimeExists = errors.New("runtimestore: runtime already exists")
	// ErrInvalidRuntime reports invalid Runtime metadata.
	ErrInvalidRuntime = errors.New("runtimestore: invalid runtime")
)

// Runtime is one canonical Runtime identity with its workspace binding.
type Runtime struct {
	RuntimeName       string            `json:"runtime_name"`
	DisplayName       string            `json:"display_name"`
	Description       string            `json:"description,omitempty"`
	SourceKind        string            `json:"source_kind"`
	ExecutionKind     string            `json:"execution_kind"`
	Editable          bool              `json:"editable"`
	Entrypoint        string            `json:"entrypoint"`
	ActiveRevisionID  string            `json:"active_revision_id,omitempty"`
	Labels            map[string]string `json:"labels"`
	MaxConcurrentRuns int               `json:"max_concurrent_runs"`
	WorkspaceKind     string            `json:"workspace_kind"`
	WorkspaceRoot     string            `json:"workspace_root,omitempty"`
	WorkspaceStatus   string            `json:"workspace_status"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

// CreateRuntimeInput is the editable metadata for a new Runtime.
type CreateRuntimeInput struct {
	Name              string
	DisplayName       string
	Description       string
	SourceKind        string
	ExecutionKind     string
	Editable          *bool
	Entrypoint        string
	Labels            map[string]string
	MaxConcurrentRuns int
	WorkspaceKind     string
	WorkspaceRoot     string
}

// UpdateRuntimeInput is the mutable metadata for an existing Runtime.
// Nil fields are left unchanged; a non-nil Labels map replaces labels.
type UpdateRuntimeInput struct {
	DisplayName       *string
	Description       *string
	MaxConcurrentRuns *int
	Labels            map[string]string
}

// Store is the PostgreSQL-backed canonical Runtime store.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a canonical Runtime store.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const runtimeColumns = `
	r.runtime_name, r.display_name, r.description, r.source_kind,
	r.execution_kind, r.editable, r.entrypoint, r.active_revision_id,
	r.labels, r.max_concurrent_runs,
	COALESCE(w.kind, ''), COALESCE(w.root, ''), COALESCE(w.status, 'missing'),
	r.created_at, r.updated_at`

const runtimeFrom = `
	FROM runtimes r
	LEFT JOIN runtime_workspaces w ON w.runtime_name = r.runtime_name`

// EnsureObservedRuntime records a Runtime seen from a daemon, binding, or
// runner process without making it editable. Existing canonical rows win.
func (s *Store) EnsureObservedRuntime(ctx context.Context, name string) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if err := workspace.ValidateRuntimeName(name); err != nil {
		return Runtime{}, fmt.Errorf("%w: %v", ErrInvalidRuntime, err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: begin observe runtime: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtimes
			(runtime_name, display_name, source_kind, execution_kind, editable, entrypoint)
		VALUES ($1, $1, 'external', 'runner', FALSE, 'runtime.py')
		ON CONFLICT DO NOTHING
	`, name); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: observe runtime: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_workspaces (runtime_name, kind, status)
		SELECT runtime_name, 'runner-path', 'missing'
		FROM runtimes WHERE lower(runtime_name) = lower($1)
		ON CONFLICT DO NOTHING
	`, name); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: observe workspace: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: commit observe runtime: %w", err)
	}
	return s.GetRuntime(ctx, name)
}

// AdoptRuntimeInput updates an observed Runtime so it has an editable managed
// workspace. It does not copy code; callers create or seed the workspace.
type AdoptRuntimeInput struct {
	Name          string
	DisplayName   string
	Description   string
	ExecutionKind string
}

// AdoptRuntime marks an observed Runtime editable and binds its managed root.
func (s *Store) AdoptRuntime(ctx context.Context, input AdoptRuntimeInput) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	input.Name = strings.ToLower(strings.TrimSpace(input.Name))
	if err := workspace.ValidateRuntimeName(input.Name); err != nil {
		return Runtime{}, fmt.Errorf("%w: %v", ErrInvalidRuntime, err)
	}
	input.ExecutionKind = defaultString(input.ExecutionKind, ExecutionRunner)
	if !validExecutionKind(input.ExecutionKind) {
		return Runtime{}, fmt.Errorf("%w: invalid execution kind %q", ErrInvalidRuntime, input.ExecutionKind)
	}
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if input.DisplayName == "" {
		input.DisplayName = input.Name
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: begin adopt runtime: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	tag, err := tx.Exec(ctx, `
		UPDATE runtimes
		SET display_name = $2, description = $3, source_kind = 'external',
		    execution_kind = $4, editable = TRUE, updated_at = now()
		WHERE lower(runtime_name) = lower($1)
	`, input.Name, input.DisplayName, strings.TrimSpace(input.Description), input.ExecutionKind)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: adopt runtime: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Runtime{}, ErrRuntimeNotFound
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_workspaces (runtime_name, kind, status, updated_at)
		SELECT runtime_name, 'managed-root', 'ready', now()
		FROM runtimes WHERE lower(runtime_name) = lower($1)
		ON CONFLICT (runtime_name) DO UPDATE
		SET kind = 'managed-root', status = 'ready', updated_at = now()
	`, input.Name); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: adopt workspace: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: commit adopt runtime: %w", err)
	}
	return s.GetRuntime(ctx, input.Name)
}

// CreateRuntime inserts one canonical Runtime and its workspace binding.
func (s *Store) CreateRuntime(ctx context.Context, input CreateRuntimeInput) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	input.Name = strings.ToLower(strings.TrimSpace(input.Name))
	if err := workspace.ValidateRuntimeName(input.Name); err != nil {
		return Runtime{}, fmt.Errorf("%w: %v", ErrInvalidRuntime, err)
	}
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if input.DisplayName == "" {
		input.DisplayName = input.Name
	}
	input.Description = strings.TrimSpace(input.Description)
	if len(input.Description) > 500 {
		return Runtime{}, fmt.Errorf("%w: description must be at most 500 characters", ErrInvalidRuntime)
	}
	input.SourceKind = defaultString(input.SourceKind, SourceManaged)
	if !validSourceKind(input.SourceKind) {
		return Runtime{}, fmt.Errorf("%w: invalid source kind %q", ErrInvalidRuntime, input.SourceKind)
	}
	input.ExecutionKind = defaultString(input.ExecutionKind, ExecutionRunner)
	if !validExecutionKind(input.ExecutionKind) {
		return Runtime{}, fmt.Errorf("%w: invalid execution kind %q", ErrInvalidRuntime, input.ExecutionKind)
	}
	input.Entrypoint = defaultString(strings.TrimSpace(input.Entrypoint), "runtime.py")
	if _, err := workspace.NormalizePath(input.Entrypoint); err != nil {
		return Runtime{}, fmt.Errorf("%w: invalid entrypoint: %v", ErrInvalidRuntime, err)
	}
	input.WorkspaceKind = defaultString(input.WorkspaceKind, WorkspaceManagedRoot)
	if !validWorkspaceKind(input.WorkspaceKind) {
		return Runtime{}, fmt.Errorf("%w: invalid workspace kind %q", ErrInvalidRuntime, input.WorkspaceKind)
	}
	editable := true
	if input.Editable != nil {
		editable = *input.Editable
	}
	labels, err := encodeLabels(input.Labels)
	if err != nil {
		return Runtime{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: begin create runtime: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO runtimes
			(runtime_name, display_name, description, source_kind, execution_kind,
			 editable, entrypoint, labels, max_concurrent_runs, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, now(), now())
	`, input.Name, input.DisplayName, input.Description, input.SourceKind,
		input.ExecutionKind, editable, input.Entrypoint, labels, input.MaxConcurrentRuns); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Runtime{}, ErrRuntimeExists
		}
		return Runtime{}, fmt.Errorf("runtimestore: create runtime: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_workspaces (runtime_name, kind, root, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'ready', now(), now())
	`, input.Name, input.WorkspaceKind, strings.TrimSpace(input.WorkspaceRoot)); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: create workspace binding: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: commit create runtime: %w", err)
	}
	return s.GetRuntime(ctx, input.Name)
}

// EnsureRuntime inserts a Runtime if its name is not known yet. It is used by
// the legacy importer and by observed runtimes; an existing case variant wins.
func (s *Store) EnsureRuntime(ctx context.Context, input CreateRuntimeInput) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	input.Name = strings.ToLower(strings.TrimSpace(input.Name))
	if err := workspace.ValidateRuntimeName(input.Name); err != nil {
		return Runtime{}, fmt.Errorf("%w: %v", ErrInvalidRuntime, err)
	}
	input.DisplayName = defaultString(strings.TrimSpace(input.DisplayName), input.Name)
	input.SourceKind = defaultString(input.SourceKind, SourceExternal)
	if !validSourceKind(input.SourceKind) {
		return Runtime{}, fmt.Errorf("%w: invalid source kind %q", ErrInvalidRuntime, input.SourceKind)
	}
	input.ExecutionKind = defaultString(input.ExecutionKind, ExecutionRunner)
	if !validExecutionKind(input.ExecutionKind) {
		return Runtime{}, fmt.Errorf("%w: invalid execution kind %q", ErrInvalidRuntime, input.ExecutionKind)
	}
	input.Entrypoint = defaultString(strings.TrimSpace(input.Entrypoint), "runtime.py")
	input.WorkspaceKind = defaultString(input.WorkspaceKind, WorkspaceManagedRoot)
	if !validWorkspaceKind(input.WorkspaceKind) {
		return Runtime{}, fmt.Errorf("%w: invalid workspace kind %q", ErrInvalidRuntime, input.WorkspaceKind)
	}
	editable := true
	if input.Editable != nil {
		editable = *input.Editable
	}
	labels, err := encodeLabels(input.Labels)
	if err != nil {
		return Runtime{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: begin ensure runtime: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtimes
			(runtime_name, display_name, description, source_kind, execution_kind,
			 editable, entrypoint, labels, max_concurrent_runs, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, now(), now())
		ON CONFLICT DO NOTHING
	`, input.Name, input.DisplayName, strings.TrimSpace(input.Description), input.SourceKind,
		input.ExecutionKind, editable, input.Entrypoint, labels, input.MaxConcurrentRuns); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: ensure runtime: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_workspaces (runtime_name, kind, root, status, created_at, updated_at)
		SELECT runtime_name, $2, $3, 'ready', now(), now()
		FROM runtimes WHERE lower(runtime_name) = lower($1)
		ON CONFLICT DO NOTHING
	`, input.Name, input.WorkspaceKind, strings.TrimSpace(input.WorkspaceRoot)); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: ensure workspace binding: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: commit ensure runtime: %w", err)
	}
	return s.GetRuntime(ctx, input.Name)
}

// UpdateRuntime updates mutable metadata for one Runtime.
func (s *Store) UpdateRuntime(ctx context.Context, name string, input UpdateRuntimeInput) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Runtime{}, ErrRuntimeNotFound
	}
	if input.MaxConcurrentRuns != nil && *input.MaxConcurrentRuns < 0 {
		return Runtime{}, fmt.Errorf("%w: max_concurrent_runs must not be negative", ErrInvalidRuntime)
	}
	var labels any
	if input.Labels != nil {
		encoded, err := json.Marshal(input.Labels)
		if err != nil {
			return Runtime{}, fmt.Errorf("%w: encode labels: %v", ErrInvalidRuntime, err)
		}
		labels = string(encoded)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE runtimes
		SET display_name = COALESCE($2, display_name),
		    description = COALESCE($3, description),
		    max_concurrent_runs = COALESCE($4, max_concurrent_runs),
		    labels = COALESCE($5::jsonb, labels),
		    updated_at = now()
		WHERE lower(runtime_name) = lower($1)
	`, name, input.DisplayName, input.Description, input.MaxConcurrentRuns, labels)
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: update runtime: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Runtime{}, ErrRuntimeNotFound
	}
	return s.GetRuntime(ctx, name)
}

// ListRuntimes returns canonical Runtimes, most recently updated first.
func (s *Store) ListRuntimes(ctx context.Context) ([]Runtime, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+runtimeColumns+runtimeFrom+`
		ORDER BY r.updated_at DESC, r.runtime_name
	`)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: list runtimes: %w", err)
	}
	defer rows.Close()
	runtimes := make([]Runtime, 0)
	for rows.Next() {
		runtime, err := scanRuntime(rows)
		if err != nil {
			return nil, err
		}
		runtimes = append(runtimes, runtime)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtimestore: iterate runtimes: %w", err)
	}
	return runtimes, nil
}

// GetRuntime returns one Runtime by case-insensitive name.
func (s *Store) GetRuntime(ctx context.Context, name string) (Runtime, error) {
	if s == nil || s.pool == nil {
		return Runtime{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Runtime{}, ErrRuntimeNotFound
	}
	runtime, err := scanRuntime(s.pool.QueryRow(ctx, `
		SELECT `+runtimeColumns+runtimeFrom+`
		WHERE lower(r.runtime_name) = lower($1)
	`, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Runtime{}, ErrRuntimeNotFound
	}
	if err != nil {
		return Runtime{}, fmt.Errorf("runtimestore: get runtime: %w", err)
	}
	return runtime, nil
}

// SetActiveRevision records the applied revision on the Runtime identity.
func (s *Store) SetActiveRevision(ctx context.Context, name, revisionID string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runtimestore: postgres pool is nil")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE runtimes
		SET active_revision_id = $2, updated_at = now()
		WHERE lower(runtime_name) = lower($1)
	`, strings.TrimSpace(name), strings.TrimSpace(revisionID))
	if err != nil {
		return fmt.Errorf("runtimestore: set active revision: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRuntimeNotFound
	}
	return nil
}

// DeleteRuntime removes the identity, workspace binding, and revision metadata.
// Content-addressed revision directories are left for the workspace GC because
// one snapshot may be shared by multiple revisions.
func (s *Store) DeleteRuntime(ctx context.Context, name string) error {
	runtime, err := s.GetRuntime(ctx, name)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("runtimestore: begin delete runtime: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `DELETE FROM runtime_revisions WHERE runtime_name = $1`, runtime.RuntimeName); err != nil {
		return fmt.Errorf("runtimestore: delete runtime revisions: %w", err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM runtimes WHERE runtime_name = $1`, runtime.RuntimeName)
	if err != nil {
		return fmt.Errorf("runtimestore: delete runtime: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRuntimeNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("runtimestore: commit delete runtime: %w", err)
	}
	return nil
}

func scanRuntime(row pgx.Row) (Runtime, error) {
	var runtime Runtime
	var labels []byte
	if err := row.Scan(
		&runtime.RuntimeName, &runtime.DisplayName, &runtime.Description,
		&runtime.SourceKind, &runtime.ExecutionKind, &runtime.Editable,
		&runtime.Entrypoint, &runtime.ActiveRevisionID, &labels,
		&runtime.MaxConcurrentRuns, &runtime.WorkspaceKind, &runtime.WorkspaceRoot,
		&runtime.WorkspaceStatus, &runtime.CreatedAt, &runtime.UpdatedAt,
	); err != nil {
		return Runtime{}, err
	}
	runtime.Labels = map[string]string{}
	if len(labels) > 0 {
		if err := json.Unmarshal(labels, &runtime.Labels); err != nil {
			return Runtime{}, fmt.Errorf("runtimestore: decode labels: %w", err)
		}
	}
	return runtime, nil
}

func encodeLabels(labels map[string]string) ([]byte, error) {
	if labels == nil {
		labels = map[string]string{}
	}
	encoded, err := json.Marshal(labels)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: encode labels: %w", err)
	}
	return encoded, nil
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func validSourceKind(value string) bool {
	return value == SourceManaged || value == SourceExternal || value == SourceBuiltin
}

func validExecutionKind(value string) bool {
	return value == ExecutionRunner || value == ExecutionContainer || value == ExecutionBuiltin
}

func validWorkspaceKind(value string) bool {
	return value == WorkspaceManagedRoot || value == WorkspaceHostPath || value == WorkspaceRunnerPath
}
