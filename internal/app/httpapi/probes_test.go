package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fluffyTighnari/levier/internal/ops/mcpcheck"
	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/state/register"
)

type fakeProbeRunner struct {
	request probe.Request
	result  probe.Response
}

func (f *fakeProbeRunner) Run(_ context.Context, request probe.Request) probe.Response {
	f.request = request
	return f.result
}

type fakeMCPChecker struct {
	name   string
	result mcpcheck.Result
	err    error
}

func (f *fakeMCPChecker) Check(_ context.Context, name string) (mcpcheck.Result, error) {
	f.name = name
	return f.result, f.err
}

func TestAdminProbeRequiresAdmin(t *testing.T) {
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Probes:     &fakeProbeRunner{},
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/probes", "", []byte(`{"app_id":"app-1"}`))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAdminProbeValidatesTarget(t *testing.T) {
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Probes:     &fakeProbeRunner{},
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/probes", "admin-token", []byte(`{}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAdminProbeRuntimeOnly(t *testing.T) {
	runner := &fakeProbeRunner{result: probe.Response{
		OK:            true,
		RuntimeName:   "echo1",
		RuntimeSource: "request",
		Checks:        []probe.Check{{Name: "runtime.online", OK: true, Severity: probe.SeverityInfo}},
	}}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Probes:     runner,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/probes", "admin-token",
		[]byte(`{"runtime_name":"echo1"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var result probe.Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if !result.OK || result.RuntimeName != "echo1" {
		t.Fatalf("result = %+v", result)
	}
	if runner.request.RuntimeName != "echo1" || runner.request.AppID != "" {
		t.Fatalf("request = %+v", runner.request)
	}
}

func TestAdminMCPCheck(t *testing.T) {
	checker := &fakeMCPChecker{result: mcpcheck.Result{
		Reachable: true,
		Tools:     []mcpcheck.Tool{{Name: "echo"}},
		Allowed:   []string{"echo"},
		Rejected:  []string{},
	}}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		MCPCheck:   checker,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/mcp/echo/check", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var result mcpcheck.Result
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if !result.Reachable || checker.name != "echo" {
		t.Fatalf("result = %+v, name = %q", result, checker.name)
	}
}

func TestAdminMCPCheckNotFound(t *testing.T) {
	checker := &fakeMCPChecker{err: register.ErrMCPServerNotFound}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		MCPCheck:   checker,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/mcp/missing/check", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}
