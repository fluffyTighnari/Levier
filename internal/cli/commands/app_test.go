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

func newAppTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/admin/apps":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"app": map[string]any{
					"app_id":     "app_1",
					"name":       "demo",
					"status":     "active",
					"multiagent": false,
				},
				"api_key": "secret-key",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/admin/apps/app_1/rotate-key":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"api_key": "new-secret-key"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/app_1":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"app_id":     "app_1",
				"name":       "demo",
				"status":     "active",
				"multiagent": false,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/ws-token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ws_url":     "/api/v1/ws",
				"ws_token":   "ws-token",
				"expires_in": 60,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/admin/apps":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"apps": []map[string]any{{
					"app_id":     "app_1",
					"name":       "demo",
					"status":     "active",
					"multiagent": false,
					"created_at": "2026-11-19T00:00:00Z",
					"updated_at": "2026-11-19T00:00:00Z",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestRunAppInitShowRotate(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newAppTestServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")

	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "secret-key") {
		t.Fatalf("app init leaked key: %s", stdout.String())
	}
	credentials, err := readCredentials(path)
	if err != nil {
		t.Fatalf("read credentials: %v", err)
	}
	if credentials.AppID != "app_1" || credentials.APIKey != "secret-key" {
		t.Fatalf("credentials = %+v", credentials)
	}
	guide, err := os.ReadFile("APP_GUIDE.md")
	if err != nil {
		t.Fatalf("read APP_GUIDE.md: %v", err)
	}
	if !strings.Contains(string(guide), "Levier App") ||
		!strings.Contains(string(guide), "@tool") ||
		!strings.Contains(string(guide), "demo") ||
		strings.Contains(string(guide), "{{") {
		t.Fatalf("APP_GUIDE.md = %s", guide)
	}
	if _, err := os.Stat("README.md"); !os.IsNotExist(err) {
		t.Fatalf("README.md should not be created, err = %v", err)
	}
	if !strings.Contains(stdout.String(), `"guide": "APP_GUIDE.md"`) {
		t.Fatalf("app init JSON missing guide: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runAppShow([]string{
		"--credentials", path,
		"--server", server.URL,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app show = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "app_1") {
		t.Fatalf("app show output = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runAppRotateKey([]string{
		"--credentials", path,
		"--server", server.URL,
		"--admin-token", "admin",
		"--yes",
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app rotate-key = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "new-secret-key") {
		t.Fatalf("app rotate-key leaked key: %s", stdout.String())
	}
	credentials, err = readCredentials(path)
	if err != nil {
		t.Fatalf("read rotated credentials: %v", err)
	}
	if credentials.APIKey != "new-secret-key" {
		t.Fatalf("rotated api key = %q", credentials.APIKey)
	}
}

func TestRunAppInitRotatePersistsBackup(t *testing.T) {
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/admin/apps":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"app": map[string]any{"app_id": "app_1", "name": "demo", "status": "active"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/admin/apps/app_1/rotate-key":
			_ = json.NewEncoder(w).Encode(map[string]any{"api_key": "rotated-secret"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/app_1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"app_id": "app_1", "name": "demo", "status": "active", "multiagent": false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if _, err := writeCredentials(path, appCredentials{
		CredentialVersion: credentialVersion,
		AppID:             "app_1",
		AppName:           "demo",
		APIKey:            "old-secret",
		Server:            server.URL,
	}, false); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
		"--rotate", "--yes", "--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init --rotate = %d, stderr = %s", code, stderr.String())
	}
	credentials, err := readCredentials(path)
	if err != nil {
		t.Fatalf("read rotated credentials: %v", err)
	}
	if credentials.APIKey != "rotated-secret" {
		t.Fatalf("new key = %q", credentials.APIKey)
	}
	backup, err := readCredentials(path + ".bak")
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if backup.APIKey != "old-secret" {
		t.Fatalf("backup key = %q", backup.APIKey)
	}
	if !strings.Contains(stdout.String(), `"rotated": true`) || strings.Contains(stdout.String(), "rotated-secret") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestRunAppCheckUnauthorizedWithoutEnvelopeExitsThree(t *testing.T) {
	isolateCLIEnvironment(t)
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if _, err := writeCredentials(path, appCredentials{
		AppID: "app_1", AppName: "demo", APIKey: "key", Server: server.URL,
	}, false); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runAppCheck([]string{"--credentials", path, "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("app check 401 = %d, want 3; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "AUTH_REQUIRED" {
		t.Fatalf("app check envelope = %#v", decoded)
	}
}

func TestRunAppCheckAndList(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_SERVER", "")
	t.Setenv("LEVIER_CREDENTIALS", "")
	server := newAppTestServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")

	var stdout, stderr bytes.Buffer
	if code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	credentials, err := readCredentials(path)
	if err != nil {
		t.Fatalf("read credentials: %v", err)
	}
	if credentials.CredentialVersion != credentialVersion || credentials.Server != server.URL {
		t.Fatalf("credentials = %+v", credentials)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runAppCheck([]string{"--credentials", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("app check = %d, stderr = %s, stdout = %s", code, stderr.String(), stdout.String())
	}
	if strings.Contains(stdout.String(), credentials.APIKey) || !strings.Contains(stdout.String(), "app check: PASS") {
		t.Fatalf("app check output = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runAppCheck([]string{"--credentials", path, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("app check --json = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), credentials.APIKey) || !strings.Contains(stdout.String(), `"ok": true`) {
		t.Fatalf("app check JSON = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runAppList([]string{"--server", server.URL, "--admin-token", "admin", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("app list = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "app_1") {
		t.Fatalf("app list output = %s", stdout.String())
	}
}

func TestRunAppInitUsesAdminTokenEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newAppTestServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")
	t.Setenv("LEVIER_ADMIN_TOKEN", "admin")

	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	credentials, err := readCredentials(path)
	if err != nil {
		t.Fatalf("read credentials: %v", err)
	}
	if credentials.APIKey != "secret-key" {
		t.Fatalf("api key = %q", credentials.APIKey)
	}
}

func TestRunAppInitDryRunNeedsNoToken(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "credentials.json")
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--dry-run",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init --dry-run = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "would create app") || !strings.Contains(stdout.String(), "guide: APP_GUIDE.md") {
		t.Fatalf("dry-run output = %s", stdout.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote credentials: %v", err)
	}
	if _, err := os.Stat("APP_GUIDE.md"); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote guide: %v", err)
	}
}

func TestRunAppInitRefusesExistingCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, []byte(`{"credential_version":1,"app_id":"app_1","api_key":"x"}`), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", "http://127.0.0.1:1",
		"--admin-token", "admin",
	}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("app init existing = %d, want 2", code)
	}
}

func TestRunAppInitKeepsExistingGuide(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newAppTestServer(t)
	defer server.Close()
	if err := os.WriteFile("APP_GUIDE.md", []byte("# custom guide\n"), 0o644); err != nil {
		t.Fatalf("seed APP_GUIDE.md: %v", err)
	}
	path := filepath.Join(t.TempDir(), "credentials.json")
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	guide, err := os.ReadFile("APP_GUIDE.md")
	if err != nil || string(guide) != "# custom guide\n" {
		t.Fatalf("APP_GUIDE.md was overwritten: %q, %v", guide, err)
	}
}

func TestRunAppInitFastAPIBridgeTemplate(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newAppTestServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")

	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
		"--template", "fastapi-bridge",
		"--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"template_file": "levier_bridge.py"`) {
		t.Fatalf("app init JSON missing template_file: %s", stdout.String())
	}
	raw, err := os.ReadFile("levier_bridge.py")
	if err != nil {
		t.Fatalf("read levier_bridge.py: %v", err)
	}
	for _, want := range []string{"class LevierBridge", "def chat(", "MESSAGE_COMPLETED"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("levier_bridge.py missing %q", want)
		}
	}
	if _, err := os.Stat("README.md"); !os.IsNotExist(err) {
		t.Fatalf("README.md should not be created, err = %v", err)
	}
}

