package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelListAndProviderUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/admin/model-providers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"providers": []map[string]any{{
					"name":              "deepseek",
					"adapter":           "openai_compatible",
					"base_url":          "https://api.deepseek.com",
					"default_model":     "deepseek-flash",
					"models":            []string{"deepseek-flash"},
					"params":            map[string]string{"temperature": "0.2", "max_tokens": "4096"},
					"secret_ref":        "deepseek_api_key",
					"secret_configured": true,
					"enabled":           true,
					"default":           true,
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	if code := runModel([]string{
		"list", "--server", server.URL, "--admin-token", "admin", "--json",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("model list = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deepseek") || strings.Contains(stdout.String(), "secret-key") {
		t.Fatalf("model list output = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"provider", "list"}, &stdout, &stderr); code != 2 {
		t.Fatalf("provider command = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unknown command: provider") {
		t.Fatalf("provider stderr = %s", stderr.String())
	}
}

func TestModelRequiresAdminToken(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_SERVER", "")
	var stdout, stderr bytes.Buffer
	if code := runModelList(nil, &stdout, &stderr); code != 3 {
		t.Fatalf("model list without admin = %d, want 3", code)
	}
	if !strings.Contains(stderr.String(), "admin token is required") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestModelHelpUsesModelUsageOnly(t *testing.T) {
	for _, sub := range []string{"connect", "list", "check", "remove"} {
		t.Run(sub, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runModel([]string{sub, "--help"}, &stdout, &stderr); code != 0 {
				t.Fatalf("model %s --help = %d, stderr = %s", sub, code, stderr.String())
			}
			text := stdout.String()
			if strings.Contains(text, "levier provider") || strings.Contains(text, "usage: levier provider") {
				t.Fatalf("model %s help still exposes provider command: %s", sub, text)
			}
			if !strings.Contains(text, "usage: levier model "+sub) {
				t.Fatalf("model %s help missing usage: %s", sub, text)
			}
		})
	}
}
