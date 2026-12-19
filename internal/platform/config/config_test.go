// Levier — internal/platform/config
//
// Configuration loading and validation tests.
//
// Copyright 2026 The Levier Authors.
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const validYAML = `
http:
  addr: ":18080"
  read_timeout: "5s"
grpc:
  addr: ":19090"
database:
  url: "postgres://change-me:change-me@localhost:5432/middleware?sslmode=disable"
log:
  level: "debug"
  format: "text"
`

func TestLoadResolvesRelativeSecretFilesFromConfigDirectory(t *testing.T) {
	for _, entry := range os.Environ() {
		name, value, found := strings.Cut(entry, "=")
		if !found || (!strings.HasPrefix(name, "LEVIER_") && !strings.HasPrefix(name, "MIDDLEWARE_")) {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		restoreName, restoreValue := name, value
		t.Cleanup(func() { _ = os.Setenv(restoreName, restoreValue) })
	}
	dir := t.TempDir()
	configDir := filepath.Join(dir, "cfg")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "admin.token"), []byte("admin-file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "database.url"), []byte("postgres://example-user:example-pass@localhost:5432/db?sslmode=disable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "levier.yaml")
	content := `
config_version: 1
environment: development
http:
  admin_token_file: "admin.token"
database:
  url_file: "database.url"
`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(other); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(previous) }()
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTP.AdminToken != "admin-file-token" {
		t.Fatalf("admin token = %q", cfg.HTTP.AdminToken)
	}
	if cfg.Database.URL != "postgres://example-user:example-pass@localhost:5432/db?sslmode=disable" {
		t.Fatalf("database url = %q", cfg.Database.URL)
	}
}

