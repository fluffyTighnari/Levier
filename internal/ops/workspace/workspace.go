// Package workspace owns the editable Runtime workspace and its immutable
// revision snapshots.
//
// Every path crossing this package is validated and resolved through os.Root,
// so neither a client-supplied path nor a symlink can escape the workspace.
// Files are bounded by count, depth, per-file size, and total size.
//
// Copyright 2026 The Levier Authors.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultMaxFileBytes  = 512 << 10
	defaultMaxTotalBytes = 16 << 20
	defaultMaxFiles      = 2000
	defaultMaxDepth      = 16

	hashLength = 64
)

var (
	// ErrInvalidRuntimeName reports a Runtime name that cannot be used as a
	// directory below the workspace root.
	ErrInvalidRuntimeName = errors.New("workspace: invalid runtime name")
	// ErrInvalidPath reports an absolute, traversing, hidden, or otherwise
	// reserved workspace path.
	ErrInvalidPath = errors.New("workspace: invalid path")
	// ErrFileNotFound reports a missing workspace file.
	ErrFileNotFound = errors.New("workspace: file not found")
	// ErrIsDirectory reports a directory deletion that did not opt into recursion.
	ErrIsDirectory = errors.New("workspace: path is a directory")
	// ErrConflict reports a failed optimistic-lock check.
	ErrConflict = errors.New("workspace: content hash does not match")
	// ErrTooLarge reports a file or workspace size/count limit.
	ErrTooLarge = errors.New("workspace: workspace limit exceeded")
	// ErrBinary reports a file that cannot be edited as UTF-8 text.
	ErrBinary = errors.New("workspace: file is not UTF-8 text")
	// ErrRevisionNotFound reports a missing or malformed revision snapshot.
	ErrRevisionNotFound = errors.New("workspace: revision snapshot not found")
)

var blockedDirs = map[string]struct{}{
	"node_modules":  {},
	"__pycache__":   {},
	"venv":          {},
	"dist":          {},
	"build":         {},
	"target":        {},
	".next":         {},
	"coverage":      {},
	".pytest_cache": {},
	".mypy_cache":   {},
	".ruff_cache":   {},
	".tox":          {},
	".git":          {},
	".hg":           {},
	".svn":          {},
	"site-packages": {},
	"htmlcov":       {},
	".venv":         {},
	".idea":         {},
	".vscode":       {},
	"__snapshots__": {},
	".parcel-cache": {},
	".turbo":        {},
	".cache":        {},
	".gradle":       {},
	".terraform":    {},
	".serverless":   {},
	"vendor":        {},
}

// Options bounds one workspace. Zero values select the defaults.
type Options struct {
	MaxFileBytes  int64
	MaxTotalBytes int64
	MaxFiles      int
	MaxDepth      int
}

// FileInfo describes one editable file.
type FileInfo struct {
	Path       string    `json:"path"`
	Size       int64     `json:"size"`
	Hash       string    `json:"hash"`
	ModifiedAt time.Time `json:"modified_at"`
	TooLarge   bool      `json:"too_large,omitempty"`
}

// Tree is the workspace file inventory.
type Tree struct {
	RuntimeName   string     `json:"runtime_name"`
	Files         []FileInfo `json:"files"`
	TotalBytes    int64      `json:"total_bytes"`
	MaxFileBytes  int64      `json:"max_file_bytes"`
	MaxTotalBytes int64      `json:"max_total_bytes"`
	MaxFiles      int        `json:"max_files"`
	Truncated     bool       `json:"truncated,omitempty"`
}

// File is one editable file with its content.
type File struct {
	Path       string    `json:"path"`
	Content    string    `json:"content"`
	Hash       string    `json:"hash"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// Snapshot identifies an immutable revision tree.
type Snapshot struct {
	Hash       string     `json:"hash"`
	Path       string     `json:"path"`
	Files      []FileInfo `json:"files"`
	TotalBytes int64      `json:"total_bytes"`
}

// ManifestEntry is the stable, secret-free description of one snapshot file.
type ManifestEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Hash string `json:"hash"`
}

// Manifest is stored with a revision so the control plane can show file counts
// without reading the snapshot volume.
type Manifest struct {
	Files      []ManifestEntry `json:"files"`
	TotalBytes int64           `json:"total_bytes"`
}

// DiffFile is one changed file in a revision diff.
type DiffFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Patch     string `json:"patch,omitempty"`
}

// Diff is the difference between the current workspace (or another revision)
// and one revision.
type Diff struct {
	FromHash  string     `json:"from_hash"`
	ToHash    string     `json:"to_hash"`
	Files     []DiffFile `json:"files"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Truncated bool       `json:"truncated,omitempty"`
}

