package mcpcheck

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/register"
)

type fakeResolver struct {
	material register.MCPMaterial
	err      error
}

func (f fakeResolver) GetMCPMaterial(context.Context, string) (register.MCPMaterial, error) {
	return f.material, f.err
}

func testMaterial() register.MCPMaterial {
	return register.MCPMaterial{
		ServerName:   "echo",
		Transport:    "stdio",
		Command:      "python",
		Namespace:    "mcp__echo__",
		AllowedTools: []string{"echo"},
	}
}

func startFakeMCP(t *testing.T, handler func(method string, params map[string]any) (any, error)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		scanner := bufio.NewScanner(conn)
		writer := bufio.NewWriter(conn)
		for scanner.Scan() {
			var request struct {
				JSONRPC string         `json:"jsonrpc"`
				ID      int            `json:"id"`
				Method  string         `json:"method"`
				Params  map[string]any `json:"params"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
				continue
			}
			result, err := handler(request.Method, request.Params)
			response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
			if err != nil {
				response["error"] = map[string]any{"code": "TEST_ERROR", "message": err.Error()}
			} else {
				response["result"] = result
			}
			encoded, _ := json.Marshal(response)
			_, _ = writer.Write(append(encoded, '\n'))
			_ = writer.Flush()
		}
	}()
	return listener.Addr().String()
}

func TestCheckListsAndFiltersTools(t *testing.T) {
	address := startFakeMCP(t, func(method string, _ map[string]any) (any, error) {
		switch method {
		case "mcp.health":
			return map[string]any{"status": "ok"}, nil
		case "mcp.open":
			return map[string]any{
				"session_id": "session-1",
				"tools": []map[string]any{
					{"name": "mcp__echo__echo", "description": "echo input"},
					{"name": "mcp__echo__secret", "description": "not allowed"},
				},
			}, nil
		case "mcp.close":
			return map[string]any{}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	checker := New(Options{
		Resolver: fakeResolver{material: testMaterial()},
		Address:  address,
		Timeout:  2 * time.Second,
	})
	result, err := checker.Check(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !result.Reachable || result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Tools) != 2 || len(result.Allowed) != 1 || len(result.Rejected) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if result.Allowed[0] != "echo" || result.Rejected[0] != "secret" {
		t.Fatalf("allowed/rejected = %v / %v", result.Allowed, result.Rejected)
	}
}

func TestCheckReportsHealthFailure(t *testing.T) {
	address := startFakeMCP(t, func(method string, _ map[string]any) (any, error) {
		return nil, errors.New("runtime unhealthy")
	})
	checker := New(Options{
		Resolver: fakeResolver{material: testMaterial()},
		Address:  address,
		Timeout:  2 * time.Second,
	})
	result, err := checker.Check(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.Reachable || !strings.Contains(result.Error, "mcp.health") {
		t.Fatalf("result = %+v", result)
	}
}

func TestCheckWithoutAddressReturnsActionableResult(t *testing.T) {
	checker := New(Options{Resolver: fakeResolver{material: testMaterial()}})
	result, err := checker.Check(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.Reachable || !strings.Contains(result.Error, "not configured") || result.Fix == "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestCheckUnreachableRuntime(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	checker := New(Options{
		Resolver: fakeResolver{material: testMaterial()},
		Address:  address,
		Timeout:  200 * time.Millisecond,
	})
	result, err := checker.Check(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if result.Reachable || !strings.Contains(result.Error, "dial MCP runtime") {
		t.Fatalf("result = %+v", result)
	}
}

func TestCheckMissingCatalogEntry(t *testing.T) {
	checker := New(Options{
		Resolver: fakeResolver{err: register.ErrMCPServerNotFound},
		Address:  "127.0.0.1:1",
	})
	if _, err := checker.Check(context.Background(), "missing"); !errors.Is(err, register.ErrMCPServerNotFound) {
		t.Fatalf("Check() error = %v", err)
	}
}
