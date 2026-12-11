// Levier — virtual Runtime projects and files.
//
// Runtime files live in PostgreSQL. The console can create a project (the
// same starter file as `levier runtime init`) and edit it without configuring a
// host directory, runner mount, or approval file.
//
// Copyright 2026 The Levier Authors.
package runtimestore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

const (
	MaxFileBytes  int64 = 512 << 10
	MaxTotalBytes int64 = 4 << 20
	MaxFiles            = 200
)

var (
	// ErrProjectNotFound reports an unknown Runtime project.
	ErrProjectNotFound = errors.New("runtimestore: runtime project not found")
	// ErrProjectExists reports a duplicate project name.
	ErrProjectExists = errors.New("runtimestore: runtime project already exists")
	// ErrFileNotFound reports a missing virtual file.
	ErrFileNotFound = errors.New("runtimestore: runtime file not found")
	// ErrFileConflict reports a failed optimistic-lock check.
	ErrFileConflict = errors.New("runtimestore: runtime file content hash does not match")
	// ErrInvalidProject reports invalid project metadata.
	ErrInvalidProject = errors.New("runtimestore: invalid runtime project")
	// ErrTooLarge reports a file/workspace limit.
	ErrTooLarge = errors.New("runtimestore: runtime file limit exceeded")
)

