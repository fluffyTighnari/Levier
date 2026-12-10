// Levier — internal/platform/observe
//
// Bounded log ring and slog handler tests.
//
// Copyright 2026 The Levier Authors.
package observe

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestRingOverwriteAndFilter(t *testing.T) {
	ring := NewRing(3)
	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	ring.Add(LogEntry{At: base, Level: "info", Message: "one", Attrs: map[string]any{"run_id": "run-1"}})
	ring.Add(LogEntry{At: base.Add(time.Second), Level: "warn", Message: "two", Attrs: map[string]any{"run_id": "run-2"}})
	ring.Add(LogEntry{At: base.Add(2 * time.Second), Level: "error", Message: "three", Attrs: map[string]any{"run_id": "run-1"}})
	ring.Add(LogEntry{At: base.Add(3 * time.Second), Level: "info", Message: "four", Attrs: map[string]any{"run_id": "run-2"}})

	entries := ring.List(LogFilter{Limit: 10})
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].Message != "two" || entries[2].Message != "four" {
		t.Fatalf("entries = %+v", entries)
	}

	runEntries := ring.List(LogFilter{RunID: "run-1", Limit: 10})
	if len(runEntries) != 1 || runEntries[0].Message != "three" {
		t.Fatalf("run filter = %+v", runEntries)
	}
	levelEntries := ring.List(LogFilter{Level: "warn", Limit: 10})
	if len(levelEntries) != 2 || levelEntries[0].Message != "two" || levelEntries[1].Message != "three" {
		t.Fatalf("level filter = %+v", levelEntries)
	}
	sinceEntries := ring.List(LogFilter{Since: base.Add(2 * time.Second), Limit: 10})
	if len(sinceEntries) != 2 || sinceEntries[0].Message != "three" {
		t.Fatalf("since filter = %+v", sinceEntries)
	}
	limited := ring.List(LogFilter{Limit: 1})
	if len(limited) != 1 || limited[0].Message != "four" {
		t.Fatalf("limit = %+v", limited)
	}
}

func TestRingHandlerRedactsAndGroups(t *testing.T) {
	ring := NewRing(10)
	logger := slog.New(NewRingHandler(slog.NewTextHandler(io.Discard, nil), ring))
	openAIKey := "sk-" + strings.Repeat("a", 24)
	logger.Info("hello "+openAIKey,
		"run_id", "run-1",
		"api_key", "super-secret",
		"component", "test",
	)
	logger.WithGroup("runtime").Warn("started", "token", "super-secret", "attempt", int64(2))

	entries := ring.List(LogFilter{Limit: 10})
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if strings.Contains(entries[0].Message, openAIKey) {
		t.Fatalf("message leaked key: %s", entries[0].Message)
	}
	if entries[0].Attrs["api_key"] != Redacted {
		t.Fatalf("api_key = %v", entries[0].Attrs["api_key"])
	}
	if entries[1].Attrs["runtime.token"] != Redacted {
		t.Fatalf("grouped token = %v", entries[1].Attrs["runtime.token"])
	}
	if entries[1].Attrs["runtime.attempt"] != int64(2) {
		t.Fatalf("attempt = %v", entries[1].Attrs["runtime.attempt"])
	}

	runEntries := ring.List(LogFilter{RunID: "run-1", Limit: 10})
	if len(runEntries) != 1 {
		t.Fatalf("run entries = %+v", runEntries)
	}
}