func TestLoadExpandsTildeForEnvFilesAndConfigPath(t *testing.T) {
	for _, entry := range os.Environ() {
		name, value, found := strings.Cut(entry, "=")
		if !found || (!strings.HasPrefix(name, "LEVIER_") && !strings.HasPrefix(name, "MIDDLEWARE_")) {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		restoreName, restoreValue := name, value
		t.Cleanup(func() { _ = os.Setenv(restoreName, restoreValue) })
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(home, "env-admin.token"), []byte("env-admin-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	content := "config_version: 1\nenvironment: development\nhttp:\n  addr: \":18080\"\ndatabase:\n  url: \"postgres://example-user:example-pass@localhost:5432/db?sslmode=disable\"\n"
	configDir := t.TempDir()
	configPath := filepath.Join(configDir, "levier.yaml")
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "levier-home.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN_FILE", "~/env-admin.token")
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load env tilde: %v", err)
	}
	if cfg.HTTP.AdminToken != "env-admin-token" {
		t.Fatalf("admin token = %q", cfg.HTTP.AdminToken)
	}
	homeCfg, err := Load("~/levier-home.yaml")
	if err != nil {
		t.Fatalf("Load config tilde: %v", err)
	}
	if homeCfg.HTTP.AdminToken != "env-admin-token" {
		t.Fatalf("home config admin token = %q", homeCfg.HTTP.AdminToken)
	}
}

func TestParseDefaultsAndOverrides(t *testing.T) {
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if cfg.HTTP.Addr != ":18080" {
		t.Fatalf("HTTP.Addr = %q", cfg.HTTP.Addr)
	}
	if cfg.HTTP.ReadTimeout.Std() != 5*time.Second {
		t.Fatalf("HTTP.ReadTimeout = %v", cfg.HTTP.ReadTimeout.Std())
	}
	if cfg.HTTP.WriteTimeout.Std() != 30*time.Second {
		t.Fatalf("HTTP.WriteTimeout default = %v", cfg.HTTP.WriteTimeout.Std())
	}
	if cfg.HTTP.AllowLegacyBearer {
		t.Fatal("AllowLegacyBearer default = true, want false")
	}
	if cfg.HTTP.WSTokenTTL.Std() != 10*time.Minute {
		t.Fatalf("WSTokenTTL default = %v", cfg.HTTP.WSTokenTTL.Std())
	}
	if cfg.Workflow.Workers != 4 {
		t.Fatalf("Workflow.Workers default = %d", cfg.Workflow.Workers)
	}
	if strings.TrimSpace(cfg.Gateway.InstanceID) == "" {
		t.Fatal("Gateway.InstanceID default is empty")
	}
	if cfg.Gateway.HeartbeatInterval.Std() != 10*time.Second {
		t.Fatalf("Gateway.HeartbeatInterval default = %v", cfg.Gateway.HeartbeatInterval.Std())
	}
	if cfg.Gateway.LeaseTTL.Std() != 30*time.Second {
		t.Fatalf("Gateway.LeaseTTL default = %v", cfg.Gateway.LeaseTTL.Std())
	}
	if len(cfg.Gateway.Roles) != 1 || cfg.Gateway.Roles[0] != "all" {
		t.Fatalf("Gateway.Roles default = %v", cfg.Gateway.Roles)
	}
	if cfg.Retention.Enabled {
		t.Fatal("Retention.Enabled default = true, want false")
	}
	if cfg.Retention.RunDays != 30 || cfg.Retention.SessionDays != 7 || cfg.Retention.BatchSize != 1000 {
		t.Fatalf("Retention defaults = %+v", cfg.Retention)
	}
	if cfg.Log.Level != "debug" || cfg.Log.Format != "text" {
		t.Fatalf("Log = %+v", cfg.Log)
	}
	if cfg.MCP.RuntimeAddr != "" || cfg.MCP.Timeout.Std() != 5*time.Second {
		t.Fatalf("MCP defaults = %+v", cfg.MCP)
	}
	if cfg.Runner.Token != "" || cfg.Runner.LeaseTTL.Std() != 30*time.Second {
		t.Fatalf("Runner defaults = %+v", cfg.Runner)
	}
	if cfg.Workspace.Root != "data" || cfg.Workspace.MaxFileBytes != 512<<10 ||
		cfg.Workspace.MaxTotalBytes != 16<<20 || cfg.Workspace.MaxFiles != 2000 || cfg.Workspace.MaxDepth != 16 {
		t.Fatalf("Workspace defaults = %+v", cfg.Workspace)
	}
}

func TestParseRejectsInvalidWorkspaceLimits(t *testing.T) {
	_, err := Parse([]byte(validYAML + `
workspace:
  max_file_bytes: 100
  max_total_bytes: 50
`))
	if err == nil || !strings.Contains(err.Error(), "workspace.max_total_bytes") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseRejectsUnknownGatewayRole(t *testing.T) {
	_, err := Parse([]byte(validYAML + `
gateway:
  roles: ["control", "worker"]
`))
	if err == nil || !strings.Contains(err.Error(), "gateway.roles") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseRejectsShortGatewayLease(t *testing.T) {
	_, err := Parse([]byte(validYAML + `
gateway:
  instance_id: "gateway-1"
  heartbeat_interval: "30s"
  lease_ttl: "10s"
`))
	if err == nil || !strings.Contains(err.Error(), "gateway.lease_ttl") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseDaemonTokens(t *testing.T) {
	cfg, err := Parse([]byte(strings.Replace(validYAML,
		"grpc:\n  addr: \":19090\"",
		"grpc:\n  addr: \":19090\"\n  daemon_tokens:\n    daemon-1: \"token-1\"",
		1,
	)))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.GRPC.DaemonTokens["daemon-1"] != "token-1" {
		t.Fatalf("DaemonTokens = %+v", cfg.GRPC.DaemonTokens)
	}
}

func TestParseRejectsUnknownField(t *testing.T) {
	_, err := Parse([]byte(validYAML + "\nunknown: true\n"))
	if err == nil || !strings.Contains(err.Error(), "field unknown not found") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseRejectsInvalidType(t *testing.T) {
	_, err := Parse([]byte(`
http:
  addr: 123
database:
  url: "postgres://example-user:example-pass@localhost:5432/levier"
`))
	if err == nil {
		t.Fatal("Parse() error = nil, want type error")
	}
}

func TestApplyEnv(t *testing.T) {
	cfg := Default()
	cfg.Database.URL = "postgres://localhost/middleware"
	env := map[string]string{
		"LEVIER_HTTP_ADDR":                                ":28080",
		"LEVIER_WORKFLOW_WORKERS":                         "9",
		"LEVIER_WORKFLOW_LEASE_TTL":                       "45s",
		"LEVIER_WORKFLOW_MAX_ATTEMPTS":                    "7",
		"LEVIER_WORKFLOW_REAP_INTERVAL":                   "15s",
		"LEVIER_WORKFLOW_REAP_LIMIT":                      "25",
		"LEVIER_WORKFLOW_RECOVERY_DELAY":                  "12s",
		"LEVIER_WORKFLOW_EVENT_BUFFER":                    "128",
		"LEVIER_RETENTION_ENABLED":                        "true",
		"LEVIER_RETENTION_RUN_DAYS":                       "14",
		"LEVIER_RETENTION_SESSION_DAYS":                   "3",
		"LEVIER_RETENTION_BATCH_SIZE":                     "250",
		"LEVIER_LOG_LEVEL":                                "warn",
		"LEVIER_HTTP_ALLOW_LEGACY_BEARER":                 "true",
		"LEVIER_MCP_RUNTIME_ADDR":                         "tcp://127.0.0.1:19091",
		"LEVIER_MCP_TIMEOUT":                              "7s",
		"LEVIER_RUNNER_TOKEN":                             "runner-secret",
		"LEVIER_RUNNER_LEASE_TTL":                         "45s",
		"LEVIER_WORKSPACE_ROOT":                           "/srv/levier",
		"LEVIER_WORKSPACE_MAX_FILE_BYTES":                 "1024",
		"LEVIER_WORKSPACE_MAX_TOTAL_BYTES":                "4096",
		"LEVIER_WORKSPACE_MAX_FILES":                      "12",
		"LEVIER_WORKSPACE_MAX_DEPTH":                      "5",
		"LEVIER_RUNTIME_CONTAINER_ENABLED":                "true",
		"LEVIER_RUNTIME_CONTAINER_IMAGE":                  "levier-runtime:test",
		"LEVIER_RUNTIME_CONTAINER_GATEWAY_ADDR":           "levier:3522",
		"LEVIER_RUNTIME_CONTAINER_TOKEN":                  "runtime-token",
		"LEVIER_RUNTIME_CONTAINER_NETWORK":                "levier_default",
		"LEVIER_RUNTIME_CONTAINER_HOST_WORKSPACE_ROOT":    "D:/workspaces",
		"LEVIER_RUNTIME_CONTAINER_HOST_REVISION_ROOT":     "D:/revisions",
		"LEVIER_RUNTIME_CONTAINER_IMPORT_ROOTS":           "D:/imports,/srv/imports",
		"LEVIER_RUNTIME_CONTAINER_MEMORY_BYTES":           "268435456",
		"LEVIER_RUNTIME_CONTAINER_NANO_CPUS":              "500000000",
		"LEVIER_RUNTIME_CONTAINER_PIDS_LIMIT":             "128",
		"LEVIER_RUNTIME_CONTAINER_WORKSPACE_MEMORY_BYTES": "536870912",
		"LEVIER_RUNTIME_CONTAINER_WORKSPACE_NANO_CPUS":    "250000000",
		"LEVIER_RUNTIME_CONTAINER_WORKSPACE_PIDS_LIMIT":   "64",
		"LEVIER_RUNTIME_CONTAINER_WORKSPACE_IDLE_TIMEOUT": "45m",
	}

	if err := ApplyEnv(&cfg, func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}); err != nil {
		t.Fatalf("ApplyEnv() error = %v", err)
	}

	if cfg.HTTP.Addr != ":28080" {
		t.Fatalf("HTTP.Addr = %q", cfg.HTTP.Addr)
	}
	if cfg.Workflow.Workers != 9 || cfg.Workflow.MaxAttempts != 7 {
		t.Fatalf("Workflow = %+v", cfg.Workflow)
	}
	if cfg.Workflow.LeaseTTL.Std() != 45*time.Second {
		t.Fatalf("LeaseTTL = %v", cfg.Workflow.LeaseTTL.Std())
	}
	if cfg.Workflow.ReapInterval.Std() != 15*time.Second || cfg.Workflow.ReapLimit != 25 {
		t.Fatalf("reaper = interval %v limit %d", cfg.Workflow.ReapInterval.Std(), cfg.Workflow.ReapLimit)
	}
	if cfg.Workflow.RecoveryDelay.Std() != 12*time.Second {
		t.Fatalf("recovery delay = %v", cfg.Workflow.RecoveryDelay.Std())
	}
	if cfg.Workflow.EventBuffer != 128 {
		t.Fatalf("event buffer = %d", cfg.Workflow.EventBuffer)
	}
	if !cfg.Retention.Enabled || cfg.Retention.RunDays != 14 ||
		cfg.Retention.SessionDays != 3 || cfg.Retention.BatchSize != 250 {
		t.Fatalf("Retention = %+v", cfg.Retention)
	}
	if cfg.Log.Level != "warn" {
		t.Fatalf("Log.Level = %q", cfg.Log.Level)
	}
	if cfg.MCP.RuntimeAddr != "tcp://127.0.0.1:19091" || cfg.MCP.Timeout.Std() != 7*time.Second {
		t.Fatalf("MCP = %+v", cfg.MCP)
	}
	if cfg.Runner.Token != "runner-secret" || cfg.Runner.LeaseTTL.Std() != 45*time.Second {
		t.Fatalf("Runner = %+v", cfg.Runner)
	}
	if cfg.Workspace.Root != "/srv/levier" || cfg.Workspace.MaxFileBytes != 1024 ||
		cfg.Workspace.MaxTotalBytes != 4096 || cfg.Workspace.MaxFiles != 12 || cfg.Workspace.MaxDepth != 5 {
		t.Fatalf("Workspace = %+v", cfg.Workspace)
	}
	if !cfg.Runtime.Enabled || cfg.Runtime.Image != "levier-runtime:test" ||
		cfg.Runtime.GatewayAddr != "levier:3522" || cfg.Runtime.Token != "runtime-token" ||
		cfg.Runtime.Network != "levier_default" || cfg.Runtime.HostWorkspaceRoot != "D:/workspaces" ||
		cfg.Runtime.HostRevisionRoot != "D:/revisions" ||
		len(cfg.Runtime.ImportRoots) != 2 || cfg.Runtime.ImportRoots[0] != "D:/imports" ||
		cfg.Runtime.ImportRoots[1] != "/srv/imports" ||
		cfg.Runtime.MemoryBytes != 268435456 || cfg.Runtime.NanoCPUs != 500000000 ||
		cfg.Runtime.PIDsLimit != 128 || cfg.Runtime.WorkspaceMemoryBytes != 536870912 ||
		cfg.Runtime.WorkspaceNanoCPUs != 250000000 || cfg.Runtime.WorkspacePIDsLimit != 64 ||
		cfg.Runtime.WorkspaceIdleTimeout.Std() != 45*time.Minute {
		t.Fatalf("Runtime = %+v", cfg.Runtime)
	}
	if !cfg.HTTP.AllowLegacyBearer {
		t.Fatal("AllowLegacyBearer was not applied")
	}
}

func TestApplyEnvLegacyMiddlewareNames(t *testing.T) {
	cfg := Default()
	cfg.Database.URL = "postgres://localhost/middleware"
	env := map[string]string{
		"MIDDLEWARE_HTTP_ADDR":        ":38080",
		"MIDDLEWARE_WORKFLOW_WORKERS": "11",
	}
	if err := ApplyEnv(&cfg, func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}); err != nil {
		t.Fatalf("ApplyEnv() error = %v", err)
	}
	if cfg.HTTP.Addr != ":38080" {
		t.Fatalf("HTTP.Addr = %q", cfg.HTTP.Addr)
	}
	if cfg.Workflow.Workers != 11 {
		t.Fatalf("Workflow.Workers = %d", cfg.Workflow.Workers)
	}
}

func TestApplyEnvPrefersLevierNames(t *testing.T) {
	cfg := Default()
	cfg.Database.URL = "postgres://localhost/middleware"
	env := map[string]string{
		"LEVIER_HTTP_ADDR":     ":48080",
		"MIDDLEWARE_HTTP_ADDR": ":38080",
	}
	if err := ApplyEnv(&cfg, func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}); err != nil {
		t.Fatalf("ApplyEnv() error = %v", err)
	}
	if cfg.HTTP.Addr != ":48080" {
		t.Fatalf("HTTP.Addr = %q", cfg.HTTP.Addr)
	}
}

func TestApplyEnvRejectsBadValues(t *testing.T) {
	cfg := Default()
	cfg.Database.URL = "postgres://localhost/middleware"
	err := ApplyEnv(&cfg, func(key string) (string, bool) {
		if key == "LEVIER_WORKFLOW_WORKERS" {
			return "many", true
		}
		return "", false
	})
	if err == nil || !strings.Contains(err.Error(), "invalid integer") {
		t.Fatalf("ApplyEnv() error = %v", err)
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"missing database", func(c *Config) { c.Database.URL = "" }, "database.url is required"},
		{"bad http addr", func(c *Config) { c.HTTP.Addr = "localhost" }, "http.addr"},
		{"bad grpc port", func(c *Config) { c.GRPC.Addr = ":70000" }, "grpc.addr"},
		{"bad log level", func(c *Config) { c.Log.Level = "verbose" }, "log.level"},
		{"bad min conns", func(c *Config) { c.Database.MinConns = 100 }, "database.min_conns"},
		{"zero workers", func(c *Config) { c.Workflow.Workers = 0 }, "workflow.workers"},
		{"zero reap interval", func(c *Config) { c.Workflow.ReapInterval = 0 }, "workflow.reap_interval"},
		{"zero reap limit", func(c *Config) { c.Workflow.ReapLimit = 0 }, "workflow.reap_limit"},
		{"zero recovery delay", func(c *Config) { c.Workflow.RecoveryDelay = 0 }, "workflow.recovery_delay"},
		{"zero event buffer", func(c *Config) { c.Workflow.EventBuffer = 0 }, "workflow.event_buffer"},
		{"zero retention run days", func(c *Config) { c.Retention.RunDays = 0 }, "retention.run_days"},
		{"zero retention session days", func(c *Config) { c.Retention.SessionDays = 0 }, "retention.session_days"},
		{"huge retention batch", func(c *Config) { c.Retention.BatchSize = 10001 }, "retention.batch_size"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Default()
			cfg.Database.URL = "postgres://localhost/middleware"
			tt.mutate(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want substring %q", err, tt.want)
			}
		})
	}
}

