// Levier — internal/platform/observe
//
// Secret redaction helpers for logs and diagnostics.
//
// Copyright 2026 The Levier Authors.
package observe

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// Redacted is the replacement emitted for sensitive values.
const Redacted = "[REDACTED]"

var sensitiveKeys = []string{
	"authorization",
	"api_key",
	"apikey",
	"bearer",
	"cookie",
	"password",
	"secret",
	"set-cookie",
	"token",
	"x-api-key",
}

var textPatterns = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{
		pattern:     regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._~+/=-]{16,}`),
		replacement: "Bearer " + Redacted,
	},
	{
		pattern:     regexp.MustCompile(`\bsk-[A-Za-z0-9]{16,}\b`),
		replacement: Redacted,
	},
	{
		pattern:     regexp.MustCompile(`\bmw_[A-Za-z0-9+/=_-]{20,}\b`),
		replacement: Redacted,
	},
	{
		pattern:     regexp.MustCompile(`(postgres(?:ql)?://[^:\s/@]+):[^@\s/]+@`),
		replacement: `$1:` + Redacted + `@`,
	},
	{
		pattern:     regexp.MustCompile(`(?i)\b(api[_-]?key|secret|token)\s*[:=]\s*["']?[A-Za-z0-9_./+~-]{16,}["']?`),
		replacement: `$1=` + Redacted,
	},
}

// RedactValue returns Redacted for sensitive keys and the original value
// otherwise. Non-sensitive values are still scanned for common credential
// shapes so a key embedded in free-form text does not leak.
func RedactValue(key, value string) string {
	if value == "" {
		return value
	}
	if sensitiveKey(key) {
		return Redacted
	}
	return RedactText(value)
}

// RedactText replaces common credential shapes in free-form text.
func RedactText(value string) string {
	if value == "" {
		return value
	}
	for _, item := range textPatterns {
		value = item.pattern.ReplaceAllString(value, item.replacement)
	}
	return value
}

// RedactMap copies values with sensitive keys replaced.
func RedactMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	redacted := make(map[string]string, len(values))
	for key, value := range values {
		redacted[key] = RedactValue(key, value)
	}
	return redacted
}

// RedactJSON recursively redacts a JSON document. It is used on event payloads,
// tool results, and the run input/model projection before they reach a client.
//
// Invalid JSON is returned unchanged except for free-text redaction, so callers
// never lose an opaque payload just because it was not JSON.
func RedactJSON(raw json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		encoded, marshalErr := json.Marshal(RedactText(string(raw)))
		if marshalErr != nil {
			return json.RawMessage(`null`)
		}
		return encoded
	}
	encoded, err := json.Marshal(RedactAny(value))
	if err != nil {
		return json.RawMessage(`null`)
	}
	return encoded
}

// RedactAny recursively redacts maps and slices and scans strings for common
// credential shapes.
func RedactAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		redacted := make(map[string]any, len(typed))
		for key, item := range typed {
			if sensitiveKey(key) {
				redacted[key] = Redacted
				continue
			}
			redacted[key] = RedactAny(item)
		}
		return redacted
	case []any:
		redacted := make([]any, len(typed))
		for index, item := range typed {
			redacted[index] = RedactAny(item)
		}
		return redacted
	case string:
		return RedactText(typed)
	default:
		return value
	}
}

func sensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	for _, sensitive := range sensitiveKeys {
		if lower == sensitive || strings.Contains(lower, sensitive) {
			return true
		}
	}
	return false
}
