// Levier — MCP runtime checks.
//
// The control plane does not execute MCP tools here. It dials the shared MCP
// runtime, opens one MCP session, lists tools through mcp.open, and closes the
// session. Secret placeholders are resolved by mcp_runtime, never by this code.
//
// Copyright 2026 The Levier Authors.
package mcpcheck

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

// ErrNotConfigured reports that no MCP runtime address is configured.
var ErrNotConfigured = errors.New("mcpcheck: MCP runtime address is not configured")

// Resolver returns one catalog entry as an mcp_runtime binding.
type Resolver interface {
	GetMCPMaterial(ctx context.Context, name string) (register.MCPMaterial, error)
}

// Tool is one tool returned by mcp.open.
type Tool struct {
	Name           string `json:"name"`
	NamespacedName string `json:"namespaced_name,omitempty"`
	Description    string `json:"description,omitempty"`
}

// Result is the POST /admin/mcp/{name}/check body.
type Result struct {
	Reachable  bool     `json:"reachable"`
	Tools      []Tool   `json:"tools"`
	Allowed    []string `json:"allowed"`
	Rejected   []string `json:"rejected"`
	Error      string   `json:"error,omitempty"`
	Fix        string   `json:"fix,omitempty"`
	DurationMS int64    `json:"duration_ms"`
}

// Options wires the checker.
type Options struct {
	Resolver Resolver
	Address  string
	Timeout  time.Duration
	Now      func() time.Time
}

// Service checks one MCP server through a running mcp_runtime.
type Service struct {
	resolver Resolver
	address  string
	timeout  time.Duration
	now      func() time.Time
}

// New returns an MCP checker. A zero timeout uses five seconds.
func New(opts Options) *Service {
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		resolver: opts.Resolver,
		address:  strings.TrimSpace(opts.Address),
		timeout:  opts.Timeout,
		now:      opts.Now,
	}
}

// Check dials mcp_runtime and opens one MCP session. It never calls a tool.
func (s *Service) Check(ctx context.Context, name string) (Result, error) {
	started := s.now()
	result := Result{
		Tools:    []Tool{},
		Allowed:  []string{},
		Rejected: []string{},
	}
	finish := func() Result {
		result.DurationMS = s.now().Sub(started).Milliseconds()
		if result.DurationMS < 0 {
			result.DurationMS = 0
		}
		return result
	}

	if s.resolver == nil {
		return finish(), errors.New("mcpcheck: resolver is not configured")
	}
	material, err := s.resolver.GetMCPMaterial(ctx, strings.TrimSpace(name))
	if err != nil {
		return finish(), err
	}
	if s.address == "" {
		result.Error = ErrNotConfigured.Error()
		result.Fix = "set mcp.runtime_addr or LEVIER_MCP_RUNTIME_ADDR"
		return finish(), nil
	}

	network, address := parseAddress(s.address)
	dialer := &net.Dialer{Timeout: s.timeout}
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		result.Error = "dial MCP runtime: " + err.Error()
		result.Fix = "start mcp-runtime and check mcp.runtime_addr"
		return finish(), nil
	}
	defer conn.Close()

	client := &rpcClient{conn: conn, reader: bufio.NewReader(conn)}
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var health struct {
		Status   string `json:"status"`
		Version  string `json:"version"`
		Sessions int    `json:"sessions"`
	}
	if err := client.call(callCtx, "mcp.health", map[string]any{}, &health); err != nil {
		result.Error = "mcp.health failed: " + err.Error()
		result.Fix = "check the mcp-runtime log and socket/TCP address"
		return finish(), nil
	}
	if health.Status != "ok" {
		result.Error = fmt.Sprintf("mcp.health status is %q", health.Status)
		result.Fix = "check the mcp-runtime log"
		return finish(), nil
	}

	params := map[string]any{
		"server_name":   material.ServerName,
		"transport":     material.Transport,
		"command":       material.Command,
		"args":          material.Args,
		"env":           material.Env,
		"url":           material.URL,
		"headers":       material.Headers,
		"allowed_tools": []string{},
		"namespace":     material.Namespace,
	}
	var opened struct {
		SessionID string `json:"session_id"`
		Tools     []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := client.call(callCtx, "mcp.open", params, &opened); err != nil {
		result.Error = "mcp.open failed: " + err.Error()
		result.Fix = "check the MCP server command/URL and its secret placeholders"
		return finish(), nil
	}

	allowedSet := make(map[string]struct{}, len(material.AllowedTools))
	for _, name := range material.AllowedTools {
		allowedSet[name] = struct{}{}
	}
	for _, tool := range opened.Tools {
		raw := strings.TrimPrefix(tool.Name, material.Namespace)
		result.Tools = append(result.Tools, Tool{
			Name:           raw,
			NamespacedName: tool.Name,
			Description:    tool.Description,
		})
		if len(allowedSet) == 0 {
			result.Allowed = append(result.Allowed, raw)
			continue
		}
		if _, ok := allowedSet[raw]; ok {
			result.Allowed = append(result.Allowed, raw)
		} else {
			result.Rejected = append(result.Rejected, raw)
		}
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = client.call(closeCtx, "mcp.close", map[string]any{"session_id": opened.SessionID}, nil)
	closeCancel()

	result.Reachable = true
	return finish(), nil
}

func parseAddress(value string) (network, address string) {
	switch {
	case strings.HasPrefix(value, "unix://"):
		return "unix", strings.TrimPrefix(value, "unix://")
	case strings.HasPrefix(value, "unix:"):
		return "unix", strings.TrimPrefix(value, "unix:")
	case strings.HasPrefix(value, "tcp://"):
		return "tcp", strings.TrimPrefix(value, "tcp://")
	case strings.Contains(value, "/") || strings.Contains(value, `\`):
		return "unix", value
	default:
		return "tcp", value
	}
}

type rpcClient struct {
	conn   net.Conn
	reader *bufio.Reader
	nextID int
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    any             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%v: %s", e.Code, e.Message)
}

func (c *rpcClient) call(ctx context.Context, method string, params any, result any) error {
	id := c.nextID
	c.nextID++
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	}
	if _, err := c.conn.Write(payload); err != nil {
		return err
	}
	for {
		line, err := c.reader.ReadBytes('\n')
		if err != nil {
			return err
		}
		var response rpcResponse
		if err := json.Unmarshal(line, &response); err != nil {
			return fmt.Errorf("invalid JSON-RPC response: %w", err)
		}
		if response.ID != id {
			continue
		}
		if response.Error != nil {
			return response.Error
		}
		if result == nil {
			return nil
		}
		if len(response.Result) == 0 {
			return errors.New("empty JSON-RPC result")
		}
		return json.Unmarshal(response.Result, result)
	}
}
