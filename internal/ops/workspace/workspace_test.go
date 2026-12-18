// Levier — internal/ops/workspace
//
// Workspace safety and revision snapshot tests.
//
// Copyright 2026 The Levier Authors.
package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	manager, err := New(t.TempDir(), Options{
		MaxFileBytes:  64,
		MaxTotalBytes: 128,
		MaxFiles:      4,
		MaxDepth:      3,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return manager
}

func TestApprovalAndCheckout(t *testing.T) {
	manager := testManager(t)
	first, err := manager.WriteFile("demo", "version.txt", "one\n", "")
	if err != nil {
		t.Fatalf("WriteFile(one) error = %v", err)
	}
	one, err := manager.Snapshot("demo")
	if err != nil {
		t.Fatalf("Snapshot(one) error = %v", err)
	}
	if _, err := manager.WriteFile("demo", "version.txt", "two\n", first.Hash); err != nil {
		t.Fatalf("WriteFile(two) error = %v", err)
	}
	two, err := manager.Snapshot("demo")
	if err != nil {
		t.Fatalf("Snapshot(two) error = %v", err)
	}
	if err := manager.CheckoutRevision("demo", one.Hash); err != nil {
		t.Fatalf("CheckoutRevision(one) error = %v", err)
	}
	read, err := manager.ReadFile("demo", "version.txt")
	if err != nil || read.Content != "one\n" {
		t.Fatalf("checkout one read = %+v, %v", read, err)
	}
	if err := manager.CheckoutRevision("demo", two.Hash); err != nil {
		t.Fatalf("CheckoutRevision(two) error = %v", err)
	}
	read, err = manager.ReadFile("demo", "version.txt")
	if err != nil || read.Content != "two\n" {
		t.Fatalf("checkout two read = %+v, %v", read, err)
	}
	if err := manager.CheckoutRevision("demo", strings.Repeat("f", 64)); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("missing checkout error = %v", err)
	}

	approval, err := manager.ApproveRevision("rev_01TEST", "demo", one.Hash, "alice")
	if err != nil {
		t.Fatalf("ApproveRevision() error = %v", err)
	}
	if approval.RevisionID != "rev_01TEST" || approval.ApprovedBy != "alice" {
		t.Fatalf("approval = %+v", approval)
	}
	loaded, ok, err := manager.RevisionApproval("rev_01TEST")
	if err != nil || !ok || loaded.SourceHash != one.Hash {
		t.Fatalf("RevisionApproval() = %+v, %v, %v", loaded, ok, err)
	}
	if err := manager.RevokeRevision("rev_01TEST"); err != nil {
		t.Fatalf("RevokeRevision() error = %v", err)
	}
	if _, ok, err := manager.RevisionApproval("rev_01TEST"); err != nil || ok {
		t.Fatalf("approval after revoke = %v, %v", ok, err)
	}
	if _, err := manager.ApproveRevision("../escape", "demo", one.Hash, "x"); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("invalid approval id error = %v", err)
	}
}

func TestNormalizePath(t *testing.T) {
	valid := []string{"app.py", "pkg/app.py", "a_b/c-d.txt"}
	for _, value := range valid {
		if got, err := NormalizePath(value); err != nil || got != value {
			t.Fatalf("NormalizePath(%q) = %q, %v", value, got, err)
		}
	}
	invalid := []string{
		"", ".", "..", "../app.py", "a/../../b", "/etc/passwd", `C:\secret.txt`,
		`pkg\app.py`, ".env", ".git/config", "node_modules/pkg/app.js",
		"a//b", "a/./b", "CON", "pkg/NUL.txt", "a/\x00b", " app.py", "app.py ",
		"a:b", "foo.", "foo ", "dir/foo./bar.py",
	}
	for _, value := range invalid {
		if _, err := NormalizePath(value); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("NormalizePath(%q) error = %v, want ErrInvalidPath", value, err)
		}
	}
}

