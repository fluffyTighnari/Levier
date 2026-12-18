// Levier — model provider live checker tests.
//
// Copyright 2026 The Levier Authors.
package modelcheck

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

type fakeResolver struct {
	profile register.ModelProfile
	err     error
	calls   []string
}

func (f *fakeResolver) ResolveModelProfile(_ context.Context, name, model string, params map[string]string) (register.ModelProfile, error) {
	f.calls = append(f.calls, name)
	if f.err != nil {
		return register.ModelProfile{}, f.err
	}
	profile := f.profile
	if model != "" {
		profile.Model = model
	}
	return profile, nil
}

func TestCheckOpenAICompatible(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "OK"},
			}},
		})
	}))
	defer server.Close()

	resolver := &fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "deepseek-flash",
		BaseURL: server.URL, APIKey: "sk-test",
		Params: map[string]string{"temperature": "0.2", "max_tokens": "128"},
	}}
	checker := New(resolver)
	result, err := checker.Check(context.Background(), "deepseek")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.Provider != "deepseek" || result.Model != "deepseek-flash" || result.Reply != "OK" {
		t.Fatalf("result = %+v", result)
	}
	if result.LatencyMS < 0 {
		t.Fatalf("latency = %d", result.LatencyMS)
	}
	if requestBody["model"] != "deepseek-flash" || requestBody["max_tokens"] != float64(128) ||
		requestBody["temperature"] != 0.2 {
		t.Fatalf("request body = %+v", requestBody)
	}
	if messages, ok := requestBody["messages"].([]any); !ok || len(messages) != 1 {
		t.Fatalf("messages = %+v", requestBody["messages"])
	}
}

func TestCheckAnthropic(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "sk-ant" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{"type": "text", "text": "OK"}},
		})
	}))
	defer server.Close()

	resolver := &fakeResolver{profile: register.ModelProfile{
		Provider: "anthropic", Adapter: "anthropic", Model: "claude-test",
		BaseURL: server.URL, APIKey: "sk-ant",
		Params: map[string]string{"temperature": "0.1", "top_p": "0.9"},
	}}
	result, err := New(resolver).Check(context.Background(), "claude")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.Reply != "OK" || result.Adapter != "anthropic" || result.Model != "claude-test" {
		t.Fatalf("result = %+v", result)
	}
	if requestBody["max_tokens"] != float64(64) || requestBody["temperature"] != 0.1 || requestBody["top_p"] != 0.9 {
		t.Fatalf("request body = %+v", requestBody)
	}
}

func TestCheckSurfacesProviderErrorWithoutLeakingKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid key sk-secret"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	resolver := &fakeResolver{profile: register.ModelProfile{
		Adapter: "openai_compatible", Model: "test", BaseURL: server.URL, APIKey: "sk-secret",
	}}
	_, err := New(resolver).Check(context.Background(), "bad")
	if err == nil {
		t.Fatal("Check() succeeded for 401 response")
	}
	if strings.Contains(err.Error(), "sk-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}
}

func TestEndpointNormalization(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com":   "https://api.deepseek.com/chat/completions",
		"https://api.openai.com/v1":  "https://api.openai.com/v1/chat/completions",
		"https://x/chat/completions": "https://x/chat/completions",
		"":                           "https://api.openai.com/v1/chat/completions",
	}
	for input, want := range cases {
		if got := openAIEndpoint(input); got != want {
			t.Errorf("openAIEndpoint(%q) = %q, want %q", input, got, want)
		}
	}
	anthropicCases := map[string]string{
		"https://api.anthropic.com":             "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/v1":          "https://api.anthropic.com/v1/messages",
		"https://api.anthropic.com/v1/messages": "https://api.anthropic.com/v1/messages",
		"":                                      "https://api.anthropic.com/v1/messages",
	}
	for input, want := range anthropicCases {
		if got := anthropicEndpoint(input); got != want {
			t.Errorf("anthropicEndpoint(%q) = %q, want %q", input, got, want)
		}
	}
}
