// Levier — preflight and parse JSON error envelope tests.
// Copyright 2026 The Levier Authors.
package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func isolateCLIEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("LEVIER_HOME", t.TempDir())
	for _, key := range []string{
		"LEVIER_ADMIN_TOKEN", "LEVIER_HTTP_ADMIN_TOKEN", "LEVIER_HTTP_ADMIN_TOKEN_FILE",
		"LEVIER_DAEMON_TOKEN", "LEVIER_RUNTIME_TOKEN", "LEVIER_RUNNER_TOKEN",
		"LEVIER_MODEL_API_KEY", "LEVIER_API_KEY", "LEVIER_CREDENTIALS",
		"LEVIER_APP_CREDENTIALS", "LEVIER_SERVER", "LEVIER_APP_URL", "LEVIER_URL",
		"LEVIER_APP_NAME", "LEVIER_RUNTIME_NAME",
	} {
		t.Setenv(key, "")
	}
}

func TestParseFlagErrorJSONEnvelope(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runProviderRemove([]string{"--json", "--bogus"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("unknown flag --json = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestOpsUnexpectedArgumentJSONEnvelope(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runOpsDaemons([]string{"--json", "extra"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("ops daemons extra = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestModelPreflightJSONEnvelopes(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runModelList([]string{"--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("model list without admin token = %d, want 3", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "AUTH_REQUIRED" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
	if stderr.Len() != 0 {
		t.Fatalf("json mode wrote stderr: %s", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runProviderConnect([]string{"--url", "https://api.example.com", "--model", "m", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("model connect without key = %d, want 3", code)
	}
	decoded = decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CREDENTIALS_ERROR" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}

	stdout.Reset()
	stderr.Reset()
	code = runProviderConnect([]string{"--key", "secret", "--json"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("model connect without url/model = %d, want 2", code)
	}
	decoded = decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}
	if strings.Contains(stdout.String(), "secret") || strings.Contains(stderr.String(), "secret") {
		t.Fatalf("secret leaked in error output")
	}
}

func TestRunPreflightJSONEnvelopes(t *testing.T) {
	isolateCLIEnvironment(t)
	t.Chdir(t.TempDir())
	var stdout, stderr bytes.Buffer
	code := runRun([]string{"--json", "hello"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("run without app = %d, want 3", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CREDENTIALS_ERROR" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}

	stdout.Reset()
	stderr.Reset()
	code = runRunSubmit([]string{"--prompt", "hello", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("run submit without credentials = %d, want 3", code)
	}
	decoded = decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CREDENTIALS_ERROR" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestAppCheckMissingCredentialsJSONEnvelope(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runAppCheck([]string{"--credentials", filepath.Join(t.TempDir(), "missing.json"), "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("app check missing credentials = %d, want 3", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CREDENTIALS_ERROR" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestConfigCheckMissingFileJSONEnvelope(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runConfigCheck([]string{"--config", filepath.Join(t.TempDir(), "missing.yaml"), "--json"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("config check missing file = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIG_ERROR" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestDescribeNetworkFailureJSONEnvelope(t *testing.T) {
	isolateCLIEnvironment(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	var stdout, stderr bytes.Buffer
	code := runDescribe([]string{"--server", url, "--json"}, &stdout, &stderr)
	if code != 4 {
		t.Fatalf("describe network failure = %d, want 4; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "NETWORK_ERROR" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestSetupShowJSONPreservesControlFields(t *testing.T) {
	isolateCLIEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := runSetup([]string{"--show", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup --show = %d, stderr = %s", code, stderr.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	if decoded["ok"] != true {
		t.Fatalf("ok = %#v", decoded["ok"])
	}
}
