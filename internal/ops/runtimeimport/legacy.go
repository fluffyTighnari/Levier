// Package runtimeimport migrates the short-lived console project store into
// canonical Runtime workspaces.
//
// The old `runtime_projects` / `runtime_files` tables stored file bytes in
// PostgreSQL. This importer is idempotent: it writes those files into the
// managed workspace, creates a canonical Runtime, and records an initial
// revision. The old rows are kept and marked migrated for a rollback window.
//
// Copyright 2026 The Levier Authors.
package runtimeimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

// Workspace is the file subset used by the importer.
type Workspace interface {
	ReadFile(runtimeName, path string) (workspace.File, error)
	WriteFile(runtimeName, path, content, baseHash string) (workspace.File, error)
	Snapshot(runtimeName string) (workspace.Snapshot, error)
}

// RuntimeStore is the canonical Runtime subset used by the importer.
type RuntimeStore interface {
	EnsureRuntime(ctx context.Context, input runtimestore.CreateRuntimeInput) (runtimestore.Runtime, error)
	SetActiveRevision(ctx context.Context, name, revisionID string) error
}

// RevisionStore is the revision subset used by the importer.
type RevisionStore interface {
	ListRuntimeRevisions(ctx context.Context, runtimeName string, limit int) ([]register.RuntimeRevision, error)
	CreateRuntimeRevision(ctx context.Context, input register.RuntimeRevisionInput) (register.RuntimeRevision, error)
	ActivateRuntimeRevision(ctx context.Context, runtimeName, revisionID, actor string) (register.RuntimeRevision, string, error)
}

