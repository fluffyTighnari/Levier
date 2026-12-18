// Levier — internal/app/httpapi
//
// OpenAPI syntax and HTTP route consistency test.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOpenAPIMatchesHTTPRoutes(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "api", "openapi.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	var doc struct {
		OpenAPI string                    `yaml:"openapi"`
		Paths   map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse OpenAPI: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}

	expected := map[string][]string{
		"/meta":                           {"get"},
		"/status":                         {"get"},
		"/healthz":                        {"get"},
		"/readyz":                         {"get"},
		"/metrics":                        {"get"},
		"/admin/apps":                     {"get", "post"},
		"/admin/apps/{app_id}":            {"delete"},
		"/admin/apps/{app_id}/rotate-key": {"post"},
		"/admin/apps/{app_id}/status":     {"put"},
		"/admin/apps/{app_id}/binding":    {"delete", "get", "put"},
		"/admin/app-bindings":             {"get"},
		"/admin/pairs":                    {"get", "post"},
		"/admin/pairs/{pair_id}":          {"delete", "put"},
		"/admin/pairs/{pair_id}/probe":    {"post"},
		"/admin/runs":                     {"get"},
		"/admin/runs/{run_id}":            {"get"},
		"/admin/runs/{run_id}/timeline":   {"get"},
		"/admin/runs/{run_id}/cancel":     {"post"},
		"/admin/runs/{run_id}/resume":     {"post"},
		"/admin/daemons":                  {"get"},
		"/admin/tasks":                    {"get"},
		"/admin/logs":                     {"get"},
		"/admin/tools":                    {"get"},
		"/admin/audit":                    {"get"},
		"/admin/assistant/explain":        {"post"},
		"/admin/mcp":                      {"get", "post"},
		"/admin/mcp/{name}":               {"delete", "get"},
		"/admin/mcp/{name}/check":         {"post"},
		"/admin/probes":                   {"post"},
		"/runner/register":                {"post"},
		"/runner/{runner_id}/heartbeat":   {"post"},
		"/runner/{runner_id}/desired":     {"get"},
		"/runner/{runner_id}/logs":        {"post"},
		"/runner/{runner_id}/sandbox/{task_id}/result":            {"post"},
		"/runner/{runner_id}/app-init/{task_id}/identity":         {"post"},
		"/runner/{runner_id}/app-init/{task_id}/result":           {"post"},
		"/runner/{runner_id}/runtime-init/{task_id}/result":       {"post"},
		"/admin/app-init-tasks":                                   {"post"},
		"/admin/app-init-tasks/{task_id}":                         {"get"},
		"/admin/runtime-init-tasks":                               {"post"},
		"/admin/runtime-init-tasks/{task_id}":                     {"get"},
		"/admin/runners":                                          {"get"},
		"/admin/runner/setup":                                     {"get"},
		"/admin/managed-processes":                                {"get"},
		"/admin/managed-processes/{name}/start":                   {"post"},
		"/admin/managed-processes/{name}/stop":                    {"post"},
		"/admin/managed-processes/{name}/logs":                    {"get"},
		"/admin/runtimes":                                         {"get", "post"},
		"/admin/runtimes/adopt":                                   {"post"},
		"/admin/runtimes/import":                                  {"post"},
		"/admin/runtimes/register":                                {"post"},
		"/admin/runtimes/{name}":                                  {"delete", "get", "patch"},
		"/admin/runtimes/{name}/clone":                            {"post"},
		"/admin/runtimes/{name}/assist":                           {"post"},
		"/admin/runtimes/{name}/container":                        {"get"},
		"/admin/runtimes/{name}/container/start":                  {"post"},
		"/admin/runtimes/{name}/container/stop":                   {"post"},
		"/admin/runtimes/{name}/container/restart":                {"post"},
		"/admin/runtimes/{name}/container/logs":                   {"get"},
		"/admin/runtimes/{name}/workspace/terminal":               {"get"},
		"/admin/runtimes/{name}/workspace/venv":                   {"post"},
		"/admin/runtime-env-tasks/{task_id}":                      {"get"},
		"/admin/runtimes/{name}/workspace":                        {"get"},
		"/admin/runtimes/{name}/workspace/file":                   {"delete", "get", "put"},
		"/admin/runtimes/{name}/revisions":                        {"get", "post"},
		"/admin/runtimes/{name}/revisions/{revision_id}/diff":     {"get"},
		"/admin/runtimes/{name}/revisions/{revision_id}/apply":    {"post"},
		"/admin/runtimes/{name}/revisions/{revision_id}/rollback": {"post"},
		"/admin/runtimes/{name}/revisions/{revision_id}/test":     {"post"},
		"/admin/sandbox-tasks/{task_id}":                          {"get"},
		"/model-providers":                                        {"get"},
		"/admin/model-providers":                                  {"get", "post"},
		"/admin/model-providers/{name}":                           {"delete", "get"},
		"/admin/model-providers/{name}/check":                     {"post"},
		"/admin/model-providers/{name}/secret":                    {"put"},
		"/apps":                                                   {"post"},
		"/apps/{app_id}":                                          {"get"},
		"/runs":                                                   {"post"},
		"/runs/{run_id}":                                          {"get"},
		"/runs/{run_id}/events":                                   {"get"},
		"/runs/{run_id}/cancel":                                   {"post"},
		"/runs/{run_id}/resume":                                   {"post"},
		"/sessions":                                               {"get"},
		"/sessions/{session_id}":                                  {"get"},
		"/sessions/{session_id}/events":                           {"get"},
		"/sessions/{session_id}/close":                            {"post"},
		"/ws-token":                                               {"post"},
		"/ws":                                                     {"get"},
	}
	if len(doc.Paths) != len(expected) {
		t.Fatalf("OpenAPI paths = %v, want %d paths", pathKeys(doc.Paths), len(expected))
	}
	for path, methods := range expected {
		documented, ok := doc.Paths[path]
		if !ok {
			t.Fatalf("OpenAPI missing path %q", path)
		}
		actual := operationKeys(documented)
		if !equalStrings(actual, methods) {
			t.Fatalf("OpenAPI %s methods = %v, want %v", path, actual, methods)
		}
	}
}

