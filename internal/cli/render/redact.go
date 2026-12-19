// Levier — internal/cli/render redaction helpers.
// Copyright 2026 The Levier Authors.
package render

import (
	"reflect"
	"strings"
)

// RedactMap recursively removes secret-looking values from a details map.
// It returns nil for an empty map.
func RedactMap(details map[string]any) map[string]any {
	if len(details) == 0 {
		return nil
	}
	redacted, _ := Redact(details).(map[string]any)
	if len(redacted) == 0 {
		return nil
	}
	return redacted
}

// Redact recursively replaces values stored under secret-looking keys with
// "***" (CLI-SEC-007). Non-secret metadata keys such as key_fingerprint,
// secret_configured, secret_ref and token_source are preserved.
func Redact(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if sensitiveKey(key) {
				if item == nil || item == "" {
					out[key] = item
				} else {
					out[key] = "***"
				}
				continue
			}
			out[key] = Redact(item)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if sensitiveKey(key) {
				if item == "" {
					out[key] = item
				} else {
					out[key] = "***"
				}
				continue
			}
			out[key] = RedactString(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = Redact(item)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		for index, item := range typed {
			out[index] = RedactString(item)
		}
		return out
	case string:
		return RedactString(typed)
	}
	// Handle typed maps/slices/pointers produced by domain adapters.
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			out := make(map[string]any, rv.Len())
			iter := rv.MapRange()
			for iter.Next() {
				key := iter.Key().String()
				if sensitiveKey(key) {
					if iter.Value().IsZero() {
						out[key] = nil
					} else {
						out[key] = "***"
					}
					continue
				}
				out[key] = Redact(iter.Value().Interface())
			}
			return out
		}
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for index := 0; index < rv.Len(); index++ {
			out[index] = Redact(rv.Index(index).Interface())
		}
		return out
	case reflect.Pointer, reflect.Interface:
		if !rv.IsNil() {
			return Redact(rv.Elem().Interface())
		}
	}
	return value
}

// RedactString scrubs bearer tokens and URL userinfo from a free-form string.
func RedactString(value string) string {
	if looksLikeBearer(value) {
		return "Bearer ***"
	}
	if looksLikeSecretAssignment(value) {
		return redactAssignment(value)
	}
	return redactURLUserinfo(value)
}

func redactURLUserinfo(value string) string {
	scheme := strings.Index(value, "://")
	if scheme < 0 {
		return value
	}
	start := scheme + 3
	at := strings.Index(value[start:], "@")
	if at < 0 {
		return value
	}
	end := start + at
	// Only treat it as userinfo if no path/query delimiter appears before '@'.
	if slash := strings.IndexAny(value[start:end], "/?#"); slash >= 0 {
		return value
	}
	return value[:start] + "***" + value[end:]
}

func sensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	switch lower {
	case "key_fingerprint", "secret_configured", "secret_ref", "token_source", "token_file", "authorization_present":
		return false
	}
	if lower == "authorization" || lower == "api_key" || lower == "apikey" ||
		lower == "password" || lower == "passwd" || lower == "dsn" ||
		lower == "database_url" || lower == "private_key" || lower == "provider_key" ||
		lower == "access_key" || lower == "client_secret" {
		return true
	}
	for _, suffix := range []string{"_token", "-token", "_secret", "-secret", "_password", "_passwd", "_api_key", "_apikey"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	for _, prefix := range []string{"secret_", "token_"} {
		if strings.HasPrefix(lower, prefix) && lower != "token_source" && lower != "secret_ref" && lower != "secret_configured" && lower != "token_file" {
			return true
		}
	}
	return false
}

func looksLikeBearer(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "bearer ") && len(strings.TrimSpace(value)) > len("bearer ")
}

func looksLikeSecretAssignment(value string) bool {
	lower := strings.ToLower(value)
	// example literals here are patterns, not credentials
	return strings.Contains(lower, "authorization:") || strings.Contains(lower, "token=") || strings.Contains(lower, "api_key=") // example patterns
}

func redactAssignment(value string) string {
	index := strings.IndexAny(value, "=:")
	if index < 0 {
		return "***"
	}
	return value[:index+1] + "***"
}
