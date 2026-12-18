// Package modelcheck verifies that a configured model provider is reachable
// and can complete one tiny chat request.
//
// Copyright 2026 The Levier Authors.
package modelcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

// Resolver resolves one provider/model into a runtime profile, including the
// provider secret and default response parameters.
type Resolver interface {
	ResolveModelProfile(ctx context.Context, name, model string, params map[string]string) (register.ModelProfile, error)
}

// Result describes a successful live connectivity probe.
type Result struct {
	Provider  string `json:"provider"`
	Adapter   string `json:"adapter"`
	Model     string `json:"model"`
	BaseURL   string `json:"base_url,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	Reply     string `json:"reply,omitempty"`
}

// Checker performs a minimal non-streaming completion against one provider.
type Checker struct {
	resolver Resolver
	client   *http.Client
	timeout  time.Duration
}

// New builds a live provider checker.
func New(resolver Resolver) *Checker {
	return &Checker{
		resolver: resolver,
		client:   &http.Client{Timeout: 30 * time.Second},
		timeout:  25 * time.Second,
	}
}

// Check resolves the provider's default model and sends one tiny completion.
func (c *Checker) Check(ctx context.Context, name string) (Result, error) {
	if c == nil || c.resolver == nil {
		return Result{}, fmt.Errorf("modelcheck: provider resolver is not configured")
	}
	name = strings.TrimSpace(name)
	profile, err := c.resolver.ResolveModelProfile(ctx, name, "", nil)
	if err != nil {
		return Result{}, err
	}
	timeout := c.timeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	reply, err := c.complete(probeCtx, profile)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Provider:  name,
		Adapter:   profile.Adapter,
		Model:     profile.Model,
		BaseURL:   profile.BaseURL,
		LatencyMS: time.Since(started).Milliseconds(),
		Reply:     truncateReply(reply),
	}, nil
}

func (c *Checker) complete(ctx context.Context, profile register.ModelProfile) (string, error) {
	switch profile.Adapter {
	case "openai_compatible":
		return c.completeOpenAI(ctx, profile)
	case "anthropic":
		return c.completeAnthropic(ctx, profile)
	default:
		return "", fmt.Errorf("modelcheck: unsupported model adapter %q", profile.Adapter)
	}
}

func (c *Checker) completeOpenAI(ctx context.Context, profile register.ModelProfile) (string, error) {
	payload := map[string]any{
		"model": profile.Model,
		"messages": []map[string]string{
			{"role": "user", "content": "Reply with OK."},
		},
		"stream":     false,
		"max_tokens": intParam(profile.Params, "max_tokens", 64),
	}
	for _, key := range []string{"temperature", "top_p"} {
		if value := strings.TrimSpace(profile.Params[key]); value != "" {
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return "", fmt.Errorf("modelcheck: model parameter %s must be numeric", key)
			}
			payload[key] = parsed
		}
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if apiKey := strings.TrimSpace(profile.APIKey); apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	body, err := c.post(ctx, openAIEndpoint(profile.BaseURL), headers, payload, profile.APIKey)
	if err != nil {
		return "", err
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("modelcheck: decode provider response: %w", err)
	}
	if len(response.Choices) == 0 {
		return "", fmt.Errorf("modelcheck: provider returned no choices")
	}
	message := response.Choices[0].Message
	if strings.TrimSpace(message.Content) == "" {
		return strings.TrimSpace(message.ReasoningContent), nil
	}
	return strings.TrimSpace(message.Content), nil
}

func (c *Checker) completeAnthropic(ctx context.Context, profile register.ModelProfile) (string, error) {
	payload := map[string]any{
		"model":      profile.Model,
		"max_tokens": intParam(profile.Params, "max_tokens", 64),
		"messages":   []map[string]string{{"role": "user", "content": "Reply with OK."}},
	}
	for _, key := range []string{"temperature", "top_p"} {
		if value := strings.TrimSpace(profile.Params[key]); value != "" {
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return "", fmt.Errorf("modelcheck: model parameter %s must be numeric", key)
			}
			payload[key] = parsed
		}
	}
	headers := map[string]string{
		"Content-Type":      "application/json",
		"anthropic-version": "2023-06-01",
	}
	if apiKey := strings.TrimSpace(profile.APIKey); apiKey != "" {
		headers["x-api-key"] = apiKey
	}
	body, err := c.post(ctx, anthropicEndpoint(profile.BaseURL), headers, payload, profile.APIKey)
	if err != nil {
		return "", err
	}
	var response struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("modelcheck: decode provider response: %w", err)
	}
	var builder strings.Builder
	for _, part := range response.Content {
		if part.Type == "" || part.Type == "text" {
			builder.WriteString(part.Text)
		}
	}
	return strings.TrimSpace(builder.String()), nil
}

func (c *Checker) post(ctx context.Context, url string, headers map[string]string, payload any, apiKey string) ([]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("modelcheck: encode request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("modelcheck: create request: %w", err)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("modelcheck: call provider: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("modelcheck: read provider response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(body))
		if apiKey != "" {
			detail = strings.ReplaceAll(detail, apiKey, "[REDACTED]")
		}
		if len(detail) > 1000 {
			detail = detail[:1000]
		}
		return nil, fmt.Errorf("modelcheck: provider returned %s: %s", response.Status, detail)
	}
	return body, nil
}

func openAIEndpoint(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

func anthropicEndpoint(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.anthropic.com/v1"
	}
	switch {
	case strings.HasSuffix(base, "/messages"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/messages"
	default:
		return base + "/v1/messages"
	}
}

func intParam(params map[string]string, key string, fallback int) int {
	value := strings.TrimSpace(params[key])
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func truncateReply(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) <= 120 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= 120 {
		return value
	}
	return string(runes[:120]) + "…"
}
