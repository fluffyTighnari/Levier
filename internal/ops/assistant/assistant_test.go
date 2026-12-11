// Levier — internal/ops/assistant
//
// Runtime AI proposal tests.
//
// Copyright 2026 The Levier Authors.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

type fakeResolver struct {
	profile register.ModelProfile
	err     error
}

func (f fakeResolver) ResolveDefaultModelProfile(context.Context, map[string]string) (register.ModelProfile, error) {
	return f.profile, f.err
}

func TestSuggestRuntimeOpenAICompatible(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if !strings.Contains(body["messages"].([]any)[1].(map[string]any)["content"].(string), "Current runtime.py") {
			t.Error("user prompt does not include the current file")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "```python\nfrom levier import Context, Runtime\n\n\nasync def run(ctx: Context) -> str:\n    await ctx.reply('hello')\n    return 'completed'\n\n\nif __name__ == '__main__':\n    Runtime.start(run)\n```"},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
	}})
	suggestion, err := client.SuggestRuntime(context.Background(), "reply hello", "old")
	if err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
	if strings.Contains(suggestion.Content, "```") || !strings.Contains(suggestion.Content, "async def run") {
		t.Fatalf("content = %q", suggestion.Content)
	}
	if suggestion.Model != "test-model" || suggestion.Provider != "openai" {
		t.Fatalf("suggestion = %+v", suggestion)
	}
}

func TestSuggestRuntimeAnthropic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{"text": "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    return 'completed'\n"}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "anthropic", Adapter: "anthropic", Model: "claude-test",
		BaseURL: server.URL, APIKey: "secret",
	}})
	suggestion, err := client.SuggestRuntime(context.Background(), "do work", "old")
	if err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
	if !strings.Contains(suggestion.Content, "async def run") {
		t.Fatalf("content = %q", suggestion.Content)
	}
}

func TestSuggestRuntimeNotConfigured(t *testing.T) {
	client := New(fakeResolver{err: register.ErrModelProviderNotFound})
	if _, err := client.SuggestRuntime(context.Background(), "goal", "old"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error = %v", err)
	}
	if _, err := New(nil).SuggestRuntime(context.Background(), "goal", "old"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil resolver error = %v", err)
	}
}