// MigrateLegacyProjects imports all unmigrated console projects.
func MigrateLegacyProjects(
	ctx context.Context,
	pool *pgxpool.Pool,
	files Workspace,
	runtimes RuntimeStore,
	revisions RevisionStore,
	logger *slog.Logger,
) error {
	if pool == nil || files == nil || runtimes == nil || revisions == nil {
		return errors.New("runtimeimport: pool, workspace, runtime store, and revision store are required")
	}
	rows, err := pool.Query(ctx, `
		SELECT runtime_name, display_name, COALESCE(description, ''), entrypoint
		FROM runtime_projects
		WHERE migrated_at IS NULL
		ORDER BY runtime_name
	`)
	if err != nil {
		return fmt.Errorf("runtimeimport: list legacy projects: %w", err)
	}
	defer rows.Close()

	type legacyProject struct {
		name        string
		displayName string
		description string
		entrypoint  string
	}
	projects := make([]legacyProject, 0)
	for rows.Next() {
		var project legacyProject
		if err := rows.Scan(&project.name, &project.displayName, &project.description, &project.entrypoint); err != nil {
			return fmt.Errorf("runtimeimport: scan legacy project: %w", err)
		}
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("runtimeimport: iterate legacy projects: %w", err)
	}

	var firstErr error
	for _, project := range projects {
		if err := migrateProject(ctx, pool, files, runtimes, revisions, project.name,
			project.displayName, project.description, project.entrypoint); err != nil {
			if logger != nil {
				logger.Warn("legacy runtime project migration failed",
					"runtime", project.name, "err", err)
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if logger != nil {
			logger.Info("legacy runtime project migrated", "runtime", project.name)
		}
	}
	return firstErr
}

func migrateProject(
	ctx context.Context,
	pool *pgxpool.Pool,
	files Workspace,
	runtimes RuntimeStore,
	revisions RevisionStore,
	name, displayName, description, entrypoint string,
) error {
	if entrypoint == "" {
		entrypoint = "runtime.py"
	}
	runtime, err := runtimes.EnsureRuntime(ctx, runtimestore.CreateRuntimeInput{
		Name:          name,
		DisplayName:   displayName,
		Description:   description,
		SourceKind:    runtimestore.SourceManaged,
		ExecutionKind: runtimestore.ExecutionRunner,
		Entrypoint:    entrypoint,
		WorkspaceKind: runtimestore.WorkspaceManagedRoot,
	})
	if err != nil {
		return fmt.Errorf("ensure runtime: %w", err)
	}
	name = runtime.RuntimeName

	fileRows, err := pool.Query(ctx, `
		SELECT path, content FROM runtime_files
		WHERE runtime_name = $1
		ORDER BY path
	`, name)
	if err != nil {
		return fmt.Errorf("list legacy files: %w", err)
	}
	type legacyFile struct {
		path    string
		content string
	}
	legacyFiles := make([]legacyFile, 0)
	for fileRows.Next() {
		var file legacyFile
		if err := fileRows.Scan(&file.path, &file.content); err != nil {
			fileRows.Close()
			return fmt.Errorf("scan legacy file: %w", err)
		}
		legacyFiles = append(legacyFiles, file)
	}
	if err := fileRows.Err(); err != nil {
		fileRows.Close()
		return fmt.Errorf("iterate legacy files: %w", err)
	}
	fileRows.Close()

	if len(legacyFiles) == 0 {
		legacyFiles = append(legacyFiles,
			legacyFile{path: entrypoint, content: runtimeproject.PythonTemplate},
			legacyFile{path: runtimeproject.GuideFilename, content: runtimeproject.GuideFor(entrypoint)},
		)
	}
	for _, file := range legacyFiles {
		if err := writeIfChanged(files, name, file.path, file.content); err != nil {
			return fmt.Errorf("write %s: %w", file.path, err)
		}
	}

	existing, err := revisions.ListRuntimeRevisions(ctx, name, 1)
	if err != nil {
		return fmt.Errorf("list revisions: %w", err)
	}
	if len(existing) == 0 {
		snapshot, err := files.Snapshot(name)
		if err != nil {
			return fmt.Errorf("snapshot workspace: %w", err)
		}
		manifest := workspace.Manifest{Files: make([]workspace.ManifestEntry, 0, len(snapshot.Files)), TotalBytes: snapshot.TotalBytes}
		for _, file := range snapshot.Files {
			manifest.Files = append(manifest.Files, workspace.ManifestEntry{
				Path: file.Path, Size: file.Size, Hash: file.Hash,
			})
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("encode manifest: %w", err)
		}
		created, err := revisions.CreateRuntimeRevision(ctx, register.RuntimeRevisionInput{
			RuntimeName: name,
			SourceHash:  snapshot.Hash,
			SourcePath:  snapshot.Path,
			Manifest:    encoded,
			Message:     "Migrated from the console runtime project store",
			FileCount:   len(snapshot.Files),
			TotalBytes:  snapshot.TotalBytes,
			CreatedBy:   "system:migration",
		})
		if err != nil {
			return fmt.Errorf("create initial revision: %w", err)
		}
		if _, _, err := revisions.ActivateRuntimeRevision(ctx, name, created.RevisionID, "system:migration"); err != nil {
			return fmt.Errorf("activate initial revision: %w", err)
		}
		if err := runtimes.SetActiveRevision(ctx, name, created.RevisionID); err != nil {
			return fmt.Errorf("set active revision: %w", err)
		}
	}

	if _, err := pool.Exec(ctx, `
		UPDATE runtime_projects SET migrated_at = $2 WHERE runtime_name = $1
	`, name, time.Now().UTC()); err != nil {
		return fmt.Errorf("mark project migrated: %w", err)
	}
	return nil
}

func writeIfChanged(files Workspace, runtimeName, path, content string) error {
	existing, err := files.ReadFile(runtimeName, path)
	if err == nil {
		if existing.Content == content {
			return nil
		}
		_, err = files.WriteFile(runtimeName, path, content, existing.Hash)
		return err
	}
	if !errors.Is(err, workspace.ErrFileNotFound) {
		return err
	}
	_, err = files.WriteFile(runtimeName, path, content, "")
	return err
}