// Project is one virtual Runtime project.
type Project struct {
	RuntimeName string    `json:"runtime_name"`
	DisplayName string    `json:"display_name"`
	Description string    `json:"description,omitempty"`
	Template    string    `json:"template"`
	Entrypoint  string    `json:"entrypoint"`
	FileCount   int       `json:"file_count"`
	TotalBytes  int64     `json:"total_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// FileInfo describes one virtual file.
type FileInfo struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Hash      string    `json:"hash"`
	UpdatedAt time.Time `json:"updated_at"`
}

// File is one virtual file with content.
type File struct {
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Size      int64     `json:"size"`
	Hash      string    `json:"hash"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store is the PostgreSQL-backed virtual Runtime project store.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a Runtime project store.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const projectColumns = `
	runtime_name, display_name, description, template, entrypoint,
	created_at, updated_at`

// CreateProject inserts one project and its starter runtime.py.
func (s *Store) CreateProject(ctx context.Context, name, displayName, description string) (Project, error) {
	if s == nil || s.pool == nil {
		return Project{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.TrimSpace(name)
	displayName = strings.TrimSpace(displayName)
	description = strings.TrimSpace(description)
	if err := workspace.ValidateRuntimeName(name); err != nil {
		return Project{}, fmt.Errorf("%w: %v", ErrInvalidProject, err)
	}
	if displayName == "" {
		displayName = name
	}
	if len(description) > 500 {
		return Project{}, fmt.Errorf("%w: description must be at most 500 characters", ErrInvalidProject)
	}
	content := runtimeproject.PythonTemplate
	hash := hashContent(content)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Project{}, fmt.Errorf("runtimestore: begin create project: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	project, err := scanProject(tx.QueryRow(ctx, `
		INSERT INTO runtime_projects
			(runtime_name, display_name, description, template, entrypoint, created_at, updated_at)
		VALUES ($1, $2, $3, 'python', 'runtime.py', now(), now())
		RETURNING `+projectColumns,
		name, displayName, description,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Project{}, ErrProjectExists
		}
		return Project{}, fmt.Errorf("runtimestore: create project: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_files
			(runtime_name, path, content, content_hash, size_bytes, updated_at)
		VALUES ($1, 'runtime.py', $2, $3, $4, now())
	`, name, content, hash, int64(len(content))); err != nil {
		return Project{}, fmt.Errorf("runtimestore: create starter file: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Project{}, fmt.Errorf("runtimestore: commit create project: %w", err)
	}
	project.FileCount = 1
	project.TotalBytes = int64(len(content))
	return project, nil
}

// ListProjects returns all virtual projects, newest first.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+projectColumns+`,
			(SELECT count(*) FROM runtime_files f WHERE f.runtime_name = p.runtime_name),
			(SELECT COALESCE(sum(size_bytes), 0) FROM runtime_files f WHERE f.runtime_name = p.runtime_name)
		FROM runtime_projects p
		ORDER BY updated_at DESC, runtime_name
	`)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: list projects: %w", err)
	}
	defer rows.Close()
	projects := make([]Project, 0)
	for rows.Next() {
		project, err := scanProjectCounts(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtimestore: iterate projects: %w", err)
	}
	return projects, nil
}

// GetProject returns one project.
func (s *Store) GetProject(ctx context.Context, name string) (Project, error) {
	if s == nil || s.pool == nil {
		return Project{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	project, err := scanProject(s.pool.QueryRow(ctx, `
		SELECT `+projectColumns+` FROM runtime_projects WHERE runtime_name = $1
	`, strings.TrimSpace(name)))
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrProjectNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("runtimestore: get project: %w", err)
	}
	stats, err := s.projectStats(ctx, project.RuntimeName)
	if err != nil {
		return Project{}, err
	}
	project.FileCount = stats.FileCount
	project.TotalBytes = stats.TotalBytes
	project.UpdatedAt = stats.UpdatedAt
	return project, nil
}

// DeleteProject removes a project and all of its files.
func (s *Store) DeleteProject(ctx context.Context, name string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runtimestore: postgres pool is nil")
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM runtime_projects WHERE runtime_name = $1`, strings.TrimSpace(name))
	if err != nil {
		return fmt.Errorf("runtimestore: delete project: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrProjectNotFound
	}
	return nil
}

// ListFiles returns the project tree without content.
func (s *Store) ListFiles(ctx context.Context, name string) ([]FileInfo, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.TrimSpace(name)
	if _, err := s.GetProject(ctx, name); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT path, size_bytes, content_hash, updated_at
		FROM runtime_files
		WHERE runtime_name = $1
		ORDER BY path
	`, name)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: list files: %w", err)
	}
	defer rows.Close()
	files := make([]FileInfo, 0)
	for rows.Next() {
		var file FileInfo
		if err := rows.Scan(&file.Path, &file.Size, &file.Hash, &file.UpdatedAt); err != nil {
			return nil, fmt.Errorf("runtimestore: scan file: %w", err)
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtimestore: iterate files: %w", err)
	}
	return files, nil
}

// GetFile returns one virtual file.
func (s *Store) GetFile(ctx context.Context, name, rawPath string) (File, error) {
	if s == nil || s.pool == nil {
		return File{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	rel, err := workspace.NormalizePath(rawPath)
	if err != nil {
		return File{}, err
	}
	file, err := scanFile(s.pool.QueryRow(ctx, `
		SELECT path, content, size_bytes, content_hash, updated_at
		FROM runtime_files
		WHERE runtime_name = $1 AND path = $2
	`, strings.TrimSpace(name), rel))
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrFileNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("runtimestore: get file: %w", err)
	}
	return file, nil
}

// PutFile creates or replaces one file with an optimistic content hash.
func (s *Store) PutFile(ctx context.Context, name, rawPath, content, baseHash string) (File, error) {
	if s == nil || s.pool == nil {
		return File{}, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	name = strings.TrimSpace(name)
	rel, err := workspace.NormalizePath(rawPath)
	if err != nil {
		return File{}, err
	}
	size := int64(len(content))
	if size > MaxFileBytes {
		return File{}, fmt.Errorf("%w: file is %d bytes, limit is %d", ErrTooLarge, size, MaxFileBytes)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return File{}, fmt.Errorf("runtimestore: begin put file: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var lock string
	if err := tx.QueryRow(ctx, `
		SELECT runtime_name FROM runtime_projects WHERE runtime_name = $1 FOR UPDATE
	`, name).Scan(&lock); errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrProjectNotFound
	} else if err != nil {
		return File{}, fmt.Errorf("runtimestore: lock project: %w", err)
	}

	var currentHash string
	var currentSize int64
	err = tx.QueryRow(ctx, `
		SELECT content_hash, size_bytes FROM runtime_files WHERE runtime_name = $1 AND path = $2
	`, name, rel).Scan(&currentHash, &currentSize)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return File{}, fmt.Errorf("runtimestore: load current file: %w", err)
	}
	if baseHash == "" {
		if exists {
			return File{}, fmt.Errorf("%w: file already exists", ErrFileConflict)
		}
	} else if !exists {
		return File{}, fmt.Errorf("%w: file was deleted", ErrFileConflict)
	} else if currentHash != baseHash {
		return File{}, fmt.Errorf("%w: expected %s, found %s", ErrFileConflict, baseHash, currentHash)
	}

	var count int
	var total int64
	if err := tx.QueryRow(ctx, `
		SELECT count(*), COALESCE(sum(size_bytes), 0)
		FROM runtime_files
		WHERE runtime_name = $1 AND path <> $2
	`, name, rel).Scan(&count, &total); err != nil {
		return File{}, fmt.Errorf("runtimestore: read project stats: %w", err)
	}
	if !exists && count >= MaxFiles {
		return File{}, fmt.Errorf("%w: file count limit is %d", ErrTooLarge, MaxFiles)
	}
	if total+size > MaxTotalBytes {
		return File{}, fmt.Errorf("%w: project size limit is %d bytes", ErrTooLarge, MaxTotalBytes)
	}

	hash := hashContent(content)
	file, err := scanFile(tx.QueryRow(ctx, `
		INSERT INTO runtime_files
			(runtime_name, path, content, content_hash, size_bytes, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (runtime_name, path) DO UPDATE SET
			content = EXCLUDED.content,
			content_hash = EXCLUDED.content_hash,
			size_bytes = EXCLUDED.size_bytes,
			updated_at = now()
		RETURNING path, content, size_bytes, content_hash, updated_at
	`, name, rel, content, hash, size))
	if err != nil {
		return File{}, fmt.Errorf("runtimestore: write file: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runtime_projects SET updated_at = now() WHERE runtime_name = $1
	`, name); err != nil {
		return File{}, fmt.Errorf("runtimestore: touch project: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return File{}, fmt.Errorf("runtimestore: commit put file: %w", err)
	}
	return file, nil
}

func (s *Store) projectStats(ctx context.Context, name string) (Project, error) {
	var project Project
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM runtime_files WHERE runtime_name = $1),
			(SELECT COALESCE(sum(size_bytes), 0) FROM runtime_files WHERE runtime_name = $1),
			(SELECT updated_at FROM runtime_projects WHERE runtime_name = $1)
	`, name).Scan(&project.FileCount, &project.TotalBytes, &project.UpdatedAt)
	if err != nil {
		return Project{}, fmt.Errorf("runtimestore: project stats: %w", err)
	}
	return project, nil
}

func scanProject(row pgx.Row) (Project, error) {
	var project Project
	err := row.Scan(&project.RuntimeName, &project.DisplayName, &project.Description,
		&project.Template, &project.Entrypoint, &project.CreatedAt, &project.UpdatedAt)
	if err != nil {
		return Project{}, err
	}
	return project, nil
}

func scanProjectCounts(row pgx.Row) (Project, error) {
	var project Project
	err := row.Scan(&project.RuntimeName, &project.DisplayName, &project.Description,
		&project.Template, &project.Entrypoint, &project.CreatedAt, &project.UpdatedAt,
		&project.FileCount, &project.TotalBytes)
	if err != nil {
		return Project{}, err
	}
	return project, nil
}

func scanFile(row pgx.Row) (File, error) {
	var file File
	err := row.Scan(&file.Path, &file.Content, &file.Size, &file.Hash, &file.UpdatedAt)
	if err != nil {
		return File{}, err
	}
	return file, nil
}

func hashContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}
