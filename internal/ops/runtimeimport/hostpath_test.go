// Levier — internal/ops/runtimeimport
//
// Host-path import tests.
//
// Copyright 2026 The Levier Authors.
package runtimeimport

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
)

func TestResolveSourceAllowlist(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	resolved, err := ResolveSource(source, []string{root})
	if err != nil {
		t.Fatalf("ResolveSource() error = %v", err)
	}
	if resolved != source {
		t.Fatalf("resolved = %q, want %q", resolved, source)
	}
	if _, err := ResolveSource(root, []string{root}); !errors.Is(err, ErrOutsideImportRoots) {
		t.Fatalf("root itself error = %v", err)
	}
	outside := t.TempDir()
	if _, err := ResolveSource(outside, []string{root}); !errors.Is(err, ErrOutsideImportRoots) {
		t.Fatalf("outside error = %v", err)
	}
	if _, err := ResolveSource(source, nil); !errors.Is(err, ErrImportDisabled) {
		t.Fatalf("disabled error = %v", err)
	}
}

func TestImportDirectoryCopiesTextFiles(t *testing.T) {
	source := t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, "pkg"), 0o755); err != nil {
		t.Fatalf("mkdir pkg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, "runtime.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatalf("write runtime.py: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, "pkg", "tool.py"), []byte("VALUE = 1\n"), 0o644); err != nil {
		t.Fatalf("write tool.py: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(source, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, ".git", "config"), []byte("ignored"), 0o644); err != nil {
		t.Fatalf("write .git config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, "image.bin"), []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatalf("write binary: %v", err)
	}

	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	summary, err := ImportDirectory(source, "imported", manager)
	if err != nil {
		t.Fatalf("ImportDirectory() error = %v", err)
	}
	if summary.ImportedFiles != 2 || summary.SkippedFiles != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	file, err := manager.ReadFile("imported", "pkg/tool.py")
	if err != nil || file.Content != "VALUE = 1\n" {
		t.Fatalf("tool.py = %+v, %v", file, err)
	}
	if _, err := manager.ReadFile("imported", ".git/config"); !errors.Is(err, workspace.ErrInvalidPath) {
		t.Fatalf(".git file should be absent, err = %v", err)
	}
	if _, err := manager.ReadFile("imported", "image.bin"); !errors.Is(err, workspace.ErrFileNotFound) {
		t.Fatalf("binary file should be skipped, err = %v", err)
	}
}
