// Levier — internal/platform/observe
//
// JSON redaction tests.
//
// Copyright 2026 The Levier Authors.
package observe

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactText(t *testing.T) {
	openAIKey := "sk-" + strings.Repeat("a", 24)
	bearer := "Bearer " + strings.Repeat("b", 24)
	appKey := "mw_" + strings.Repeat("c", 24)
	postgres := "postgres://user:real-password@db.example/levier"

	input := strings.Join([]string{openAIKey, bearer, appKey, postgres}, " ")
	got := RedactText(input)
	for _, secret := range []string{openAIKey, bearer, appKey, "real-password"} {
		if strings.Contains(got, secret) {
			t.Fatalf("RedactText leaked %q in %q", secret, got)
		}
	}
	if !strings.Contains(got, Redacted) {
		t.Fatalf("RedactText = %q, want redaction marker", got)
	}
	if plain := RedactText("ordinary text"); plain != "ordinary text" {
		t.Fatalf("plain text changed: %q", plain)
	}
}

func TestRedactJSON(t *testing.T) {
	openAIKey := "sk-" + strings.Repeat("a", 24)
	raw := json.RawMessage(`{
		"input": [{"role": "user", "content": "please use ` + openAIKey + `"}],
		"api_key": "not-a-real-value",
		"nested": {"Authorization": "Bearer ` + strings.Repeat("b", 24) + `", "ok": true},
		"count": 3
	}`)

	got := string(RedactJSON(raw))
	for _, secret := range []string{openAIKey, "not-a-real-value", "Bearer " + strings.Repeat("b", 24)} {
		if strings.Contains(got, secret) {
			t.Fatalf("RedactJSON leaked %q in %s", secret, got)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("decode redacted JSON: %v (%s)", err, got)
	}
	if decoded["api_key"] != Redacted {
		t.Fatalf("api_key = %v", decoded["api_key"])
	}
	nested, _ := decoded["nested"].(map[string]any)
	if nested["Authorization"] != Redacted || nested["ok"] != true {
		t.Fatalf("nested = %+v", nested)
	}
	if decoded["count"] != float64(3) {
		t.Fatalf("count = %v", decoded["count"])
	}
	input, _ := decoded["input"].([]any)
	content, _ := input[0].(map[string]any)["content"].(string)
	if strings.Contains(content, openAIKey) || !strings.Contains(content, Redacted) {
		t.Fatalf("input content = %q", content)
	}
}

func TestRedactJSONInvalidDocument(t *testing.T) {
	key := "sk-" + strings.Repeat("d", 24)
	got := string(RedactJSON(json.RawMessage("not-json " + key)))
	if strings.Contains(got, key) {
		t.Fatalf("invalid document leaked key: %s", got)
	}
}