func TestRunAppInitFastAPIBridgeKeepsExistingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	server := newAppTestServer(t)
	defer server.Close()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile("levier_bridge.py", []byte("# custom bridge\n"), 0o644); err != nil {
		t.Fatalf("seed levier_bridge.py: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--server", server.URL,
		"--admin-token", "admin",
		"--template", "fastapi-bridge",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("app init = %d, stderr = %s", code, stderr.String())
	}
	raw, err := os.ReadFile("levier_bridge.py")
	if err != nil || string(raw) != "# custom bridge\n" {
		t.Fatalf("levier_bridge.py changed: %q, %v", raw, err)
	}
}

func TestRunAppInitTemplateDryRunAndUnknown(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "credentials.json")
	var stdout, stderr bytes.Buffer
	code := runAppInit([]string{
		"--name", "demo",
		"--credentials-out", path,
		"--dry-run",
		"--template", "fastapi-bridge",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("dry-run = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "template: levier_bridge.py") {
		t.Fatalf("dry-run output = %s", stdout.String())
	}
	if _, err := os.Stat("levier_bridge.py"); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote levier_bridge.py: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = runAppInit([]string{"--name", "demo", "--template", "nope"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "invalid value for --template") {
		t.Fatalf("unknown template = %d, stderr = %s", code, stderr.String())
	}
}
