// Levier — workspace revision diffs.
//
// Copyright 2026 The Levier Authors.
package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"
)

const (
	maxPatchBytes = 256 << 10
	maxDiffBytes  = 1 << 20
)

type treeContent struct {
	info    FileInfo
	content []byte
	binary  bool
}

// Diff compares one revision with the current workspace (fromHash == "") or
// with another revision. The returned patch describes how to turn "from" into
// "to".
func (m *Manager) Diff(runtimeName, fromHash, toHash string) (Diff, error) {
	if err := ValidateRuntimeName(runtimeName); err != nil {
		return Diff{}, err
	}
	if !validHash(toHash) {
		return Diff{}, ErrRevisionNotFound
	}
	if fromHash != "" && !validHash(fromHash) {
		return Diff{}, ErrRevisionNotFound
	}
	fromDir := ""
	if fromHash == "" {
		current, err := m.CurrentDir(runtimeName)
		if err != nil {
			return Diff{}, err
		}
		fromDir = current
	} else {
		directory, err := m.RevisionDir(fromHash)
		if err != nil {
			return Diff{}, err
		}
		fromDir = directory
	}
	toDir, err := m.RevisionDir(toHash)
	if err != nil {
		return Diff{}, err
	}

	from, err := loadTree(fromDir, m.opts)
	if errors.Is(err, os.ErrNotExist) {
		if fromHash != "" {
			return Diff{}, ErrRevisionNotFound
		}
		from = map[string]treeContent{}
	} else if err != nil {
		return Diff{}, err
	}
	to, err := loadTree(toDir, m.opts)
	if errors.Is(err, os.ErrNotExist) {
		return Diff{}, ErrRevisionNotFound
	} else if err != nil {
		return Diff{}, err
	}

	paths := make([]string, 0, len(from)+len(to))
	seen := make(map[string]struct{}, len(from)+len(to))
	for name := range from {
		seen[name] = struct{}{}
		paths = append(paths, name)
	}
	for name := range to {
		if _, exists := seen[name]; !exists {
			paths = append(paths, name)
		}
	}
	sort.Strings(paths)

	result := Diff{FromHash: fromHash, ToHash: toHash, Files: make([]DiffFile, 0)}
	totalPatch := 0
	for _, name := range paths {
		left, leftOK := from[name]
		right, rightOK := to[name]
		switch {
		case !leftOK && !rightOK:
			continue
		case !leftOK:
			file := diffPair(name, treeContent{}, right, m.opts.MaxFileBytes)
			file.Status = "added"
			result.Files = append(result.Files, file)
		case !rightOK:
			file := diffPair(name, left, treeContent{}, m.opts.MaxFileBytes)
			file.Status = "removed"
			result.Files = append(result.Files, file)
		default:
			if left.info.Hash == right.info.Hash {
				continue
			}
			file := diffPair(name, left, right, m.opts.MaxFileBytes)
			file.Status = "modified"
			result.Files = append(result.Files, file)
		}
		file := &result.Files[len(result.Files)-1]
		result.Additions += file.Additions
		result.Deletions += file.Deletions
		totalPatch += len(file.Patch)
		if totalPatch > maxDiffBytes {
			result.Truncated = true
			if len(file.Patch) > 0 {
				file.Patch = ""
				file.Truncated = true
			}
		}
	}
	return result, nil
}

func diffPair(name string, from, to treeContent, maxFileBytes int64) DiffFile {
	file := DiffFile{Path: name}
	if from.binary || to.binary || from.info.TooLarge || to.info.TooLarge {
		file.Binary = true
		return file
	}
	patch, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(string(from.content)),
		B:        difflib.SplitLines(string(to.content)),
		FromFile: "a/" + name,
		ToFile:   "b/" + name,
		Context:  3,
	})
	if err != nil {
		file.Binary = true
		return file
	}
	if int64(len(from.content)) > maxFileBytes || int64(len(to.content)) > maxFileBytes {
		file.Binary = true
		return file
	}
	if len(patch) > maxPatchBytes {
		cut := patch[:maxPatchBytes]
		if index := strings.LastIndexByte(cut, '\n'); index >= 0 {
			cut = cut[:index+1]
		}
		patch = cut
		file.Truncated = true
	}
	file.Patch = patch
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			file.Additions++
		case strings.HasPrefix(line, "-"):
			file.Deletions++
		}
	}
	return file
}

func loadTree(dir string, opts Options) (map[string]treeContent, error) {
	files, _, _, err := walkFiles(dir, opts, true)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	result := make(map[string]treeContent, len(files))
	for _, info := range files {
		item := treeContent{info: info}
		if !info.TooLarge {
			data, err := root.ReadFile(filepath.FromSlash(info.Path))
			if err != nil {
				return nil, err
			}
			if !utf8.Valid(data) || containsNUL(data) {
				item.binary = true
			} else {
				item.content = data
			}
		} else {
			item.binary = true
		}
		result[info.Path] = item
	}
	return result, nil
}