// Manager owns the workspace and revision directories below one root.
type Manager struct {
	root          string
	workspacesDir string
	revisionsDir  string
	approvalsDir  string
	opts          Options

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// New creates the workspace layout below root and returns a manager.
func New(root string, opts Options) (*Manager, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, fmt.Errorf("workspace: root is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("workspace: resolve root: %w", err)
	}
	manager := &Manager{
		root:          filepath.Clean(absolute),
		workspacesDir: filepath.Join(absolute, "workspaces"),
		revisionsDir:  filepath.Join(absolute, "revisions"),
		approvalsDir:  filepath.Join(absolute, "approvals"),
		opts:          normalizeOptions(opts),
		locks:         make(map[string]*sync.Mutex),
	}
	for _, dir := range []string{manager.workspacesDir, manager.revisionsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("workspace: create %s: %w", dir, err)
		}
	}
	if err := os.MkdirAll(manager.approvalsDir, 0o750); err != nil {
		return nil, fmt.Errorf("workspace: create %s: %w", manager.approvalsDir, err)
	}
	// Runtime containers run as an unprivileged user by default. Normalize
	// pre-existing workspace trees so that user can read source files without
	// making the control plane write as root inside the container.
	normalizeTreePermissions(manager.workspacesDir)
	normalizeTreePermissions(manager.revisionsDir)
	return manager, nil
}

func normalizeTreePermissions(root string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			_ = os.Chmod(path, 0o755)
		} else {
			_ = os.Chmod(path, 0o644)
		}
		return nil
	})
}

func normalizeOptions(opts Options) Options {
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = defaultMaxFileBytes
	}
	if opts.MaxTotalBytes < opts.MaxFileBytes {
		opts.MaxTotalBytes = defaultMaxTotalBytes
		if opts.MaxTotalBytes < opts.MaxFileBytes {
			opts.MaxTotalBytes = opts.MaxFileBytes
		}
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = defaultMaxFiles
	}
	if opts.MaxDepth <= 0 || opts.MaxDepth > 64 {
		opts.MaxDepth = defaultMaxDepth
	}
	return opts
}

// Root returns the absolute workspace root.
func (m *Manager) Root() string { return m.root }

// MaxFileBytes is the configured per-file limit for editable files.
func (m *Manager) MaxFileBytes() int64 { return m.opts.MaxFileBytes }

// CurrentDir returns the editable directory for one Runtime.
func (m *Manager) CurrentDir(runtimeName string) (string, error) {
	if err := ValidateRuntimeName(runtimeName); err != nil {
		return "", err
	}
	return filepath.Join(m.workspacesDir, runtimeName, "current"), nil
}

// EnsureWorkspace creates the editable current directory if it does not exist.
func (m *Manager) EnsureWorkspace(runtimeName string) error {
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)
	if err := os.MkdirAll(current, 0o755); err != nil {
		return fmt.Errorf("workspace: create current: %w", err)
	}
	return nil
}

// RemoveWorkspace deletes the editable tree for one Runtime. Immutable
// revisions remain content-addressed and may be shared by other revisions.
func (m *Manager) RemoveWorkspace(runtimeName string) error {
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)
	if err := os.RemoveAll(filepath.Dir(current)); err != nil {
		return fmt.Errorf("workspace: remove %s: %w", runtimeName, err)
	}
	return nil
}

// RevisionDir returns the immutable snapshot directory for one tree hash.
func (m *Manager) RevisionDir(sourceHash string) (string, error) {
	if !validHash(sourceHash) {
		return "", ErrRevisionNotFound
	}
	return filepath.Join(m.revisionsDir, sourceHash), nil
}

