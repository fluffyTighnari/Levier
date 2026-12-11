// Package assistant turns a plain-language goal into a complete runtime.py.
//
// It resolves the default model provider through the registry, calls the
// provider's chat API, and returns a proposal. It never writes a file; the
// caller must show the diff and obtain confirmation.
//
// Copyright 2026 The Levier Authors.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

// ErrNotConfigured reports that no usable default model provider exists.
var ErrNotConfigured = errors.New("assistant: default model provider is not configured")

// ProfileResolver resolves the provider selected for assistant calls.
type ProfileResolver interface {
	ResolveDefaultModelProfile(ctx context.Context, params map[string]string) (register.ModelProfile, error)
}

// Suggestion is one generated runtime.py proposal.
type Suggestion struct {
	Content  string
	Provider string
	Model    string
}

// Client calls an OpenAI-compatible or Anthropic chat API.
type Client struct {
	resolver ProfileResolver
	http     *http.Client
}

// New builds an assistant client.
func New(resolver ProfileResolver) *Client {
	return &Client{
		resolver: resolver,
		http:     &http.Client{Timeout: 75 * time.Second},
	}
}

// SuggestRuntime asks the default model to rewrite runtime.py for one goal.
func (c *Client) SuggestRuntime(ctx context.Context, instruction, current string) (Suggestion, error) {
	if c == nil || c.resolver == nil {
		return Suggestion{}, ErrNotConfigured
	}
	instruction = strings.TrimSpace(instruction)
	current = strings.TrimSpace(current)
	if instruction == "" {
		return Suggestion{}, fmt.Errorf("assistant: instruction is required")
	}
	if len(instruction) > 4000 {
		return Suggestion{}, fmt.Errorf("assistant: instruction is too long")
	}
	if current == "" {
		current = "# The project is empty.\n"
	}
	profile, err := c.resolver.ResolveDefaultModelProfile(ctx, nil)
	if errors.Is(err, register.ErrModelProviderNotFound) {
		return Suggestion{}, ErrNotConfigured
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "secret is not configured") {
			return Suggestion{}, ErrNotConfigured
		}
		return Suggestion{}, err
	}
	content, err := c.complete(ctx, profile, systemPrompt, userPrompt(instruction, current))
	if err != nil {
		return Suggestion{}, err
	}
	content = stripFence(content)
	if strings.TrimSpace(content) == "" {
		return Suggestion{}, fmt.Errorf("assistant: provider returned an empty file")
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return Suggestion{Content: content, Provider: profile.Provider, Model: profile.Model}, nil
}

func (c *Client) complete(ctx context.Context, profile register.ModelProfile, system, user string) (string, error) {
	switch profile.Adapter {
	case "openai_compatible":
		return c.completeOpenAI(ctx, profile, system, user)
	case "anthropic":
		return c.completeAnthropic(ctx, profile, system, user)
	default:
		return "", fmt.Errorf("assistant: unsupported model adapter %q", profile.Adapter)
	}
}

func (c *Client) completeOpenAI(ctx context.Context, profile register.ModelProfile, system, user string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	payload := map[string]any{
		"model": profile.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature": 0.2,
		"max_tokens":  4096,
	}
	body, err := c.post(ctx, base+"/chat/completions", map[string]string{
		"Authorization": "Bearer " + profile.APIKey,
		"Content-Type":  "application/json",
	}, payload)
	if err != nil {
		return "", err
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("assistant: decode provider response: %w", err)
	}
	if len(response.Choices) == 0 {
		return "", fmt.Errorf("assistant: provider returned no choices")
	}
	return response.Choices[0].Message.Content, nil
}

func (c *Client) completeAnthropic(ctx context.Context, profile register.ModelProfile, system, user string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com/v1"
	}
	payload := map[string]any{
		"model":      profile.Model,
		"max_tokens": 4096,
		"system":     system,
		"messages":   []map[string]string{{"role": "user", "content": user}},
	}
	body, err := c.post(ctx, base+"/messages", map[string]string{
		"x-api-key":         profile.APIKey,
		"anthropic-version": "2023-06-01",
		"Content-Type":      "application/json",
	}, payload)
	if err != nil {
		return "", err
	}
	var response struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("assistant: decode provider response: %w", err)
	}
	var builder strings.Builder
	for _, part := range response.Content {
		builder.WriteString(part.Text)
	}
	return builder.String(), nil
}

func (c *Client) post(ctx context.Context, url string, headers map[string]string, payload any) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("assistant: encode request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("assistant: create request: %w", err)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("assistant: call provider: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("assistant: read provider response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 1000 {
			detail = detail[:1000]
		}
		return nil, fmt.Errorf("assistant: provider returned %s: %s", response.Status, detail)
	}
	return body, nil
}

func stripFence(value string) string {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "```") {
		return value
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return value
	}
	lines = lines[1:]
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

const systemPrompt = `You are a senior Levier runtime engineer.
Rewrite the complete runtime.py file for the user's goal.

Rules:
- Output only Python source. No markdown fences, no explanation.
- Keep this shape: from levier import Context, Runtime; async def run(ctx: Context) -> str; if __name__ == "__main__": Runtime.start(run)
- Use only these Levier APIs:
  - ctx.input: list of messages; ctx.input[-1].content is the last user text
  - ctx.params: run parameters
  - ctx.session_id and ctx.cancelled
  - await ctx.reply(text)
  - tools = await ctx.toolbox()
  - reply = await ctx.chat(ctx.input, tools=tools)
  - results = await ctx.invoke_all(reply, toolbox=tools)
  - await ctx.checkpoint(state) and answer = await ctx.wait(state)
- Do not invent methods, imports, or configuration keys.
- Return "completed" at the end of run().
- Keep the file runnable with the Levier runtime SDK and no external dependencies unless the goal explicitly requires them.
`

func userPrompt(instruction, current string) string {
	return "Goal:\n" + instruction + "\n\nCurrent runtime.py:\n```python\n" + current + "\n```\n\nReturn the complete replacement runtime.py."
}
