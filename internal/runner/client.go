// Levier — runner HTTP client.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

// Client talks to the control plane's /runner endpoints.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client
}

// NewClient validates the control-plane URL and returns a runner client.
func NewClient(server, token string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(server))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("runner server must be an http(s) URL")
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("runner token is required")
	}
	return &Client{
		base:  parsed,
		token: token,
		http: &http.Client{
			Timeout: 15 * time.Second,
		},
	}, nil
}

// APIError is one non-2xx control-plane response.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Code)
	}
	return e.Message
}

type registerResponse struct {
	HeartbeatIntervalMS int64                         `json:"heartbeat_interval_ms"`
	Processes           []runnerstore.ManagedProcess  `json:"processes"`
	SandboxTasks        []runnerstore.SandboxTask     `json:"sandbox_tasks,omitempty"`
	AppInitTasks        []runnerstore.AppInitTask     `json:"app_init_tasks,omitempty"`
	RuntimeInitTasks    []runnerstore.RuntimeInitTask `json:"runtime_init_tasks,omitempty"`
}

type heartbeatResponse struct {
	Processes        []runnerstore.ManagedProcess  `json:"processes"`
	SandboxTasks     []runnerstore.SandboxTask     `json:"sandbox_tasks,omitempty"`
	AppInitTasks     []runnerstore.AppInitTask     `json:"app_init_tasks,omitempty"`
	RuntimeInitTasks []runnerstore.RuntimeInitTask `json:"runtime_init_tasks,omitempty"`
}

// AppInitIdentity is the one-time App identity returned for a claimed task.
type AppInitIdentity struct {
	AppID   string `json:"app_id"`
	AppName string `json:"app_name"`
	APIKey  string `json:"api_key"`
}

type desiredResponse struct {
	Processes []runnerstore.ManagedProcess `json:"processes"`
}

// Register registers this runner and its secret-free spec catalog.
func (c *Client) Register(ctx context.Context, registration runnerstore.Registration) (int64, []runnerstore.ManagedProcess, []runnerstore.SandboxTask, []runnerstore.AppInitTask, []runnerstore.RuntimeInitTask, error) {
	var response registerResponse
	if err := c.do(ctx, http.MethodPost, "/runner/register", registration, &response); err != nil {
		return 0, nil, nil, nil, nil, err
	}
	if response.HeartbeatIntervalMS <= 0 {
		response.HeartbeatIntervalMS = 2000
	}
	return response.HeartbeatIntervalMS, response.Processes, response.SandboxTasks, response.AppInitTasks, response.RuntimeInitTasks, nil
}

// Heartbeat renews the runner lease and returns desired process state, pending
// sandbox tasks, host-side App init tasks, and host Runtime init tasks.
func (c *Client) Heartbeat(ctx context.Context, runnerID string, heartbeat runnerstore.Heartbeat) ([]runnerstore.ManagedProcess, []runnerstore.SandboxTask, []runnerstore.AppInitTask, []runnerstore.RuntimeInitTask, error) {
	var response heartbeatResponse
	if err := c.do(ctx, http.MethodPost, "/runner/"+url.PathEscape(runnerID)+"/heartbeat", heartbeat, &response); err != nil {
		return nil, nil, nil, nil, err
	}
	return response.Processes, response.SandboxTasks, response.AppInitTasks, response.RuntimeInitTasks, nil
}

// AppInitIdentity requests the one-time identity/key for a claimed task.
func (c *Client) AppInitIdentity(ctx context.Context, runnerID, taskID string) (AppInitIdentity, error) {
	var response AppInitIdentity
	err := c.do(ctx, http.MethodPost,
		"/runner/"+url.PathEscape(runnerID)+"/app-init/"+url.PathEscape(taskID)+"/identity",
		map[string]any{}, &response)
	return response, err
}

// CompleteAppInitTask reports the host-side paths or error for one task.
func (c *Client) CompleteAppInitTask(ctx context.Context, runnerID, taskID string, result runnerstore.AppInitResult) error {
	return c.do(ctx, http.MethodPost,
		"/runner/"+url.PathEscape(runnerID)+"/app-init/"+url.PathEscape(taskID)+"/result",
		result, nil)
}

// CompleteRuntimeInitTask reports the host-side local Runtime init result.
func (c *Client) CompleteRuntimeInitTask(ctx context.Context, runnerID, taskID string, result runnerstore.RuntimeInitResult) error {
	return c.do(ctx, http.MethodPost,
		"/runner/"+url.PathEscape(runnerID)+"/runtime-init/"+url.PathEscape(taskID)+"/result",
		result, nil)
}

// Desired fetches desired process state explicitly.
func (c *Client) Desired(ctx context.Context, runnerID string) ([]runnerstore.ManagedProcess, error) {
	var response desiredResponse
	if err := c.do(ctx, http.MethodGet, "/runner/"+url.PathEscape(runnerID)+"/desired", nil, &response); err != nil {
		return nil, err
	}
	return response.Processes, nil
}

// Logs sends one bounded stdout/stderr batch.
func (c *Client) Logs(ctx context.Context, runnerID string, entries []runnerstore.LogInput) error {
	if len(entries) == 0 {
		return nil
	}
	return c.do(ctx, http.MethodPost, "/runner/"+url.PathEscape(runnerID)+"/logs",
		map[string]any{"entries": entries}, nil)
}

// CompleteSandboxTask reports one sandbox result back to the control plane.
func (c *Client) CompleteSandboxTask(ctx context.Context, runnerID, taskID string, result runnerstore.SandboxResult) error {
	return c.do(ctx, http.MethodPost,
		"/runner/"+url.PathEscape(runnerID)+"/sandbox/"+url.PathEscape(taskID)+"/result",
		result, nil)
}

func (c *Client) do(ctx context.Context, method, path string, payload any, target any) error {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode runner request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, body)
	if err != nil {
		return fmt.Errorf("create runner request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("runner request %s %s: %w", method, path, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read runner response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(responseBody, &envelope)
		message := envelope.Error.Message
		if message == "" {
			message = strings.TrimSpace(string(responseBody))
		}
		if message == "" {
			message = response.Status
		}
		return &APIError{
			Status:  response.StatusCode,
			Code:    envelope.Error.Code,
			Message: fmt.Sprintf("runner request %s %s: %s", method, path, message),
		}
	}
	if target == nil {
		return nil
	}
	if err := json.Unmarshal(responseBody, target); err != nil {
		return fmt.Errorf("decode runner response: %w", err)
	}
	return nil
}
