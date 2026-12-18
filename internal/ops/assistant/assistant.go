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
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

// runtimeSDKReference is generated from the Python Runtime SDK by
// scripts/generate_runtime_sdk_reference.py. Run `make assistant-sdk-reference`
// after changing public Runtime SDK APIs or docstrings.
//
//go:embed runtime_sdk_reference.txt
var runtimeSDKReference string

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

// ExplainEvent is one run event supplied to the failure explainer.
type ExplainEvent struct {
	Type    string
	Name    string
	Payload json.RawMessage
}

// ExplainTool is one tool invocation supplied to the failure explainer.
type ExplainTool struct {
	Name   string
	Status string
	Error  json.RawMessage
}

// ExplainLog is one platform log entry supplied to the failure explainer.
type ExplainLog struct {
	Level   string
	Message string
	Attrs   map[string]any
}

// ExplainInput is the bounded evidence bundle for one Run.
type ExplainInput struct {
	RunID       string
	AppID       string
	TenantID    string
	RuntimeName string
	Status      string
	Attempt     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Events      []ExplainEvent
	Tools       []ExplainTool
	Logs        []ExplainLog
}

// Explanation is the structured failure analysis shown to the operator.
type Explanation struct {
	Explanation string   `json:"explanation"`
	LikelyCause string   `json:"likely_cause"`
	NextSteps   []string `json:"next_steps"`
	Citations   []string `json:"citations"`
	Provider    string   `json:"provider,omitempty"`
	Model       string   `json:"model,omitempty"`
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
	profile, err := c.resolveDefaultProfile(ctx)
	if err != nil {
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
	return Suggestion{Content: content, Provider: profileDisplayProvider(profile), Model: profile.Model}, nil
}

func profileDisplayProvider(profile register.ModelProfile) string {
	if name := strings.TrimSpace(profile.Name); name != "" {
		return name
	}
	return profile.Provider
}

func (c *Client) resolveDefaultProfile(ctx context.Context) (register.ModelProfile, error) {
	if c == nil || c.resolver == nil {
		return register.ModelProfile{}, ErrNotConfigured
	}
	profile, err := c.resolver.ResolveDefaultModelProfile(ctx, nil)
	if errors.Is(err, register.ErrModelProviderNotFound) {
		return register.ModelProfile{}, ErrNotConfigured
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "secret is not configured") {
			return register.ModelProfile{}, ErrNotConfigured
		}
		return register.ModelProfile{}, err
	}
	return profile, nil
}

// ExplainRun asks the default model to explain a failed Run from bounded
// events, tool errors, and platform logs. Evidence is redacted first.
func (c *Client) ExplainRun(ctx context.Context, input ExplainInput) (Explanation, error) {
	if strings.TrimSpace(input.RunID) == "" {
		return Explanation{}, fmt.Errorf("assistant: run_id is required")
	}
	profile, err := c.resolveDefaultProfile(ctx)
	if err != nil {
		return Explanation{}, err
	}
	content, err := c.complete(ctx, profile, explainSystemPrompt, explainUserPrompt(input))
	if err != nil {
		return Explanation{}, err
	}
	explanation := parseExplanation(content)
	explanation.Provider = profileDisplayProvider(profile)
	explanation.Model = profile.Model
	return explanation, nil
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
	temperature, err := assistantFloatParam(profile.Params, "temperature", 0.2, 0, 2)
	if err != nil {
		return "", err
	}
	maxTokens, err := assistantIntParam(profile.Params, "max_tokens", 4096)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"model": profile.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature": temperature,
		"max_tokens":  maxTokens,
	}
	if raw := strings.TrimSpace(profile.Params["top_p"]); raw != "" {
		topP, err := assistantFloatParam(profile.Params, "top_p", 1, 0, 1)
		if err != nil {
			return "", err
		}
		payload["top_p"] = topP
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
	maxTokens, err := assistantIntParam(profile.Params, "max_tokens", 4096)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"model":      profile.Model,
		"max_tokens": maxTokens,
		"system":     system,
		"messages":   []map[string]string{{"role": "user", "content": user}},
	}
	if raw := strings.TrimSpace(profile.Params["temperature"]); raw != "" {
		temperature, err := assistantFloatParam(profile.Params, "temperature", 0.2, 0, 2)
		if err != nil {
			return "", err
		}
		payload["temperature"] = temperature
	}
	if raw := strings.TrimSpace(profile.Params["top_p"]); raw != "" {
		topP, err := assistantFloatParam(profile.Params, "top_p", 1, 0, 1)
		if err != nil {
			return "", err
		}
		payload["top_p"] = topP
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
		for name, value := range headers {
			secret := strings.TrimSpace(value)
			switch strings.ToLower(name) {
			case "authorization":
				secret = strings.TrimSpace(strings.TrimPrefix(secret, "Bearer "))
			case "x-api-key", "api-key":
			default:
				secret = ""
			}
			if secret != "" {
				detail = strings.ReplaceAll(detail, secret, "[REDACTED]")
			}
		}
		if len(detail) > 1000 {
			detail = detail[:1000]
		}
		return nil, fmt.Errorf("assistant: provider returned %s: %s", response.Status, detail)
	}
	return body, nil
}

func assistantFloatParam(params map[string]string, key string, fallback, min, max float64) (float64, error) {
	raw := strings.TrimSpace(params[key])
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || parsed < min || parsed > max {
		return 0, fmt.Errorf("assistant: model parameter %s must be between %g and %g", key, min, max)
	}
	return parsed, nil
}

