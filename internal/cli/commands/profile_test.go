package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupPersistsClientProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_CONFIG", "")

	credentials := filepath.Join(home, "credentials", "demo.json")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{
		"setup",
		"--server", "http://levier.internal:3520/",
		"--credentials", credentials,
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup = %d, stderr = %s", code, stderr.String())
	}

	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode setup output: %v (%s)", err, stdout.String())
	}
	if result["saved"] != true {
		t.Fatalf("setup saved = %v", result["saved"])
	}
	path := filepath.Join(home, "config.yaml")
	if result["profile"] != path {
		t.Fatalf("profile = %v, want %s", result["profile"], path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read profile: %v", err)
	}
	if !bytes.Contains(data, []byte("http://levier.internal:3520")) {
		t.Fatalf("profile missing server: %s", data)
	}
	if defaultServerValue() != "http://levier.internal:3520" {
		t.Fatalf("defaultServerValue() = %q", defaultServerValue())
	}
	if defaultCredentialsValue() != credentials {
		t.Fatalf("defaultCredentialsValue() = %q, want %s", defaultCredentialsValue(), credentials)
	}
}

func TestDefaultCredentialsHonorsLevierHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_CREDENTIALS", "")
	path, err := defaultCredentialsPath("demo")
	if err != nil {
		t.Fatalf("defaultCredentialsPath() error = %v", err)
	}
	if path != filepath.Join(home, "demo.json") {
		t.Fatalf("path = %q, want %q", path, filepath.Join(home, "demo.json"))
	}
}

func TestDefaultCredentialsPathUsesPerAppName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_CREDENTIALS", "")
	if _, err := saveProfile(cliProfile{Credentials: filepath.Join(home, "old-app.json")}); err != nil {
		t.Fatal(err)
	}
	path, err := defaultCredentialsPath("new-app")
	if err != nil {
		t.Fatalf("defaultCredentialsPath() error = %v", err)
	}
	if path != filepath.Join(home, "old-app.json") {
		t.Fatalf("path = %q, want configured profile credentials", path)
	}
	if _, err := saveProfile(cliProfile{}); err != nil {
		t.Fatal(err)
	}
	fallback, err := defaultCredentialsPath("new-app")
	if err != nil {
		t.Fatal(err)
	}
	if fallback != filepath.Join(home, "new-app.json") {
		t.Fatalf("fallback = %q, want %q", fallback, filepath.Join(home, "new-app.json"))
	}
}

func TestSetupShowDoesNotWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"setup", "--show", "--server", "http://example.test:3520"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup --show = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("setup --show wrote a profile: %v", err)
	}
}

func TestSetupPreservesExistingValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_CONFIG", "")

	if _, err := saveProfile(cliProfile{
		Server:      "http://old.test:3520",
		Credentials: filepath.Join(home, "old.json"),
		MCPSocket:   filepath.Join(home, "mcp.sock"),
	}); err != nil {
		t.Fatalf("save profile: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"setup", "--server", "http://new.test:3520"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup = %d, stderr = %s", code, stderr.String())
	}
	profile := loadProfile()
	if profile.Server != "http://new.test:3520" {
		t.Fatalf("server = %q", profile.Server)
	}
	if profile.Credentials != filepath.Join(home, "old.json") {
		t.Fatalf("credentials = %q", profile.Credentials)
	}
	if profile.MCPSocket != filepath.Join(home, "mcp.sock") {
		t.Fatalf("mcp socket = %q", profile.MCPSocket)
	}
}

func TestSetupKeepsSocketURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_CONFIG", "")

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{
		"setup",
		"--server", "http://127.0.0.1:3520",
		"--mcp-socket", "tcp://127.0.0.1:3523",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("setup = %d, stderr = %s", code, stderr.String())
	}
	profile := loadProfile()
	if profile.MCPSocket != "tcp://127.0.0.1:3523" {
		t.Fatalf("mcp socket = %q", profile.MCPSocket)
	}
	if profile.RuntimeToken != "" {
		t.Fatalf("setup wrote implicit runtime token: %q", profile.RuntimeToken)
	}
}

func TestProfileCanonicalRuntimeNameAndLegacyFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN", "")

	path, err := saveProfile(cliProfile{
		Server:       "http://127.0.0.1:3520",
		Runtime:      "echo1",
		RuntimeToken: "runtime-secret",
	})
	if err != nil {
		t.Fatalf("saveProfile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `runtime_name: "echo1"`) {
		t.Fatalf("canonical profile missing runtime_name: %s", text)
	}
	if strings.Contains(text, "\nruntime:") || strings.HasPrefix(text, "runtime:") {
		t.Fatalf("canonical profile still writes legacy runtime: %s", text)
	}
	if err := os.WriteFile(path, []byte("runtime: legacy-runtime\nserver: \"http://127.0.0.1:3520\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := loadProfile()
	if loaded.Runtime != "legacy-runtime" {
		t.Fatalf("legacy runtime fallback = %q", loaded.Runtime)
	}
	if _, err := saveProfile(loaded); err != nil {
		t.Fatal(err)
	}
	upgraded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(upgraded), `runtime_name: "legacy-runtime"`) || strings.Contains(string(upgraded), "runtime: ") {
		t.Fatalf("legacy profile was not upgraded canonically: %s", upgraded)
	}
}

func TestDefaultAdminTokenHasNoImplicitWeakDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN", "")
	if _, err := saveProfile(cliProfile{Server: "http://127.0.0.1:3520"}); err != nil {
		t.Fatal(err)
	}
	if got := defaultAdminTokenValue(); got != "" {
		t.Fatalf("defaultAdminTokenValue() = %q, want empty (no weak default)", got)
	}
}