// Approval records one host-local revision approval.
type Approval struct {
	RevisionID  string    `json:"revision_id"`
	RuntimeName string    `json:"runtime_name,omitempty"`
	SourceHash  string    `json:"source_hash,omitempty"`
	ApprovedAt  time.Time `json:"approved_at"`
	ApprovedBy  string    `json:"approved_by,omitempty"`
}

// ApproveRevision writes a host-local approval marker. This file lives outside
// the editable workspace and can only be created by a process on the host.
func (m *Manager) ApproveRevision(revisionID, runtimeName, sourceHash, approvedBy string) (Approval, error) {
	revisionID = strings.TrimSpace(revisionID)
	if !validRevisionID(revisionID) {
		return Approval{}, fmt.Errorf("%w: invalid revision id", ErrRevisionNotFound)
	}
	if sourceHash != "" && !validHash(sourceHash) {
		return Approval{}, ErrRevisionNotFound
	}
	approval := Approval{
		RevisionID:  revisionID,
		RuntimeName: strings.TrimSpace(runtimeName),
		SourceHash:  strings.TrimSpace(sourceHash),
		ApprovedAt:  time.Now().UTC(),
		ApprovedBy:  strings.TrimSpace(approvedBy),
	}
	encoded, err := json.Marshal(approval)
	if err != nil {
		return Approval{}, fmt.Errorf("workspace: encode approval: %w", err)
	}
	if err := os.MkdirAll(m.approvalsDir, 0o750); err != nil {
		return Approval{}, fmt.Errorf("workspace: create approvals: %w", err)
	}
	target := filepath.Join(m.approvalsDir, revisionID+".json")
	temp, err := os.CreateTemp(m.approvalsDir, ".approval-")
	if err != nil {
		return Approval{}, fmt.Errorf("workspace: create approval: %w", err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return Approval{}, fmt.Errorf("workspace: chmod approval: %w", err)
	}
	if _, err := temp.Write(encoded); err != nil {
		_ = temp.Close()
		return Approval{}, fmt.Errorf("workspace: write approval: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return Approval{}, fmt.Errorf("workspace: sync approval: %w", err)
	}
	if err := temp.Close(); err != nil {
		return Approval{}, fmt.Errorf("workspace: close approval: %w", err)
	}
	if err := os.Rename(tempName, target); err != nil {
		return Approval{}, fmt.Errorf("workspace: publish approval: %w", err)
	}
	return approval, nil
}

// RevokeRevision removes one local approval marker.
func (m *Manager) RevokeRevision(revisionID string) error {
	revisionID = strings.TrimSpace(revisionID)
	if !validRevisionID(revisionID) {
		return fmt.Errorf("%w: invalid revision id", ErrRevisionNotFound)
	}
	err := os.Remove(filepath.Join(m.approvalsDir, revisionID+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("workspace: remove approval: %w", err)
	}
	return nil
}

// RevisionApproval reports whether the host approved one revision.
func (m *Manager) RevisionApproval(revisionID string) (Approval, bool, error) {
	revisionID = strings.TrimSpace(revisionID)
	if !validRevisionID(revisionID) {
		return Approval{}, false, nil
	}
	data, err := os.ReadFile(filepath.Join(m.approvalsDir, revisionID+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Approval{}, false, nil
	}
	if err != nil {
		return Approval{}, false, fmt.Errorf("workspace: read approval: %w", err)
	}
	var approval Approval
	if err := json.Unmarshal(data, &approval); err != nil {
		return Approval{}, false, fmt.Errorf("workspace: decode approval: %w", err)
	}
	if approval.RevisionID != revisionID {
		return Approval{}, false, fmt.Errorf("workspace: approval revision mismatch")
	}
	return approval, true, nil
}

// CheckoutRevision replaces the editable current directory with one immutable
// snapshot. The swap uses a sibling backup so a failed rename can be undone.
func (m *Manager) CheckoutRevision(runtimeName, sourceHash string) error {
	if err := ValidateRuntimeName(runtimeName); err != nil {
		return err
	}
	snapshotDir, err := m.RevisionDir(sourceHash)
	if err != nil {
		return err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	files, _, _, err := walkFiles(snapshotDir, m.opts, false)
	if errors.Is(err, os.ErrNotExist) {
		return ErrRevisionNotFound
	}
	if err != nil {
		return err
	}
	sourceRoot, err := os.OpenRoot(snapshotDir)
	if err != nil {
		return fmt.Errorf("workspace: open revision: %w", err)
	}
	defer sourceRoot.Close()

	parent := filepath.Join(m.workspacesDir, runtimeName)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("workspace: create runtime directory: %w", err)
	}
	temp, err := os.MkdirTemp(parent, ".current-")
	if err != nil {
		return fmt.Errorf("workspace: create checkout directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(temp)
		}
	}()
	if err := os.Chmod(temp, 0o755); err != nil {
		return fmt.Errorf("workspace: chmod checkout: %w", err)
	}
	for _, file := range files {
		target := filepath.Join(temp, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("workspace: checkout directory: %w", err)
		}
		if err := copyRootFile(sourceRoot, file.Path, target); err != nil {
			return fmt.Errorf("workspace: checkout %s: %w", file.Path, err)
		}
	}
	current := filepath.Join(parent, "current")
	backup := ""
	if _, err := os.Lstat(current); err == nil {
		backup = filepath.Join(parent, fmt.Sprintf(".current-old-%d", time.Now().UnixNano()))
		if err := os.Rename(current, backup); err != nil {
			return fmt.Errorf("workspace: move current aside: %w", err)
		}
	}
	if err := os.Rename(temp, current); err != nil {
		if backup != "" {
			_ = os.Rename(backup, current)
		}
		return fmt.Errorf("workspace: publish checkout: %w", err)
	}
	cleanup = false
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

// ValidateRuntimeName reports whether a name is safe as a single directory.
func ValidateRuntimeName(name string) error {
	if name != strings.TrimSpace(name) {
		return ErrInvalidRuntimeName
	}
	if name == "" || len(name) > 64 {
		return ErrInvalidRuntimeName
	}
	if name == "." || name == ".." || strings.HasSuffix(name, ".") {
		return ErrInvalidRuntimeName
	}
	for index, char := range name {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '-' || char == '_' || char == '.':
			if index == 0 {
				return ErrInvalidRuntimeName
			}
		default:
			return ErrInvalidRuntimeName
		}
	}
	if isReservedWindowsName(name) {
		return ErrInvalidRuntimeName
	}
	return nil
}

// IsIgnoredName reports whether a source directory or file name should be
// skipped when importing a host tree into a managed workspace.
func IsIgnoredName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	_, blocked := blockedDirs[strings.ToLower(name)]
	return blocked
}

// NormalizePath validates a slash-separated workspace-relative path.
func NormalizePath(raw string) (string, error) {
	if raw != strings.TrimSpace(raw) {
		return "", ErrInvalidPath
	}
	if raw == "" || len(raw) > 512 || strings.ContainsRune(raw, '\x00') {
		return "", ErrInvalidPath
	}
	if strings.ContainsAny(raw, "\\:") || strings.HasPrefix(raw, "/") || path.IsAbs(raw) {
		return "", ErrInvalidPath
	}
	cleaned := path.Clean(raw)
	if cleaned != raw || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	for _, segment := range strings.Split(cleaned, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", ErrInvalidPath
		}
		if strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
			return "", ErrInvalidPath
		}
		if _, blocked := blockedDirs[segment]; blocked {
			return "", ErrInvalidPath
		}
		if isReservedWindowsName(segment) {
			return "", ErrInvalidPath
		}
	}
	if strings.ContainsAny(cleaned, "\r\n\t") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

// Tree lists editable files for one Runtime. A Runtime without a workspace
// returns an empty tree; the first write creates it.
func (m *Manager) Tree(runtimeName string) (Tree, error) {
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return Tree{}, err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	tree := Tree{
		RuntimeName:   runtimeName,
		Files:         make([]FileInfo, 0),
		MaxFileBytes:  m.opts.MaxFileBytes,
		MaxTotalBytes: m.opts.MaxTotalBytes,
		MaxFiles:      m.opts.MaxFiles,
	}
	files, total, truncated, err := walkFiles(current, m.opts, true)
	if errors.Is(err, os.ErrNotExist) {
		return tree, nil
	}
	if err != nil {
		return Tree{}, err
	}
	tree.Files = files
	tree.TotalBytes = total
	tree.Truncated = truncated
	return tree, nil
}

// ReadFile returns one UTF-8 file from the current workspace.
func (m *Manager) ReadFile(runtimeName, rawPath string) (File, error) {
	rel, err := NormalizePath(rawPath)
	if err != nil {
		return File{}, err
	}
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return File{}, err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	root, err := os.OpenRoot(current)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, ErrFileNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("workspace: open current: %w", err)
	}
	defer root.Close()
	return readRootFile(root, rel, m.opts.MaxFileBytes)
}

// DeletePath removes one workspace file, or a directory tree when recursive is
// true. It refuses symlinks and only operates beneath the Runtime workspace.
func (m *Manager) DeletePath(runtimeName, rawPath string, recursive bool) error {
	rel, err := NormalizePath(rawPath)
	if err != nil {
		return err
	}
	if err := ValidateRuntimeName(runtimeName); err != nil {
		return err
	}
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	root, err := os.OpenRoot(current)
	if errors.Is(err, os.ErrNotExist) {
		return ErrFileNotFound
	}
	if err != nil {
		return fmt.Errorf("workspace: open current: %w", err)
	}
	defer root.Close()

	target := filepath.FromSlash(rel)
	info, err := root.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return ErrFileNotFound
	}
	if err != nil {
		return fmt.Errorf("workspace: stat path: %w", err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: refusing to delete a symlink", ErrInvalidPath)
	}
	if info.IsDir() {
		if !recursive {
			return fmt.Errorf("%w: %s", ErrIsDirectory, rel)
		}
		if err := root.RemoveAll(target); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrFileNotFound
			}
			return fmt.Errorf("workspace: delete directory: %w", err)
		}
	} else if info.Mode().IsRegular() {
		if err := root.Remove(target); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrFileNotFound
			}
			return fmt.Errorf("workspace: delete file: %w", err)
		}
	} else {
		return ErrFileNotFound
	}

	// Remove now-empty parent directories so the workspace stays tidy.
	for parent := path.Dir(rel); parent != "."; parent = path.Dir(parent) {
		if err := root.Remove(filepath.FromSlash(parent)); err != nil {
			break
		}
	}
	return nil
}