func TestRuntimeNameValidation(t *testing.T) {
	for _, name := range []string{"echo1", "react-1", "my.runtime", "A_1"} {
		if err := ValidateRuntimeName(name); err != nil {
			t.Fatalf("ValidateRuntimeName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "..", "../x", `a\b`, "a/b", "-bad", ".hidden", "NUL", "PRN", "echo.", " echo1", "echo1 ", strings.Repeat("a", 65)} {
		if err := ValidateRuntimeName(name); !errors.Is(err, ErrInvalidRuntimeName) {
			t.Fatalf("ValidateRuntimeName(%q) error = %v", name, err)
		}
	}
}

func TestWorkspaceWriteReadTreeAndConflict(t *testing.T) {
	manager := testManager(t)

	tree, err := manager.Tree("echo1")
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if len(tree.Files) != 0 || tree.TotalBytes != 0 {
		t.Fatalf("empty tree = %+v", tree)
	}

	first, err := manager.WriteFile("echo1", "app.py", "print('one')\n", "")
	if err != nil {
		t.Fatalf("WriteFile(create) error = %v", err)
	}
	if first.Hash == "" || first.Size == 0 {
		t.Fatalf("created file = %+v", first)
	}
	if _, err := manager.WriteFile("echo1", "app.py", "print('two')\n", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("create over existing error = %v, want ErrConflict", err)
	}
	if _, err := manager.WriteFile("echo1", "app.py", "print('two')\n", "deadbeef"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale base hash error = %v, want ErrConflict", err)
	}

	second, err := manager.WriteFile("echo1", "app.py", "print('two')\n", first.Hash)
	if err != nil {
		t.Fatalf("WriteFile(update) error = %v", err)
	}
	if second.Hash == first.Hash {
		t.Fatal("updated hash did not change")
	}
	read, err := manager.ReadFile("echo1", "app.py")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if read.Content != "print('two')\n" || read.Hash != second.Hash {
		t.Fatalf("read file = %+v", read)
	}

	if _, err := manager.WriteFile("echo1", "pkg/tool.py", "print('tool')\n", ""); err != nil {
		t.Fatalf("WriteFile(nested) error = %v", err)
	}
	tree, err = manager.Tree("echo1")
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if len(tree.Files) != 2 || tree.Files[0].Path != "app.py" || tree.Files[1].Path != "pkg/tool.py" {
		t.Fatalf("tree files = %+v", tree.Files)
	}
	if tree.TotalBytes <= 0 {
		t.Fatalf("tree total = %d", tree.TotalBytes)
	}
	if _, err := manager.ReadFile("echo1", "missing.py"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("ReadFile(missing) error = %v, want ErrFileNotFound", err)
	}
}

func TestWorkspaceLimits(t *testing.T) {
	manager := testManager(t)

	if _, err := manager.WriteFile("echo1", "big.py", strings.Repeat("x", 65), ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized file error = %v, want ErrTooLarge", err)
	}
	if _, err := manager.WriteFile("echo1", "a.py", strings.Repeat("a", 64), ""); err != nil {
		t.Fatalf("write a.py error = %v", err)
	}
	if _, err := manager.WriteFile("echo1", "b.py", strings.Repeat("b", 64), ""); err != nil {
		t.Fatalf("write b.py error = %v", err)
	}
	if _, err := manager.WriteFile("echo1", "c.py", "x", ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("total budget error = %v, want ErrTooLarge", err)
	}

	fileLimit := testManager(t)
	for index, name := range []string{"a.py", "b.py", "c.py", "d.py"} {
		if _, err := fileLimit.WriteFile("echo1", name, "x", ""); err != nil {
			t.Fatalf("write %s (%d) error = %v", name, index, err)
		}
	}
	if _, err := fileLimit.WriteFile("echo1", "e.py", "x", ""); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("file count error = %v, want ErrTooLarge", err)
	}
}

func TestSnapshotHashesOversizedFiles(t *testing.T) {
	manager := testManager(t)
	current, err := manager.CurrentDir("echo1")
	if err != nil {
		t.Fatalf("CurrentDir() error = %v", err)
	}
	if err := os.MkdirAll(current, 0o750); err != nil {
		t.Fatalf("create current: %v", err)
	}
	path := filepath.Join(current, "generated.bin")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 100)), 0o600); err != nil {
		t.Fatalf("write oversized file: %v", err)
	}
	first, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(first) error = %v", err)
	}
	if len(first.Files) != 1 || !first.Files[0].TooLarge || first.Files[0].Hash == "" {
		t.Fatalf("oversized tree = %+v", first.Files)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("b", 100)), 0o600); err != nil {
		t.Fatalf("rewrite oversized file: %v", err)
	}
	second, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(second) error = %v", err)
	}
	if first.Hash == second.Hash {
		t.Fatal("oversized content change did not change the snapshot hash")
	}
}

