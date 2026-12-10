// Levier — internal/platform/observe
//
// Bounded structured log ring for the operator console.
//
// Copyright 2026 The Levier Authors.
package observe

import (
	"strings"
	"sync"
	"time"
)

const defaultRingCapacity = 10_000

// LogEntry is one ring record. Attrs are already redacted when they enter the
// ring through RingHandler.
type LogEntry struct {
	At      time.Time      `json:"at"`
	Level   string         `json:"level"`
	Message string         `json:"message"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// LogFilter selects entries from a Ring.
type LogFilter struct {
	Since time.Time
	Level string
	RunID string
	Limit int
}

// Ring is a bounded, concurrency-safe structured log ring.
type Ring struct {
	mu       sync.RWMutex
	capacity int
	entries  []LogEntry
	next     int
	count    int
}

// NewRing returns a ring with the requested capacity. Zero uses the default.
func NewRing(capacity int) *Ring {
	if capacity <= 0 {
		capacity = defaultRingCapacity
	}
	return &Ring{
		capacity: capacity,
		entries:  make([]LogEntry, capacity),
	}
}

// Add appends one entry, overwriting the oldest entry when full.
func (r *Ring) Add(entry LogEntry) {
	if r == nil {
		return
	}
	if entry.At.IsZero() {
		entry.At = time.Now().UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[r.next] = entry
	r.next = (r.next + 1) % r.capacity
	if r.count < r.capacity {
		r.count++
	}
}

// List returns matching entries oldest-to-newest. When more than Limit entries
// match, the newest Limit entries are returned.
func (r *Ring) List(filter LogFilter) []LogEntry {
	if r == nil {
		return nil
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.count == 0 {
		return []LogEntry{}
	}
	start := (r.next - r.count + r.capacity) % r.capacity
	result := make([]LogEntry, 0, minInt(r.count, limit))
	for index := 0; index < r.count; index++ {
		entry := r.entries[(start+index)%r.capacity]
		if filter.matches(entry) {
			result = append(result, entry)
		}
	}
	if len(result) > limit {
		result = result[len(result)-limit:]
	}
	return result
}

func (f LogFilter) matches(entry LogEntry) bool {
	if !f.Since.IsZero() && entry.At.Before(f.Since) {
		return false
	}
	if f.Level != "" && levelRank(entry.Level) < levelRank(f.Level) {
		return false
	}
	if f.RunID != "" {
		value, _ := entry.Attrs["run_id"].(string)
		if value != f.RunID {
			return false
		}
	}
	return true
}

func levelRank(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return 0
	case "info":
		return 1
	case "warn", "warning":
		return 2
	case "error":
		return 3
	default:
		return -1
	}
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}