// WriteFile creates or replaces one UTF-8 file. baseHash is the sha256 of the
// previous content, or empty when the file must not exist yet. The check makes
// concurrent edits fail with ErrConflict instead of silently losing a change.
func (m *Manager) WriteFile(runtimeName, rawPath, content, baseHash string) (File, error) {
	rel, err := NormalizePath(rawPath)
	if err != nil {
		return File{}, err
	}
	if err := ValidateRuntimeName(runtimeName); err != nil {
		return File{}, err
	}
	size := int64(len(content))
	if size > m.opts.MaxFileBytes {
		return File{}, fmt.Errorf("%w: file is %d bytes, limit is %d", ErrTooLarge, size, m.opts.MaxFileBytes)
	}
	if !utf8.ValidString(content) {
		return File{}, ErrBinary
	}

	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	current, _ := m.CurrentDir(runtimeName)
	if err := os.MkdirAll(current, 0o755); err != nil {
		return File{}, fmt.Errorf("workspace: create current: %w", err)
	}
	root, err := os.OpenRoot(current)
	if err != nil {
		return File{}, fmt.Errorf("workspace: open current: %w", err)
	}
	defer root.Close()

	existing, err := readRootFile(root, rel, m.opts.MaxFileBytes)
	exists := err == nil
	if err != nil && !errors.Is(err, ErrFileNotFound) {
		return File{}, err
	}
	if baseHash == "" {
		if exists {
			return File{}, fmt.Errorf("%w: file already exists", ErrConflict)
		}
	} else if !exists {
		return File{}, fmt.Errorf("%w: file was deleted", ErrConflict)
	} else if existing.Hash != baseHash {
		return File{}, fmt.Errorf("%w: expected %s, found %s", ErrConflict, baseHash, existing.Hash)
	}

	files, total, _, err := walkFiles(current, m.opts, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return File{}, err
	}
	if !exists && len(files) >= m.opts.MaxFiles {
		return File{}, fmt.Errorf("%w: file count limit is %d", ErrTooLarge, m.opts.MaxFiles)
	}
	replaced := int64(0)
	if exists {
		replaced = existing.Size
	}
	if total-replaced+size > m.opts.MaxTotalBytes {
		return File{}, fmt.Errorf("%w: total workspace limit is %d bytes", ErrTooLarge, m.opts.MaxTotalBytes)
	}

	info, err := root.Lstat(filepath.FromSlash(rel))
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return File{}, fmt.Errorf("%w: refusing to write through a symlink", ErrInvalidPath)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return File{}, fmt.Errorf("workspace: stat file: %w", err)
	}
	if dir := path.Dir(rel); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return File{}, fmt.Errorf("workspace: create directory: %w", err)
		}
	}
	if err := root.WriteFile(filepath.FromSlash(rel), []byte(content), 0o644); err != nil {
		return File{}, fmt.Errorf("workspace: write file: %w", err)
	}
	written, err := readRootFile(root, rel, m.opts.MaxFileBytes)
	if err != nil {
		return File{}, err
	}
	return written, nil
}

