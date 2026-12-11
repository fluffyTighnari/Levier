// Levier — internal/state/register
//
// Runtime revision metadata tests.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRuntimeRevisionLifecycle(t *testing.T) {
	registry := New(testPool(t))
	ctx := context.Background()
	hashOne := strings.Repeat("a", 64)
	hashTwo := strings.Repeat("b", 64)

	if _, err := registry.GetActiveRuntimeRevision(ctx, "echo1"); !errors.Is(err, ErrRuntimeRevisionNotFound) {
		t.Fatalf("GetActiveRuntimeRevision(empty) error = %v", err)
	}

	first, err := registry.CreateRuntimeRevision(ctx, RuntimeRevisionInput{
		RuntimeName: "echo1",
		SourceHash:  hashOne,
		SourcePath:  "revisions/" + hashOne,
		Manifest:    []byte(`{"files":[]}`),
		Message:     " first draft ",
		FileCount:   2,
		TotalBytes:  42,
		CreatedBy:   "alice",
	})
	if err != nil {
		t.Fatalf("CreateRuntimeRevision(first) error = %v", err)
	}
	if !strings.HasPrefix(first.RevisionID, "rev_") || first.Status != RuntimeRevisionDraft {
		t.Fatalf("first revision = %+v", first)
	}
	if first.Message != "first draft" || first.FileCount != 2 || first.TotalBytes != 42 {
		t.Fatalf("first metadata = %+v", first)
	}
	if !strings.Contains(string(first.Manifest), `"files"`) {
		t.Fatalf("manifest = %s", first.Manifest)
	}

	second, err := registry.CreateRuntimeRevision(ctx, RuntimeRevisionInput{
		RuntimeName: "echo1",
		ParentID:    first.RevisionID,
		SourceHash:  hashTwo,
		SourcePath:  "revisions/" + hashTwo,
		Message:     "second",
		FileCount:   2,
		TotalBytes:  43,
		CreatedBy:   "bob",
	})
	if err != nil {
		t.Fatalf("CreateRuntimeRevision(second) error = %v", err)
	}
	if second.ParentID != first.RevisionID {
		t.Fatalf("second parent = %q", second.ParentID)
	}

	revisions, err := registry.ListRuntimeRevisions(ctx, "echo1", 10)
	if err != nil {
		t.Fatalf("ListRuntimeRevisions() error = %v", err)
	}
	if len(revisions) != 2 || revisions[0].RevisionID != second.RevisionID {
		t.Fatalf("revisions = %+v", revisions)
	}

	active, previous, err := registry.ActivateRuntimeRevision(ctx, "echo1", first.RevisionID, "alice")
	if err != nil {
		t.Fatalf("Activate(first) error = %v", err)
	}
	if active.Status != RuntimeRevisionActive || previous != "" {
		t.Fatalf("activate first = %+v previous=%q", active, previous)
	}
	if active.AppliedAt == nil || active.AppliedBy != "alice" {
		t.Fatalf("applied metadata = %+v", active)
	}

	active, previous, err = registry.ActivateRuntimeRevision(ctx, "echo1", second.RevisionID, "bob")
	if err != nil {
		t.Fatalf("Activate(second) error = %v", err)
	}
	if active.RevisionID != second.RevisionID || previous != first.RevisionID {
		t.Fatalf("activate second = %+v previous=%q", active, previous)
	}
	superseded, err := registry.GetRuntimeRevision(ctx, "echo1", first.RevisionID)
	if err != nil {
		t.Fatalf("Get(first) error = %v", err)
	}
	if superseded.Status != RuntimeRevisionSuperseded {
		t.Fatalf("first status = %q", superseded.Status)
	}

	active, previous, err = registry.ActivateRuntimeRevision(ctx, "echo1", first.RevisionID, "carol")
	if err != nil {
		t.Fatalf("Activate(rollback) error = %v", err)
	}
	if active.RevisionID != first.RevisionID || previous != second.RevisionID {
		t.Fatalf("rollback = %+v previous=%q", active, previous)
	}
	current, err := registry.GetActiveRuntimeRevision(ctx, "echo1")
	if err != nil || current.RevisionID != first.RevisionID {
		t.Fatalf("GetActive() = %+v, %v", current, err)
	}

	again, previous, err := registry.ActivateRuntimeRevision(ctx, "echo1", first.RevisionID, "dave")
	if err != nil || again.RevisionID != first.RevisionID || previous != "" {
		t.Fatalf("idempotent activate = %+v previous=%q err=%v", again, previous, err)
	}

	if _, err := registry.GetRuntimeRevision(ctx, "echo2", first.RevisionID); !errors.Is(err, ErrRuntimeRevisionNotFound) {
		t.Fatalf("cross-runtime get error = %v", err)
	}
	if _, _, err := registry.ActivateRuntimeRevision(ctx, "echo1", "missing", "x"); !errors.Is(err, ErrRuntimeRevisionNotFound) {
		t.Fatalf("missing activate error = %v", err)
	}
	if _, err := registry.CreateRuntimeRevision(ctx, RuntimeRevisionInput{
		RuntimeName: "echo2",
		ParentID:    first.RevisionID,
		SourceHash:  hashOne,
		SourcePath:  "revisions/" + hashOne,
	}); err == nil {
		t.Fatal("cross-runtime parent was accepted")
	}
}
