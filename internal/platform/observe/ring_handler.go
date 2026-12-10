// Levier — internal/platform/observe
//
// slog handler that mirrors records into a bounded ring.
//
// Copyright 2026 The Levier Authors.
package observe

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// RingHandler records structured log entries in a Ring and forwards them to a
// base slog.Handler.
type RingHandler struct {
	base   slog.Handler
	ring   *Ring
	attrs  []slog.Attr
	groups []string
}

// NewRingHandler wraps base and records every handled record in ring.
func NewRingHandler(base slog.Handler, ring *Ring) *RingHandler {
	return &RingHandler{base: base, ring: ring}
}

func (h *RingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.base != nil {
		return h.base.Enabled(ctx, level)
	}
	return true
}

func (h *RingHandler) Handle(ctx context.Context, record slog.Record) error {
	if h.ring != nil {
		attrs := make(map[string]any, len(h.attrs)+record.NumAttrs())
		for _, attr := range h.attrs {
			addRingAttr(attrs, h.groups, attr)
		}
		record.Attrs(func(attr slog.Attr) bool {
			addRingAttr(attrs, h.groups, attr)
			return true
		})
		entry := LogEntry{
			At:      record.Time,
			Level:   strings.ToLower(record.Level.String()),
			Message: RedactText(record.Message),
			Attrs:   attrs,
		}
		h.ring.Add(entry)
	}
	if h.base != nil {
		return h.base.Handle(ctx, record)
	}
	return nil
}

func (h *RingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cloned := *h
	cloned.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	if h.base != nil {
		cloned.base = h.base.WithAttrs(attrs)
	}
	return &cloned
}

func (h *RingHandler) WithGroup(name string) slog.Handler {
	if strings.TrimSpace(name) == "" {
		return h
	}
	cloned := *h
	cloned.groups = append(append([]string(nil), h.groups...), name)
	if h.base != nil {
		cloned.base = h.base.WithGroup(name)
	}
	return &cloned
}

func addRingAttr(attrs map[string]any, groups []string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	key := strings.TrimSpace(attr.Key)
	if key == "" {
		return
	}
	parts := make([]string, 0, len(groups)+1)
	parts = append(parts, groups...)
	parts = append(parts, key)
	fullKey := strings.Join(parts, ".")
	if sensitiveKey(fullKey) {
		attrs[fullKey] = Redacted
		return
	}
	if attr.Value.Kind() == slog.KindGroup {
		for _, child := range attr.Value.Group() {
			addRingAttr(attrs, parts, child)
		}
		return
	}
	attrs[fullKey] = redactAttrValue(attr.Value)
}

func redactAttrValue(value slog.Value) any {
	switch value.Kind() {
	case slog.KindString:
		return RedactText(value.String())
	case slog.KindInt64:
		return value.Int64()
	case slog.KindUint64:
		return value.Uint64()
	case slog.KindFloat64:
		return value.Float64()
	case slog.KindBool:
		return value.Bool()
	case slog.KindDuration:
		return value.Duration().String()
	case slog.KindTime:
		return value.Time()
	case slog.KindAny:
		return RedactText(fmt.Sprint(value.Any()))
	default:
		return RedactText(value.String())
	}
}