// Snapshot copies the current workspace into the content-addressed revision
// directory. Repeating the same tree reuses the existing immutable snapshot.
func (m *Manager) Snapshot(runtimeName string) (Snapshot, error) {
	current, err := m.CurrentDir(runtimeName)
	if err != nil {
		return Snapshot{}, err
	}
	m.lock(runtimeName)
	defer m.unlock(runtimeName)

	files, total, _, err := walkFiles(current, m.opts, true)
	if errors.Is(err, os.ErrNotExist) {
		files, total = nil, 0
	} else if err != nil {
		return Snapshot{}, err
	}
	manifest := Manifest{Files: make([]ManifestEntry, 0, len(files)), TotalBytes: total}
	for _, file := range files {
		manifest.Files = append(manifest.Files, ManifestEntry{
			Path: file.Path, Size: file.Size, Hash: file.Hash,
		})
	}
	sort.Slice(manifest.Files, func(left, right int) bool {
		return manifest.Files[left].Path < manifest.Files[right].Path
	})
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return Snapshot{}, fmt.Errorf("workspace: encode manifest: %w", err)
	}
	sum := sha256.Sum256(encoded)
	sourceHash := hex.EncodeToString(sum[:])
	target := filepath.Join(m.revisionsDir, sourceHash)

	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return Snapshot{}, fmt.Errorf("workspace: revision path %s is not a directory", target)
		}
		_ = os.Chmod(target, 0o755)
		return Snapshot{Hash: sourceHash, Path: "revisions/" + sourceHash,
			Files: files, TotalBytes: total}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("workspace: stat revision: %w", err)
	}

	temp, err := os.MkdirTemp(m.revisionsDir, ".tmp-")
	if err != nil {
		return Snapshot{}, fmt.Errorf("workspace: create revision temp: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(temp)
		}
	}()
	source, err := os.OpenRoot(current)
	if err != nil {
		return Snapshot{}, fmt.Errorf("workspace: open current: %w", err)
	}
	defer source.Close()
	for _, file := range files {
		destination := filepath.Join(temp, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return Snapshot{}, fmt.Errorf("workspace: snapshot directory: %w", err)
		}
		if err := copyRootFile(source, file.Path, destination); err != nil {
			return Snapshot{}, fmt.Errorf("workspace: snapshot %s: %w", file.Path, err)
		}
	}
	if err := os.Rename(temp, target); err != nil {
		// Another replica may have won the content-addressed race.
		if info, statErr := os.Lstat(target); statErr == nil && info.IsDir() {
			_ = os.RemoveAll(temp)
			cleanup = false
		} else {
			return Snapshot{}, fmt.Errorf("workspace: publish revision: %w", err)
		}
	} else {
		cleanup = false
	}
	if err := os.Chmod(target, 0o755); err != nil {
		return Snapshot{}, fmt.Errorf("workspace: chmod revision: %w", err)
	}
	return Snapshot{Hash: sourceHash, Path: "revisions/" + sourceHash,
		Files: files, TotalBytes: total}, nil
}