func TestDurationUnmarshal(t *testing.T) {
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.Workflow.PollInterval.Std() != 200*time.Millisecond {
		t.Fatalf("PollInterval = %v", cfg.Workflow.PollInterval.Std())
	}
}

func TestSandboxConfigDefaultsAndEnv(t *testing.T) {
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.Sandbox.Enabled {
		t.Fatal("Sandbox.Enabled default = true, want false")
	}
	if cfg.Sandbox.Network != DefaultSandboxNetwork {
		t.Fatalf("Sandbox.Network default = %q, want %q", cfg.Sandbox.Network, DefaultSandboxNetwork)
	}
	if cfg.Sandbox.OrphanAge.Std() != 30*time.Minute {
		t.Fatalf("Sandbox.OrphanAge default = %v", cfg.Sandbox.OrphanAge.Std())
	}
	if cfg.Sandbox.ReapInterval.Std() != 10*time.Second {
		t.Fatalf("Sandbox.ReapInterval default = %v", cfg.Sandbox.ReapInterval.Std())
	}

	values := map[string]string{
		"LEVIER_SANDBOX_ENABLED":       "true",
		"LEVIER_SANDBOX_IMAGE":         "levier/runtime:test",
		"LEVIER_SANDBOX_GATEWAY_ADDR":  "gateway:3522",
		"LEVIER_SANDBOX_NETWORK":       "levier_sandbox",
		"LEVIER_SANDBOX_MEMORY_BYTES":  "268435456",
		"LEVIER_SANDBOX_NANO_CPUS":     "500000000",
		"LEVIER_SANDBOX_PIDS_LIMIT":    "128",
		"LEVIER_SANDBOX_ORPHAN_AGE":    "15m",
		"LEVIER_SANDBOX_MAX_AGE":       "2h",
		"LEVIER_SANDBOX_REAP_INTERVAL": "5s",
	}
	if err := ApplyEnv(&cfg, func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}); err != nil {
		t.Fatalf("ApplyEnv() error = %v", err)
	}
	if !cfg.Sandbox.Enabled || cfg.Sandbox.Image != "levier/runtime:test" ||
		cfg.Sandbox.GatewayAddr != "gateway:3522" || cfg.Sandbox.Network != "levier_sandbox" {
		t.Fatalf("Sandbox env override = %+v", cfg.Sandbox)
	}
	if cfg.Sandbox.MemoryBytes != 268435456 || cfg.Sandbox.NanoCPUs != 500000000 || cfg.Sandbox.PIDsLimit != 128 {
		t.Fatalf("Sandbox resource env override = %+v", cfg.Sandbox)
	}
	if cfg.Sandbox.OrphanAge.Std() != 15*time.Minute || cfg.Sandbox.MaxAge.Std() != 2*time.Hour ||
		cfg.Sandbox.ReapInterval.Std() != 5*time.Second {
		t.Fatalf("Sandbox duration env override = %+v", cfg.Sandbox)
	}
}

func TestSandboxEnabledRequiresImageAndGateway(t *testing.T) {
	_, err := Parse([]byte(validYAML + `
sandbox:
  enabled: true
`))
	if err == nil || !strings.Contains(err.Error(), "sandbox.image") || !strings.Contains(err.Error(), "sandbox.gateway_addr") {
		t.Fatalf("Parse() error = %v, want required sandbox image and gateway", err)
	}
}
