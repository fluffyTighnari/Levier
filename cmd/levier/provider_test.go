package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderListAndUpsert(t *testing.T) {
	var received map[string]any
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
		case r.Method == http.MethodPost && r.URL.Path == "/admin/model-providers":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			received = body
			body["secret_configured"] = true
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	if code := runProvider([]string{
		"list", "--server", server.URL, "--admin-token", "admin", "--json",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("provider list = %d, stderr = %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "secret-key") || !strings.Contains(stdout.String(), "deepseek") {
		t.Fatalf("provider list output = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runProvider([]string{
		"add",
		"--server", server.URL,
		"--admin-token", "admin",
		"--name", "deepseek",
		"--adapter", "openai",
		"--base-url", "https://api.deepseek.com",
		"--default-model", "deepseek-flash",
		"--models", "deepseek-flash,deepseek-reasoner",
		"--secret-ref", "deepseek_api_key",
		"--temperature", "0.3",
		"--max-tokens", "2048",
		"--default",
		"--json",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("provider add = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deepseek") {
		t.Fatalf("provider add output = %s", stdout.String())
	}
	params, ok := received["params"].(map[string]any)
	if !ok || params["temperature"] != "0.3" || params["max_tokens"] != "2048" {
		t.Fatalf("provider add params = %#v", received["params"])
	}
}

func TestProviderRequiresAdminToken(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_SERVER", "")
	var stdout, stderr bytes.Buffer
	if code := runProviderList(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("provider list without admin = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "admin token is required") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}