// RevisionTree lists one immutable revision.
func (m *Manager) RevisionTree(sourceHash string) (Snapshot, error) {
	target, err := m.RevisionDir(sourceHash)
	if err != nil {
		return Snapshot{}, err
	}
	files, total, _, err := walkFiles(target, m.opts, true)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, ErrRevisionNotFound
	}
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Hash: sourceHash, Path: "revisions/" + sourceHash,
		Files: files, TotalBytes: total}, nil
}

// ReadRevisionFile returns one UTF-8 file from an immutable revision.
func (m *Manager) ReadRevisionFile(sourceHash, rawPath string) (File, error) {
	rel, err := NormalizePath(rawPath)
	if err != nil {
		return File{}, err
	}
	target, err := m.RevisionDir(sourceHash)
	if err != nil {
		return File{}, err
	}
	root, err := os.OpenRoot(target)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, ErrRevisionNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("workspace: open revision: %w", err)
	}
	defer root.Close()
	return readRootFile(root, rel, m.opts.MaxFileBytes)
}

func (m *Manager) lock(runtimeName string) {
	m.mu.Lock()
	lock := m.locks[runtimeName]
	if lock == nil {
		lock = &sync.Mutex{}
		m.locks[runtimeName] = lock
	}
	m.mu.Unlock()
	lock.Lock()
}

