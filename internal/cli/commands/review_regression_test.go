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

func TestSetupShowPreservesProfileServer(t *testing.T) {
	isolateCLIEnvironment(t)
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	serverURL := "http://127.0.0.1:3520"
	if _, err := saveProfile(cliProfile{Server: serverURL, Runtime: "echo1"}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runSetup([]string{"--show", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup --show = %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var result struct {
		Server string `json:"server"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode setup output: %v (%s)", err, stdout.String())
	}
	if result.Server != serverURL {
		t.Fatalf("setup --show server = %q, want %q", result.Server, serverURL)
	}
	if profile := loadProfile(); profile.Server != serverURL {
		t.Fatalf("profile server changed to %q", profile.Server)
	}
}

func TestVersionUsesSharedParser(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"version", "--bogus", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("version --bogus --help = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "usage: levier version") {
		t.Fatalf("version help = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--json", "--bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("version --json --bogus = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--"}, &stdout, &stderr); code != 0 {
		t.Fatalf("version -- = %d, want 0; stderr=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"--version", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--version --json = %d, want 0; stderr=%s", code, stderr.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil || payload["ok"] != true {
		t.Fatalf("--version --json output = %s err=%v", stdout.String(), err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--json=1"}, &stdout, &stderr); code != 2 {
		t.Fatalf("version --json=1 = %d, want 2", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--json=TRUE"}, &stdout, &stderr); code != 0 {
		t.Fatalf("version --json=TRUE = %d, want 0; stderr=%s", code, stderr.String())
	}
}

func TestDaemonCheckSharedParserRejectsHelpEquals(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"admin", "daemon", "check", "--help=false"}, &stdout, &stderr); code != 2 {
		t.Fatalf("daemon check --help=false = %d, want 2", code)
	}
	if strings.Contains(stdout.String(), "usage:") {
		t.Fatalf("--help=false treated as help: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"admin", "daemon", "check", "--help=false", "--json"}, &stdout, &stderr); code != 2 {
		t.Fatalf("daemon check --help=false --json = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestNoPositionalCommandsRejectStrayArguments(t *testing.T) {
	isolateCLIEnvironment(t)
	cases := [][]string{
		{"doctor", "stray", "--json"},
		{"app", "show", "stray", "--json"},
		{"runner", "service", "status", "stray"},
		{"ps", "stray"},
		{"dev", "stray"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := runCLI(args, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("levier %v = %d, want 2; stdout=%s stderr=%s", args, code, stdout.String(), stderr.String())
		}
		if strings.Contains(strings.Join(args, " "), "--json") {
			decoded := decodeEnvelope(t, stdout.String())
			if decoded.Error.Code != "INVALID_ARGUMENT" {
				t.Fatalf("levier %v envelope = %#v", args, decoded)
			}
		}
	}
}

func TestHelpResolvesAliasSubcommands(t *testing.T) {
	cases := map[string]string{
		"migrate up":        "usage: levier admin migrate up",
		"ops runs list":     "usage: levier admin ops runs list",
		"maintenance prune": "usage: levier admin maintenance prune",
		"config check":      "usage: levier admin config check",
		"daemon check":      "usage: levier admin daemon check",
	}
	for path, want := range cases {
		args := append([]string{"help"}, strings.Fields(path)...)
		var stdout, stderr bytes.Buffer
		if code := runCLI(args, &stdout, &stderr); code != 0 {
			t.Fatalf("help %s = %d; stderr=%s", path, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("help %s = %s, want %q", path, stdout.String(), want)
		}
	}
}

func TestReconcileProfileTokensClearsTokensOnTargetChange(t *testing.T) {
	previous := cliProfile{
		Server:            "http://127.0.0.1:3520",
		AdminToken:        "old-admin",
		RuntimeToken:      "old-runtime",
		MiddlewareAddress: "127.0.0.1:3522",
	}
	next := previous
	next.Server = "https://remote.example"
	next.MiddlewareAddress = "remote.example:3522"

	cleaned := reconcileProfileTokens(previous, next, false, false)
	if cleaned.AdminToken != "" || cleaned.RuntimeToken != "" {
		t.Fatalf("tokens survived target change: %+v", cleaned)
	}
	kept := reconcileProfileTokens(previous, next, true, true)
	if kept.AdminToken != "old-admin" || kept.RuntimeToken != "old-runtime" {
		t.Fatalf("explicit tokens were dropped: %+v", kept)
	}
	loopbackAlias := previous
	loopbackAlias.Server = "http://localhost:3520"
	loopbackAlias.MiddlewareAddress = "localhost:3522"
	sameTarget := reconcileProfileTokens(previous, loopbackAlias, false, false)
	if sameTarget.AdminToken != "old-admin" || sameTarget.RuntimeToken != "old-runtime" {
		t.Fatalf("loopback aliases should keep tokens: %+v", sameTarget)
	}
}

func TestSetupClearsTokensWhenServerChanges(t *testing.T) {
	isolateCLIEnvironment(t)
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	if _, err := saveProfile(cliProfile{
		Server:            "http://127.0.0.1:3520",
		AdminToken:        "local-admin",
		RuntimeToken:      "local-runtime",
		MiddlewareAddress: "127.0.0.1:3522",
	}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runSetup([]string{"--server", "https://remote.example", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("setup = %d, stderr = %s", code, stderr.String())
	}
	profile := loadProfile()
	if profile.Server != "https://remote.example" || profile.MiddlewareAddress != "remote.example:3522" {
		t.Fatalf("profile target = %q/%q", profile.Server, profile.MiddlewareAddress)
	}
	if profile.AdminToken != "" || profile.RuntimeToken != "" {
		t.Fatalf("stale local tokens were rebound to remote target: %+v", profile)
	}
}

func TestResolveServerForRunUsesCredentialsServer(t *testing.T) {
	isolateCLIEnvironment(t)
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/runs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"run_id": "run_1", "status": "queued"})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if _, err := writeCredentials(path, appCredentials{
		AppID: "app_1", AppName: "demo", APIKey: "key", Server: server.URL,
	}, false); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runRunOnce([]string{"--credentials", path, "hello", "--no-watch", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "run_1") {
		t.Fatalf("run output = %s", stdout.String())
	}
}

func TestDoctorConfiguredMissingCredentialsDoesNotSkip(t *testing.T) {
	isolateCLIEnvironment(t)
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	missing := filepath.Join(home, "missing-credentials.json")
	if _, err := saveProfile(cliProfile{Credentials: missing}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"meta_version":1,"service":"levier","status":"ok"}`))
	}))
	defer server.Close()
	var stdout, stderr bytes.Buffer
	code := runDoctor([]string{"--server", server.URL, "--json"}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("doctor with missing configured credentials = 0")
	}
	if !strings.Contains(stdout.String(), "app credentials") {
		t.Fatalf("doctor did not report app credentials failure: stdout=%s stderr=%s", stdout.String(), stderr.String())
	}
}