func TestWorkspaceRejectsSymlinkEscape(t *testing.T) {
	manager := testManager(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}
	current, err := manager.CurrentDir("echo1")
	if err != nil {
		t.Fatalf("CurrentDir() error = %v", err)
	}
	if err := os.MkdirAll(current, 0o750); err != nil {
		t.Fatalf("create current: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(current, "leak")); err != nil {
		t.Skipf("symlink creation is not available: %v", err)
	}

	tree, err := manager.Tree("echo1")
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if len(tree.Files) != 0 {
		t.Fatalf("tree followed symlink: %+v", tree.Files)
	}
	file, err := manager.ReadFile("echo1", "leak/secret.txt")
	if err == nil || file.Content != "" {
		t.Fatalf("ReadFile through symlink = %+v, %v", file, err)
	}
	if _, err := manager.WriteFile("echo1", "leak/secret.txt", "overwritten", ""); err == nil {
		t.Fatal("WriteFile through symlink succeeded")
	}
	if data, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil || string(data) != "secret" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}

func TestSnapshotIsImmutableAndDiff(t *testing.T) {
	manager := testManager(t)

	first, err := manager.WriteFile("echo1", "app.py", "print('one')\n", "")
	if err != nil {
		t.Fatalf("WriteFile(app) error = %v", err)
	}
	if _, err := manager.WriteFile("echo1", "util.py", "VALUE = 1\n", ""); err != nil {
		t.Fatalf("WriteFile(util) error = %v", err)
	}
	one, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(one) error = %v", err)
	}
	if len(one.Hash) != 64 || one.Path != "revisions/"+one.Hash || len(one.Files) != 2 {
		t.Fatalf("snapshot one = %+v", one)
	}
	repeat, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(repeat) error = %v", err)
	}
	if repeat.Hash != one.Hash {
		t.Fatalf("repeat hash = %s, want %s", repeat.Hash, one.Hash)
	}

	if _, err := manager.WriteFile("echo1", "app.py", "print('two')\n", first.Hash); err != nil {
		t.Fatalf("WriteFile(update) error = %v", err)
	}
	two, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(two) error = %v", err)
	}
	if two.Hash == one.Hash {
		t.Fatal("changed workspace produced the same snapshot hash")
	}

	oldFile, err := manager.ReadRevisionFile(one.Hash, "app.py")
	if err != nil {
		t.Fatalf("ReadRevisionFile(one) error = %v", err)
	}
	if oldFile.Content != "print('one')\n" {
		t.Fatalf("immutable revision content = %q", oldFile.Content)
	}
	newFile, err := manager.ReadRevisionFile(two.Hash, "app.py")
	if err != nil {
		t.Fatalf("ReadRevisionFile(two) error = %v", err)
	}
	if newFile.Content != "print('two')\n" {
		t.Fatalf("second revision content = %q", newFile.Content)
	}
	if _, err := manager.WriteFile("echo1", "app.py", "print('three')\n", newFile.Hash); err != nil {
		t.Fatalf("WriteFile(after snapshot) error = %v", err)
	}

	diff, err := manager.Diff("echo1", "", two.Hash)
	if err != nil {
		t.Fatalf("Diff(current, two) error = %v", err)
	}
	if len(diff.Files) != 1 || diff.Files[0].Path != "app.py" || diff.Files[0].Status != "modified" {
		t.Fatalf("diff files = %+v", diff.Files)
	}
	if diff.Additions != 1 || diff.Deletions != 1 {
		t.Fatalf("diff counts = +%d -%d", diff.Additions, diff.Deletions)
	}
	if !strings.Contains(diff.Files[0].Patch, "-print('three')") ||
		!strings.Contains(diff.Files[0].Patch, "+print('two')") {
		t.Fatalf("diff patch = %q", diff.Files[0].Patch)
	}

	between, err := manager.Diff("echo1", one.Hash, two.Hash)
	if err != nil {
		t.Fatalf("Diff(one, two) error = %v", err)
	}
	if len(between.Files) != 1 || between.Files[0].Status != "modified" {
		t.Fatalf("between files = %+v", between.Files)
	}
	if _, err := manager.Diff("echo1", "", strings.Repeat("f", 64)); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("missing revision diff error = %v", err)
	}
	if _, err := manager.RevisionTree("bad"); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("RevisionTree(bad) error = %v", err)
	}
}

func TestDeletePath(t *testing.T) {
	manager := testManager(t)
	for path, content := range map[string]string{
		"app.py":          "print('app')\n",
		"pkg/tool.py":     "print('tool')\n",
		"pkg/sub/util.py": "print('util')\n",
	} {
		if _, err := manager.WriteFile("echo1", path, content, ""); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
	}

	if err := manager.DeletePath("echo1", "app.py", false); err != nil {
		t.Fatalf("DeletePath(app.py) error = %v", err)
	}
	if _, err := manager.ReadFile("echo1", "app.py"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("deleted file read error = %v", err)
	}
	if err := manager.DeletePath("echo1", "pkg", false); !errors.Is(err, ErrIsDirectory) {
		t.Fatalf("DeletePath(pkg, recursive=false) error = %v, want ErrIsDirectory", err)
	}
	if err := manager.DeletePath("echo1", "pkg", true); err != nil {
		t.Fatalf("DeletePath(pkg, recursive=true) error = %v", err)
	}
	tree, err := manager.Tree("echo1")
	if err != nil {
		t.Fatalf("Tree() error = %v", err)
	}
	if len(tree.Files) != 0 {
		t.Fatalf("tree after directory delete = %+v", tree.Files)
	}
	if _, err := manager.ReadFile("echo1", "pkg/tool.py"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("deleted nested file read error = %v", err)
	}
	if err := manager.DeletePath("echo1", "missing.py", false); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("missing delete error = %v", err)
	}
	if err := manager.DeletePath("echo1", "../escape", true); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("unsafe delete error = %v", err)
	}
}