func (m *Manager) unlock(runtimeName string) {
	m.mu.Lock()
	lock := m.locks[runtimeName]
	m.mu.Unlock()
	if lock != nil {
		lock.Unlock()
	}
}

func walkFiles(dir string, opts Options, hash bool) ([]FileInfo, int64, bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, 0, false, err
	}
	defer root.Close()
	rootFS := root.FS()
	files := make([]FileInfo, 0)
	var total int64
	truncated := false
	err = fs.WalkDir(rootFS, ".", func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == "." {
			return nil
		}
		relative := path.Clean(current)
		depth := strings.Count(relative, "/") + 1
		if depth > opts.MaxDepth {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		for _, segment := range strings.Split(relative, "/") {
			if strings.HasPrefix(segment, ".") {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if _, blocked := blockedDirs[segment]; blocked {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if len(files) >= opts.MaxFiles {
			truncated = true
			return fs.SkipAll
		}
		file := FileInfo{
			Path:       relative,
			Size:       info.Size(),
			ModifiedAt: info.ModTime().UTC(),
			TooLarge:   info.Size() > opts.MaxFileBytes,
		}
		if hash {
			file.Hash, err = hashFileInRoot(root, relative)
			if err != nil {
				return err
			}
		}
		total += info.Size()
		if total > opts.MaxTotalBytes {
			truncated = true
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		return nil, 0, false, err
	}
	sort.Slice(files, func(left, right int) bool {
		return files[left].Path < files[right].Path
	})
	return files, total, truncated, nil
}

func readRootFile(root *os.Root, rel string, maxBytes int64) (File, error) {
	info, err := root.Lstat(filepath.FromSlash(rel))
	if errors.Is(err, os.ErrNotExist) {
		return File{}, ErrFileNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("workspace: stat file: %w", err)
	}
	if info.Mode()&fs.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return File{}, ErrFileNotFound
	}
	if info.Size() > maxBytes {
		return File{}, fmt.Errorf("%w: file is %d bytes, limit is %d", ErrTooLarge, info.Size(), maxBytes)
	}
	data, err := root.ReadFile(filepath.FromSlash(rel))
	if errors.Is(err, os.ErrNotExist) {
		return File{}, ErrFileNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("workspace: read file: %w", err)
	}
	if !utf8.Valid(data) || containsNUL(data) {
		return File{}, ErrBinary
	}
	return File{
		Path:       rel,
		Content:    string(data),
		Hash:       hashBytes(data),
		Size:       int64(len(data)),
		ModifiedAt: info.ModTime().UTC(),
	}, nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hashFileInRoot(root *os.Root, rel string) (string, error) {
	file, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func copyRootFile(root *os.Root, rel, destination string) error {
	source, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer target.Close()
	if _, err := io.Copy(target, source); err != nil {
		return err
	}
	return target.Sync()
}

func containsNUL(data []byte) bool {
	for _, value := range data {
		if value == 0 {
			return true
		}
	}
	return false
}

func validHash(value string) bool {
	if len(value) != hashLength {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func validRevisionID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '_' || char == '-' || char == '.':
		default:
			return false
		}
	}
	return true
}

func isReservedWindowsName(name string) bool {
	base := strings.TrimSuffix(strings.ToUpper(name), ".")
	if index := strings.IndexByte(base, '.'); index >= 0 {
		base = base[:index]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}