func TestResolveServerFollowsSharedPrecedence(t *testing.T) {
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	for _, name := range []string{"LEVIER_SERVER", "LEVIER_APP_URL", "LEVIER_URL"} {
		t.Setenv(name, "")
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), []byte(`{"server":"http://project.test:3520"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := saveProfile(cliProfile{Server: "http://profile.test:3520"}); err != nil {
		t.Fatal(err)
	}
	credentials := &appCredentials{Server: "http://credentials.test:3520"}

	if got := resolveServer("", credentials); got != "http://project.test:3520" {
		t.Fatalf("project server precedence = %q", got)
	}
	t.Setenv("LEVIER_URL", "http://url.test:3520/")
	if got := resolveServer("", credentials); got != "http://url.test:3520" {
		t.Fatalf("LEVIER_URL precedence = %q", got)
	}
	t.Setenv("LEVIER_APP_URL", "http://app-url.test:3520")
	if got := resolveServer("", credentials); got != "http://app-url.test:3520" {
		t.Fatalf("LEVIER_APP_URL precedence = %q", got)
	}
	t.Setenv("LEVIER_SERVER", "http://server.test:3520")
	if got := resolveServer("", credentials); got != "http://server.test:3520" {
		t.Fatalf("LEVIER_SERVER precedence = %q", got)
	}
	if got := resolveServer("http://flag.test:3520", credentials); got != "http://flag.test:3520" {
		t.Fatalf("flag server precedence = %q", got)
	}
}

func TestDefaultCredentialsHonorsAppCredentialsEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_APP_CREDENTIALS", "~/app-creds.json")
	t.Setenv("LEVIER_CREDENTIALS", "/other/creds.json")
	got := defaultCredentialsValue()
	if !filepath.IsAbs(got) || strings.Contains(got, "~") {
		t.Fatalf("expanded credentials path = %q", got)
	}
	if filepath.Base(got) != "app-creds.json" {
		t.Fatalf("credentials path = %q", got)
	}
}

func TestAdminTokenProfileBinding(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN", "")
	if _, err := saveProfile(cliProfile{
		Server:     "http://127.0.0.1:3520",
		AdminToken: "local-profile-token",
	}); err != nil {
		t.Fatal(err)
	}
	if got := adminTokenForServer("http://localhost:3520"); got != "local-profile-token" {
		t.Fatalf("loopback-equivalent token = %q", got)
	}
	if got := adminTokenForServer("localhost:3520"); got != "local-profile-token" {
		t.Fatalf("scheme-less token = %q", got)
	}
	if got := adminTokenForServer("127.0.0.1:3520"); got != "local-profile-token" {
		t.Fatalf("scheme-less loopback token = %q", got)
	}
	if got := adminTokenForServer("http://[::1]:3520"); got != "local-profile-token" {
		t.Fatalf("IPv6 loopback token = %q", got)
	}
	if got := adminTokenForServer("http://remote.example:3520"); got != "" {
		t.Fatalf("profile token leaked to other origin: %q", got)
	}
}

func TestProfilePathExpandsLevierHomeTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("home directory unavailable")
	}
	t.Setenv("LEVIER_HOME", "~/levier-tilde-probe")
	got, err := profilePath()
	if err != nil {
		t.Fatalf("profilePath: %v", err)
	}
	want := filepath.Join(home, "levier-tilde-probe", "config.yaml")
	if got != want {
		t.Fatalf("profilePath() = %q, want %q", got, want)
	}
}

func TestConfigPathExpandsTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LEVIER_HOME", t.TempDir())
	configPath := filepath.Join(home, "levier.yaml")
	if err := os.WriteFile(configPath, []byte(`
config_version: 1
environment: development
http:
  admin_token: "admin-example-token"
grpc:
  daemon_tokens:
    daemon-local-1: "daemon-example-token"
database:
  url: "postgres://example-user:example-pass@localhost:5432/levier"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runConfigCheck([]string{"--config", "~/levier.yaml", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config check with ~ = %d, stderr = %s", code, stderr.String())
	}
}

func TestLegacyProfilePortsAreNormalized(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEVIER_HOME", home)
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	t.Setenv("LEVIER_CONFIG", "")

	if _, err := saveProfile(cliProfile{
		Server:            "http://127.0.0.1:8080",
		MiddlewareAddress: "127.0.0.1:9090",
		MCPSocket:         "tcp://127.0.0.1:9091",
	}); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	profile := loadProfile()
	if profile.Server != "http://127.0.0.1:3520" {
		t.Fatalf("server = %q", profile.Server)
	}
	if profile.MiddlewareAddress != "127.0.0.1:3522" {
		t.Fatalf("grpc = %q", profile.MiddlewareAddress)
	}
	if profile.MCPSocket != "tcp://127.0.0.1:3523" {
		t.Fatalf("mcp socket = %q", profile.MCPSocket)
	}
	if defaultServerValue() != "http://127.0.0.1:3520" {
		t.Fatalf("defaultServerValue() = %q", defaultServerValue())
	}
}
