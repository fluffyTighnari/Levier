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
		if body["temperature"] != 0.2 || body["max_tokens"] != float64(4096) {
			t.Errorf("default model params = temperature:%v max_tokens:%v", body["temperature"], body["max_tokens"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "```python\nfrom levier import Context, Runtime\n\n\nasync def run(ctx: Context) -> str:\n    await ctx.reply('hello')\n    return 'completed'\n\n\nif __name__ == '__main__':\n    Runtime.start(run)\n```"},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Name: "deepseek", Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
	}})
	suggestion, err := client.SuggestRuntime(context.Background(), "reply hello", "old")
	if err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
	if strings.Contains(suggestion.Content, "```") || !strings.Contains(suggestion.Content, "async def run") {
		t.Fatalf("content = %q", suggestion.Content)
	}
	if suggestion.Model != "test-model" || suggestion.Provider != "deepseek" {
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
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["max_tokens"] != float64(1024) || body["temperature"] != 0.4 || body["top_p"] != 0.8 {
			t.Errorf("model params = max_tokens:%v temperature:%v top_p:%v",
				body["max_tokens"], body["temperature"], body["top_p"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{{"text": "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    return 'completed'\n"}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "anthropic", Adapter: "anthropic", Model: "claude-test",
		BaseURL: server.URL, APIKey: "secret",
		Params: map[string]string{"temperature": "0.4", "top_p": "0.8", "max_tokens": "1024"},
	}})
	suggestion, err := client.SuggestRuntime(context.Background(), "do work", "old")
	if err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
	if !strings.Contains(suggestion.Content, "async def run") {
		t.Fatalf("content = %q", suggestion.Content)
	}
}

func TestSuggestRuntimeUsesResponseStrategyParams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["temperature"] != 0.35 || body["top_p"] != 0.9 || body["max_tokens"] != float64(2048) {
			t.Errorf("model params = temperature:%v top_p:%v max_tokens:%v",
				body["temperature"], body["top_p"], body["max_tokens"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "async def run(ctx):\n    return 'completed'\n"},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
		Params: map[string]string{"temperature": "0.35", "top_p": "0.9", "max_tokens": "2048"},
	}})
	if _, err := client.SuggestRuntime(context.Background(), "do work", "old"); err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
}

func TestSuggestRuntimeRejectsInvalidResponseStrategy(t *testing.T) {
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: "http://127.0.0.1:1", APIKey: "secret",
		Params: map[string]string{"temperature": "9"},
	}})
	if _, err := client.SuggestRuntime(context.Background(), "do work", "old"); err == nil ||
		!strings.Contains(err.Error(), "temperature") {
		t.Fatalf("error = %v", err)
	}
}

func TestProviderErrorRedactsAPIKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid key sk-secret"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "sk-secret",
	}})
	_, err := client.SuggestRuntime(context.Background(), "do work", "old")
	if err == nil {
		t.Fatal("SuggestRuntime() succeeded for 401 response")
	}
	if strings.Contains(err.Error(), "sk-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v", err)
	}
}

func TestExplainRunRedactsAndParsesJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		messages := body["messages"].([]any)
		user := messages[1].(map[string]any)["content"].(string)
		if strings.Contains(user, "sk-live") {
			t.Error("prompt leaked a secret")
		}
		if !strings.Contains(user, "[REDACTED]") {
			t.Error("prompt did not contain redaction marker")
		}
		if !strings.Contains(user, "TOOL_ERROR") {
			t.Error("prompt missing event type")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": `{"explanation":"tool timed out","likely_cause":"slow tool","next_steps":["raise timeout"],"citations":["event:TOOL_ERROR/timeout"]}`},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
	}})
	explanation, err := client.ExplainRun(context.Background(), ExplainInput{
		RunID: "run-1", AppID: "app-1", RuntimeName: "echo1", Status: "failed",
		Events: []ExplainEvent{{
			Type: "TOOL_ERROR", Name: "timeout",
			Payload: json.RawMessage(`{"api_key":"sk-live","detail":"tool timed out"}`),
		}},
		Logs: []ExplainLog{{
			Level: "error", Message: "request failed token=sk-live",
			Attrs: map[string]any{"run_id": "run-1", "token": "sk-live"},
		}},
	})
	if err != nil {
		t.Fatalf("ExplainRun() error = %v", err)
	}
	if explanation.LikelyCause != "slow tool" || len(explanation.NextSteps) != 1 {
		t.Fatalf("explanation = %+v", explanation)
	}
	if explanation.Provider != "openai" || explanation.Model != "test-model" {
		t.Fatalf("provider metadata = %+v", explanation)
	}
}

func TestExplainRunFallsBackToText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "The run failed before dispatch."},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
	}})
	explanation, err := client.ExplainRun(context.Background(), ExplainInput{RunID: "run-1", Status: "failed"})
	if err != nil {
		t.Fatalf("ExplainRun() error = %v", err)
	}
	if explanation.Explanation != "The run failed before dispatch." {
		t.Fatalf("explanation = %+v", explanation)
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

func TestSystemPromptIncludesGeneratedSDKReference(t *testing.T) {
	reference := strings.TrimSpace(runtimeSDKReference)
	if reference == "" {
		t.Fatal("embedded Runtime SDK reference is empty")
	}
	if !strings.Contains(systemPrompt, reference) {
		t.Fatal("system prompt does not include the generated Runtime SDK reference")
	}
	for _, want := range []string{
		"class RunContext (alias: Context)",
		"async emit_custom(",
		"register_tool(",
		"async call_tool(",
		"async agent(",
		"class Toolbox(Sequence[Tool])",
		"class RuntimeCapabilities",
		"class ProviderRouter",
		"class ReactAgent",
		"def register_ask_human(",
	} {
		if !strings.Contains(reference, want) {
			t.Errorf("generated Runtime SDK reference is missing %q", want)
		}
	}
}

func TestSuggestRuntimeSendsSDKReferenceToProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" {
			t.Fatalf("messages = %+v", body.Messages)
		}
		if !strings.Contains(body.Messages[0].Content, strings.TrimSpace(runtimeSDKReference)) {
			t.Error("provider system message does not include the generated SDK reference")
		}
		if !strings.Contains(body.Messages[0].Content, "async emit_custom(") {
			t.Error("provider system message is missing SDK methods beyond the old summary")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "async def run(ctx):\n    return 'completed'\n"},
			}},
		})
	}))
	defer server.Close()
	client := New(fakeResolver{profile: register.ModelProfile{
		Provider: "openai", Adapter: "openai_compatible", Model: "test-model",
		BaseURL: server.URL, APIKey: "secret",
	}})
	if _, err := client.SuggestRuntime(context.Background(), "emit a custom event", "old"); err != nil {
		t.Fatalf("SuggestRuntime() error = %v", err)
	}
}
