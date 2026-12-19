package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateCLIProfile(t *testing.T) {
	t.Helper()
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_RUNTIME_NAME", "")
}

func TestRunRuntimeInitWritesGuideWithoutTouchingReadme(t *testing.T) {
	t.Chdir(t.TempDir())
	isolateCLIProfile(t)
	if err := os.WriteFile("README.md", []byte("# project readme\n"), 0o644); err != nil {
		t.Fatalf("seed README.md: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runtime init = %d, stderr = %s", code, stderr.String())
	}
	guide, err := os.ReadFile("RUNTIME_GUIDE.md")
	if err != nil {
		t.Fatalf("read RUNTIME_GUIDE.md: %v", err)
	}
	for _, want := range []string{"Levier Runtime 快速指南", "runtime.py", "能力（Capabilities）"} {
		if !strings.Contains(string(guide), want) {
			t.Fatalf("RUNTIME_GUIDE.md missing %q: %s", want, guide)
		}
	}
	readme, err := os.ReadFile("README.md")
	if err != nil || string(readme) != "# project readme\n" {
		t.Fatalf("README.md changed: %q, %v", readme, err)
	}
	if !strings.Contains(stdout.String(), "created RUNTIME_GUIDE.md") {
		t.Fatalf("runtime init output = %s", stdout.String())
	}
}

func TestRunRuntimeInitKeepsExistingGuide(t *testing.T) {
	t.Chdir(t.TempDir())
	isolateCLIProfile(t)
	if err := os.WriteFile("RUNTIME_GUIDE.md", []byte("# custom guide\n"), 0o644); err != nil {
		t.Fatalf("seed RUNTIME_GUIDE.md: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runtime init = %d, stderr = %s", code, stderr.String())
	}
	guide, err := os.ReadFile("RUNTIME_GUIDE.md")
	if err != nil || string(guide) != "# custom guide\n" {
		t.Fatalf("RUNTIME_GUIDE.md was overwritten: %q, %v", guide, err)
	}
	if !strings.Contains(stdout.String(), "RUNTIME_GUIDE.md already exists; left unchanged") {
		t.Fatalf("runtime init output = %s", stdout.String())
	}
}

func TestRunRuntimeInitRegistersIdentityAndWritesLocator(t *testing.T) {
	isolateCLIProfile(t)
	var registered string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/admin/runtimes/register" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer admin" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		registered = body.Name
		_ = json.NewEncoder(w).Encode(map[string]any{"runtime_name": body.Name})
	}))
	defer server.Close()
	if _, err := saveProfile(cliProfile{Server: server.URL, AdminToken: "admin"}); err != nil {
		t.Fatalf("save profile: %v", err)
	}

	projectDir := t.TempDir()
	t.Chdir(projectDir)
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit([]string{"--name", "demo-runtime"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runtime init = %d, stderr = %s", code, stderr.String())
	}
	if registered != "demo-runtime" {
		t.Fatalf("registered runtime = %q", registered)
	}
	if !strings.Contains(stdout.String(), "registered runtime: demo-runtime") {
		t.Fatalf("runtime init output = %s", stdout.String())
	}
	raw, err := os.ReadFile(filepath.Join(projectDir, ".levier-runtime.json"))
	if err != nil {
		t.Fatalf("read locator: %v", err)
	}
	var locator runtimeLocator
	if err := json.Unmarshal(raw, &locator); err != nil {
		t.Fatalf("decode locator: %v", err)
	}
	if locator.RuntimeName != "demo-runtime" || locator.Entrypoint != "runtime.py" {
		t.Fatalf("locator = %+v", locator)
	}
}

func TestRunRuntimeInitSessionChatTemplate(t *testing.T) {
	t.Chdir(t.TempDir())
	isolateCLIProfile(t)
	if err := os.WriteFile("runtime.yaml", []byte("# existing\n"), 0o644); err != nil {
		t.Fatalf("seed runtime.yaml: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit([]string{"--template", "session-chat", "--name", "chat-demo"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runtime init = %d, stderr = %s", code, stderr.String())
	}
	raw, err := os.ReadFile("runtime.py")
	if err != nil {
		t.Fatalf("read runtime.py: %v", err)
	}
	for _, want := range []string{"ctx.session.load", "ctx.finish", "capabilities=CAPABILITIES"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("runtime.py missing %q", want)
		}
	}
	config, err := os.ReadFile("runtime.yaml")
	if err != nil || string(config) != "# existing\n" {
		t.Fatalf("existing runtime.yaml changed: %q, %v", config, err)
	}
}

func TestRunRuntimeInitSessionChatWritesStarterConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	isolateCLIProfile(t)
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit([]string{"--template", "session-chat", "--name", "chat-demo"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runtime init = %d, stderr = %s", code, stderr.String())
	}
	config, err := os.ReadFile("runtime.yaml")
	if err != nil {
		t.Fatalf("read runtime.yaml: %v", err)
	}
	for _, want := range []string{"name: \"chat-demo\"", "type: longterm", "store: file", "path: sessions"} {
		if !strings.Contains(string(config), want) {
			t.Fatalf("runtime.yaml missing %q: %s", want, config)
		}
	}
}

func TestRunRuntimeInitRejectsUnknownTemplate(t *testing.T) {
	t.Chdir(t.TempDir())
	isolateCLIProfile(t)
	var stdout, stderr bytes.Buffer
	code := runRuntimeInit([]string{"--template", "nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("runtime init = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "invalid value for --template") {
		t.Fatalf("stderr = %s", stderr.String())
	}
	if _, err := os.Stat("runtime.py"); !os.IsNotExist(err) {
		t.Fatalf("runtime.py should not be created, err = %v", err)
	}
}
