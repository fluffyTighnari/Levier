// Levier — help routing, --help precedence and deprecation warning tests.
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpCommandRoutesRegisteredPaths(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantOut  []string
		wantCode int
	}{
		{
			name:     "multi word canonical",
			args:     []string{"help", "admin", "migrate", "up"},
			wantOut:  []string{"usage: levier admin migrate up"},
			wantCode: 0,
		},
		{
			name:     "group help",
			args:     []string{"help", "admin", "ops"},
			wantOut:  []string{"levier admin ops runs list"},
			wantCode: 0,
		},
		{
			name:     "alias help notes mapping",
			args:     []string{"help", "model", "delete"},
			wantOut:  []string{"deprecated alias", "model remove", "usage: levier model remove"},
			wantCode: 0,
		},
		{
			name:     "top level alias help notes mapping",
			args:     []string{"help", "ops"},
			wantOut:  []string{"deprecated alias", "admin ops"},
			wantCode: 0,
		},
		{
			name:     "version help",
			args:     []string{"help", "version"},
			wantOut:  []string{"usage: levier version"},
			wantCode: 0,
		},
		{
			name:     "help help",
			args:     []string{"help", "--help"},
			wantOut:  []string{"usage: levier help"},
			wantCode: 0,
		},
		{
			name:     "unknown path",
			args:     []string{"help", "provider"},
			wantOut:  nil,
			wantCode: 2,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(test.args, &stdout, &stderr)
			if code != test.wantCode {
				t.Fatalf("code = %d, want %d; stdout=%s stderr=%s", code, test.wantCode, stdout.String(), stderr.String())
			}
			for _, want := range test.wantOut {
				if !strings.Contains(stdout.String(), want) {
					t.Fatalf("stdout missing %q: %s", want, stdout.String())
				}
			}
		})
	}
}

func TestHelpPrecedenceOverInvalidFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDoctor([]string{"--nope", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("doctor --nope --help = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "usage: levier doctor") {
		t.Fatalf("stdout = %s", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %s", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"model", "list", "--nope", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("model list --nope --help = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "usage: levier model list") {
		t.Fatalf("stdout = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"run", "watch", "--help", "--nope"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run watch --help = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "usage: levier run watch") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestHelpAfterDoubleDashIsNotHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runAppList([]string{"--", "--help"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("app list -- --help = %d, want 2; stdout=%s", code, stdout.String())
	}
	if strings.Contains(stdout.String(), "usage: levier app list") {
		t.Fatalf("--help after -- was treated as help: %s", stdout.String())
	}
}

func TestHelpDoesNotLeakProfileOrEnvValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	profilePath := filepath.Join(home, "config.yaml")
	profile := strings.Join([]string{
		"server: http://profile-sentinel.example:3520",
		"admin_token: profile-admin-sentinel",
		"credentials: /profile/credentials-sentinel.json",
		"runtime_name: profile-runtime-sentinel",
		"runtime_token: profile-runtime-token-sentinel",
		"middleware_address: profile-grpc-sentinel:3522",
		"runtime_config: /profile/runtime-config-sentinel.yaml",
		"mcp_socket: /profile/mcp-socket-sentinel.sock",
		"control_config: /profile/control-config-sentinel.yaml",
		"stack_file: /profile/stack-file-sentinel.yml",
		"app_name: profile-app-sentinel",
	}, "\n") + "\n"
	if err := os.WriteFile(profilePath, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"LEVIER_SERVER":             "http://env-server-sentinel:3520",
		"LEVIER_APP_URL":            "http://env-app-url-sentinel:3520",
		"LEVIER_URL":                "http://env-url-sentinel:3520",
		"LEVIER_ADMIN_TOKEN":        "env-admin-token-sentinel",
		"LEVIER_HTTP_ADMIN_TOKEN":   "env-http-admin-token-sentinel",
		"LEVIER_CREDENTIALS":        "/env/credentials-sentinel.json",
		"LEVIER_APP_CREDENTIALS":    "/env/app-credentials-sentinel.json",
		"LEVIER_APP_NAME":           "env-app-name-sentinel",
		"LEVIER_RUNTIME_NAME":       "env-runtime-name-sentinel",
		"LEVIER_GRPC":               "env-grpc-sentinel:3522",
		"LEVIER_MIDDLEWARE_ADDRESS": "env-middleware-sentinel:3522",
		"LEVIER_MCP_SOCKET":         "/env/mcp-socket-sentinel.sock",
		"LEVIER_RUNNER_CONFIG":      "/env/runner-config-sentinel.yaml",
		"LEVIER_CONSOLE_URL":        "http://env-console-sentinel:3521",
		"LEVIER_CONFIG":             "/env/control-config-sentinel.yaml",
		"LEVIER_PYTHON":             "/env/python-sentinel",
		"LEVIER_RUNTIME_CONFIG":     "/env/runtime-config-sentinel.yaml",
		"LEVIER_SECRETS_FILE":       "/env/secrets-sentinel.json",
		"LEVIER_DATABASE_URL":       "postgres://example-user:db-pass-sentinel@db/levier",
		"LEVIER_MODEL_API_KEY":      "model-key-sentinel",
		"LEVIER_API_KEY":            "api-key-sentinel",
		"LEVIER_CONSOLE_TOKEN":      "console-token-sentinel",
		"LEVIER_HTTP_CONSOLE_TOKEN": "http-console-token-sentinel",
		"LEVIER_RUNTIME_TOKEN":      "runtime-token-sentinel",
		"LEVIER_DAEMON_TOKEN":       "daemon-token-sentinel",
		"LEVIER_RUNNER_TOKEN":       "runner-token-sentinel",
		"LEVIER_DAEMON_ID":          "daemon-id-sentinel",
	} {
		t.Setenv(key, value)
	}
	sentinels := []string{
		"profile-sentinel", "profile-admin-sentinel", "credentials-sentinel",
		"profile-runtime-sentinel", "profile-runtime-token-sentinel",
		"profile-grpc-sentinel", "runtime-config-sentinel", "mcp-socket-sentinel",
		"control-config-sentinel", "stack-file-sentinel", "profile-app-sentinel",
		"env-server-sentinel", "env-app-url-sentinel", "env-url-sentinel",
		"env-admin-token-sentinel", "env-http-admin-token-sentinel",
		"env-app-name-sentinel", "env-runtime-name-sentinel", "env-grpc-sentinel",
		"env-middleware-sentinel", "runner-config-sentinel", "env-console-sentinel",
		"python-sentinel", "secrets-sentinel", "db-pass-sentinel",
		"model-key-sentinel", "api-key-sentinel", "console-token-sentinel",
		"runtime-token-sentinel", "daemon-token-sentinel", "runner-token-sentinel",
	}
	commands := [][]string{
		{"help"}, {"--help"}, {"version", "--help"},
		{"up", "--help"}, {"run", "--help"}, {"run", "submit", "--help"},
		{"init", "--help"}, {"app", "init", "--help"}, {"model", "connect", "--help"},
		{"mcp", "add", "--help"}, {"setup", "--help"}, {"doctor", "--help"},
		{"runner", "--help"}, {"runner", "approve", "--help"}, {"selfcheck", "--help"},
		{"daemon", "check", "--help"}, {"console", "--help"}, {"status", "--help"},
		{"describe", "--help"}, {"config", "check", "--help"}, {"history", "--nope"},
	}
	for _, args := range commands {
		var stdout, stderr bytes.Buffer
		runCLI(args, &stdout, &stderr)
		combined := stdout.String() + stderr.String()
		for _, sentinel := range sentinels {
			if strings.Contains(combined, sentinel) {
				t.Errorf("runCLI(%v) leaked %q", args, sentinel)
				break
			}
		}
	}
}

func TestDeprecatedPathsWarnOnStderrWithoutChangingExit(t *testing.T) {
	cases := [][]string{
		{"ops", "daemons", "--help"},
		{"model", "delete", "--help"},
		{"help", "config"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := runCLI(args, &stdout, &stderr)
		if code != 0 {
			t.Errorf("runCLI(%v) = %d, want 0; stderr=%s", args, code, stderr.String())
			continue
		}
		if !strings.Contains(stdout.String(), "usage:") {
			t.Errorf("runCLI(%v) stdout missing usage: %s", args, stdout.String())
		}
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"ops", "daemons", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("ops daemons --help = %d", code)
	}
	if !strings.Contains(stderr.String(), "deprecated") || !strings.Contains(stderr.String(), "admin ops") {
		t.Fatalf("deprecation warning stderr = %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "remove_in: 3.0") {
		t.Fatalf("deprecation warning missing remove_in: %q", stderr.String())
	}
}