func assistantIntParam(params map[string]string, key string, fallback int) (int, error) {
	raw := strings.TrimSpace(params[key])
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("assistant: model parameter %s must be a positive integer", key)
	}
	return parsed, nil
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

var sensitiveAssignment = regexp.MustCompile(`(?i)(api[_-]?key|token|secret|password|authorization)\s*[:=]\s*[^\s,;]+`)

func sensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, token := range []string{"api_key", "apikey", "token", "secret", "password", "authorization"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func redactText(value string) string {
	return sensitiveAssignment.ReplaceAllString(value, "$1=[REDACTED]")
}

func redactJSON(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return truncate(redactText(string(raw)), 2000)
	}
	encoded, err := json.Marshal(redactValue(value))
	if err != nil {
		return truncate(redactText(string(raw)), 2000)
	}
	return truncate(string(encoded), 2000)
}

func redactValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			if sensitiveKey(key) {
				typed[key] = "[REDACTED]"
				continue
			}
			typed[key] = redactValue(item)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = redactValue(item)
		}
		return typed
	case string:
		return redactText(typed)
	default:
		return value
	}
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

func explainUserPrompt(input ExplainInput) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "Run: %s\nApp: %s\nTenant: %s\nRuntime: %s\nStatus: %s\nAttempt: %d\nCreated: %s\nUpdated: %s\n",
		input.RunID, input.AppID, input.TenantID, input.RuntimeName,
		input.Status, input.Attempt, input.CreatedAt.Format(time.RFC3339),
		input.UpdatedAt.Format(time.RFC3339))
	builder.WriteString("\nEvents (oldest first):\n")
	if len(input.Events) == 0 {
		builder.WriteString("(none)\n")
	}
	for index, event := range input.Events {
		if index >= 80 {
			builder.WriteString("(truncated)\n")
			break
		}
		fmt.Fprintf(&builder, "%d. %s/%s %s\n", index+1, event.Type, event.Name, redactJSON(event.Payload))
	}
	builder.WriteString("\nTool invocations:\n")
	if len(input.Tools) == 0 {
		builder.WriteString("(none)\n")
	}
	for index, tool := range input.Tools {
		if index >= 40 {
			builder.WriteString("(truncated)\n")
			break
		}
		fmt.Fprintf(&builder, "%d. %s status=%s error=%s\n", index+1, tool.Name, tool.Status, redactJSON(tool.Error))
	}
	builder.WriteString("\nPlatform logs:\n")
	if len(input.Logs) == 0 {
		builder.WriteString("(none)\n")
	}
	for index, entry := range input.Logs {
		if index >= 80 {
			builder.WriteString("(truncated)\n")
			break
		}
		fmt.Fprintf(&builder, "%d. [%s] %s %s\n", index+1, entry.Level,
			truncate(redactText(entry.Message), 1200), redactJSON(mustJSON(entry.Attrs)))
	}
	builder.WriteString("\nReturn the strict JSON object now.")
	return builder.String()
}

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return encoded
}

func parseExplanation(content string) Explanation {
	cleaned := strings.TrimSpace(stripFence(content))
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start >= 0 && end > start {
		var explanation Explanation
		if err := json.Unmarshal([]byte(cleaned[start:end+1]), &explanation); err == nil {
			if explanation.NextSteps == nil {
				explanation.NextSteps = []string{}
			}
			if explanation.Citations == nil {
				explanation.Citations = []string{}
			}
			return explanation
		}
	}
	return Explanation{
		Explanation: cleaned,
		NextSteps:   []string{},
		Citations:   []string{},
	}
}

const explainSystemPrompt = `You are a senior Levier operator explaining a failed Run.
Use only the supplied run metadata, events, tool invocations, and platform logs.
Return one strict JSON object with this exact shape:
{"explanation":"...","likely_cause":"...","next_steps":["..."],"citations":["event:TYPE/NAME","log:message"]}
Rules:
- No markdown fences and no prose outside JSON.
- State uncertainty instead of inventing facts.
- Citations must reference supplied events, tools, or logs.
- Never repeat secrets; the evidence is already redacted.
- Keep explanation under 300 words and at most 6 next steps.
`

func buildSystemPrompt(reference string) string {
	return `You are a senior Levier runtime engineer.
Rewrite the complete runtime.py file for the user's goal.

Rules:
- Output only Python source. No markdown fences, no explanation.
- Keep this entry point shape:
  from levier import Context, Runtime

  async def run(ctx: Context) -> str:
      ...

  if __name__ == "__main__":
      Runtime.start(run)
- Use only the Levier APIs listed in the SDK reference below. Do not invent methods, imports, types, fields, or configuration keys that are not in it.
- Return "completed" at the end of run(), or "waiting" only when pausing with ctx.wait(state).
- Keep the file runnable with the Levier runtime SDK and no external dependencies unless the goal explicitly requires them.

Levier Runtime SDK public API reference:
` + strings.TrimSpace(reference) + "\n"
}

var systemPrompt = buildSystemPrompt(runtimeSDKReference)

func userPrompt(instruction, current string) string {
	return "Goal:\n" + instruction + "\n\nCurrent runtime.py:\n```python\n" + current + "\n```\n\nReturn the complete replacement runtime.py."
}