func TestOpenAPIConsoleSchemas(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "api", "openapi.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse OpenAPI: %v", err)
	}

	properties := func(schema string) map[string]any {
		t.Helper()
		entry, ok := doc.Components.Schemas[schema]
		if !ok {
			t.Fatalf("missing schema %q", schema)
		}
		props, _ := entry["properties"].(map[string]any)
		if props == nil {
			t.Fatalf("schema %q has no properties", schema)
		}
		return props
	}

	createRun := properties("CreateRunRequest")
	if _, ok := createRun["capabilities"]; ok {
		t.Fatal("CreateRunRequest must not document capabilities; the handler rejects unknown fields")
	}
	if _, ok := createRun["runtime"]; !ok {
		t.Fatal("CreateRunRequest is missing runtime")
	}
	for _, schema := range []string{"AppView", "AdminRunView", "SessionView"} {
		if _, ok := properties(schema)["tenant_id"]; !ok {
			t.Fatalf("%s is missing tenant_id", schema)
		}
	}
	if _, ok := properties("SessionView")["event_attempt"]; ok {
		t.Fatal("SessionView still documents event_attempt")
	}
	for _, schema := range []string{"StatusSnapshot", "AdminDaemonView", "RunEventView", "MCPServerView", "MCPServerDetailView", "MCPCheckResult", "ProbeResponse", "RunnerView", "ManagedProcessView", "ManagedProcessLog", "RunnerRegisterRequest", "RunnerHeartbeatRequest", "ManagedProcessActionResponse", "AppConnectionView", "AdminTimelineResponse", "AdminLogListResponse", "AdminToolView", "AdminToolListResponse", "AdminAuditEntry", "AdminAuditListResponse", "ExplainRunRequest", "ExplainRunResponse", "AdminAppBindingView", "AdminRuntimePair", "AdminRuntimePairListResponse", "AdminRuntimePairUpsertRequest", "AdminRuntimePairUpdateRequest", "AdminRuntimeWorkspaceTree", "AdminRuntimeWorkspaceFile", "AdminRuntimeVenvRequest", "RuntimeEnvTask", "AdminRuntimeRevisionView", "AdminRuntimeRevisionListResponse", "AdminRuntimeRevisionActionResponse", "AdminRuntimeRevisionDiffResponse", "SandboxTaskRequest", "SandboxResult", "AdminSandboxTaskView", "AdminAppInitTaskRequest", "AppInitResult", "AppInitTask", "RunnerAppInitIdentityResponse", "AdminRuntimeInitTaskRequest", "RuntimeInitResult", "RuntimeInitTask", "Runtime", "AdminRuntimeUpdateRequest", "AdminRuntimeListResponse", "AdminRuntimeAdoptRequest", "AdminRuntimeCloneRequest", "AdminRuntimeImportRequest", "AdminRuntimeImportResponse", "AdminRuntimeAssistResponse", "RuntimeContainerStatus", "RuntimeContainerLogs", "ModelProviderCheckResult", "AdminAppStatusRequest"} {
		properties(schema)
	}
}

func pathKeys(paths map[string]map[string]any) []string {
	keys := make([]string, 0, len(paths))
	for key := range paths {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func operationKeys(path map[string]any) []string {
	keys := make([]string, 0, len(path))
	for key := range path {
		switch key {
		case "get", "post", "put", "patch", "delete", "head", "options":
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
