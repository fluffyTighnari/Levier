// Levier — controlled host-path Runtime import.
//
// Import copies an allowlisted host directory into a managed workspace. It is
// not a live bind mount: the managed copy is the source of truth afterwards.
//
// Copyright 2026 The Levier Authors.
package runtimeimport

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

var (
	// ErrImportDisabled reports that no host import roots are configured.
	ErrImportDisabled = errors.New("runtimeimport: host path import is not configured")
	// ErrOutsideImportRoots reports a source outside the allowlist.
	ErrOutsideImportRoots = errors.New("runtimeimport: source path is outside the configured import roots")
	// ErrNoImportableFiles reports a source tree with no text files.
	ErrNoImportableFiles = errors.New("runtimeimport: source contains no importable text files")
)

// ImportSummary counts copied and skipped entries.
type ImportSummary struct {
	ImportedFiles int `json:"imported_files"`
	SkippedFiles  int `json:"skipped_files"`
}

// ResolveSource validates that source is a directory below one of roots and
// returns its symlink-resolved absolute path.
func ResolveSource(source string, roots []string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", fmt.Errorf("runtimeimport: source_path is required")
	}
	if len(roots) == 0 {
		return "", ErrImportDisabled
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return "", fmt.Errorf("runtimeimport: resolve source: %w", err)
	}
	resolvedSource, err := filepath.EvalSymlinks(sourceAbs)
	if err != nil {
		return "", fmt.Errorf("runtimeimport: resolve source symlinks: %w", err)
	}
	info, err := os.Stat(resolvedSource)
	if err != nil {
		return "", fmt.Errorf("runtimeimport: stat source: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("runtimeimport: source must be a directory")
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(resolvedRoot, resolvedSource)
		if err != nil {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return resolvedSource, nil
	}
	return "", ErrOutsideImportRoots
}

// ImportDirectory copies text files from source into the managed workspace.
func ImportDirectory(source, runtimeName string, files *workspace.Manager) (ImportSummary, error) {
	var summary ImportSummary
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return nil
		}
		if entry.IsDir() {
			if workspace.IsIgnoredName(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			summary.SkippedFiles++
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if _, err := workspace.NormalizePath(slash); err != nil {
			summary.SkippedFiles++
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("runtimeimport: read %s: %w", slash, err)
		}
		if !utf8.Valid(data) {
			summary.SkippedFiles++
			return nil
		}
		if _, err := files.WriteFile(runtimeName, slash, string(data), ""); err != nil {
			return fmt.Errorf("runtimeimport: write %s: %w", slash, err)
		}
		summary.ImportedFiles++
		return nil
	})
	if err != nil {
		return summary, err
	}
	if summary.ImportedFiles == 0 {
		return summary, ErrNoImportableFiles
	}
	return summary, nil
}
