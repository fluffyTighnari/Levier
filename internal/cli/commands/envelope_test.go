// Levier — internal/cli/commands envelope and exit-code tests.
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

type decodedEnvelope struct {
	OK    bool `json:"ok"`
	Error struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Retryable bool           `json:"retryable"`
		Fix       string         `json:"fix"`
		RequestID string         `json:"request_id"`
		Details   map[string]any `json:"details"`
	} `json:"error"`
}

func decodeEnvelope(t *testing.T, raw string) decodedEnvelope {
	t.Helper()
	var decoded decodedEnvelope
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("stdout is not a single JSON document: %v\n%s", err, raw)
	}
	return decoded
}

func TestVersionJSONEnvelope(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"version", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("version --json = %d, stderr = %s", code, stderr.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded["ok"] != true {
		t.Fatalf("ok = %#v", decoded["ok"])
	}
	if decoded["spec_version"] != "1.0" {
		t.Fatalf("spec_version = %#v", decoded["spec_version"])
	}
	if decoded["command_schema_version"] != float64(1) {
		t.Fatalf("command_schema_version = %#v", decoded["command_schema_version"])
	}
}

func TestAPIErrorJSONEnvelopeAndExitCodes(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	cases := []struct {
		name       string
		status     int
		body       string
		wantExit   int
		wantCode   string
		wantDetail string
	}{
		{
			name:       "conflict with unknown business code maps to upstream error",
			status:     http.StatusConflict,
			body:       `{"error":{"code":"RUN_NOT_CANCELLABLE","message":"run already finished","retryable":false}}`,
			wantExit:   4,
			wantCode:   "UPSTREAM_ERROR",
			wantDetail: "RUN_NOT_CANCELLABLE",
		},
		{
			name:     "known conflict code maps to 5",
			status:   http.StatusConflict,
			body:     `{"error":{"code":"CONFLICT","message":"run already finished","retryable":false}}`,
			wantExit: 5,
			wantCode: "CONFLICT",
		},
		{
			name:     "unauthorized envelope keeps standard code",
			status:   http.StatusUnauthorized,
			body:     `{"error":{"code":"AUTH_REQUIRED","message":"admin token is required","retryable":false,"fix":"set LEVIER_ADMIN_TOKEN"}}`,
			wantExit: 3,
			wantCode: "AUTH_REQUIRED",
		},
		{
			name:       "upstream failure maps to 4",
			status:     http.StatusInternalServerError,
			body:       `{"error":{"code":"INTERNAL","message":"database unavailable","retryable":true}}`,
			wantExit:   4,
			wantCode:   "UPSTREAM_ERROR",
			wantDetail: "INTERNAL",
		},
		{
			name:     "non JSON error does not leak body",
			status:   http.StatusBadRequest,
			body:     `secret-body-value`,
			wantExit: 2,
			wantCode: "INVALID_ARGUMENT",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-ID", "req-server")
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code := runAppList([]string{"--server", server.URL, "--admin-token", "admin", "--json"}, &stdout, &stderr)
			if code != test.wantExit {
				t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", code, test.wantExit, stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("json mode wrote stderr: %s", stderr.String())
			}
			decoded := decodeEnvelope(t, stdout.String())
			if decoded.OK || decoded.Error.Code != test.wantCode {
				t.Fatalf("envelope = %#v", decoded)
			}
			if decoded.Error.RequestID != "req-server" {
				t.Fatalf("request_id = %q", decoded.Error.RequestID)
			}
			if test.wantDetail != "" && decoded.Error.Details["upstream_code"] != test.wantDetail {
				t.Fatalf("details = %#v", decoded.Error.Details)
			}
			if strings.Contains(stdout.String(), "secret-body-value") || strings.Contains(stderr.String(), "secret-body-value") {
				t.Fatalf("raw response body leaked")
			}
		})
	}
}

func TestNetworkFailureJSONEnvelope(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	var stdout, stderr bytes.Buffer
	code := runAppList([]string{"--server", url, "--admin-token", "admin", "--json"}, &stdout, &stderr)
	if code != 4 {
		t.Fatalf("network exit = %d, stderr = %s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "NETWORK_ERROR" || !decoded.Error.Retryable {
		t.Fatalf("envelope = %#v", decoded)
	}
}

func TestConfirmationRequiredJSONEnvelope(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	credentials := filepath.Join(t.TempDir(), "credentials.json")
	if _, err := writeCredentials(credentials, appCredentials{
		CredentialVersion: credentialVersion,
		AppID:             "app_1",
		AppName:           "demo",
		Server:            "http://127.0.0.1:3520",
		APIKey:            "mw_test_key",
	}, false); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runAppRotateKey([]string{
		"--credentials", credentials,
		"--admin-token", "admin",
		"--json",
	}, &stdout, &stderr)
	if code != 5 {
		t.Fatalf("rotate without --yes --json = %d, want 5; stderr=%s", code, stderr.String())
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "CONFIRMATION_REQUIRED" || decoded.Error.Fix == "" {
		t.Fatalf("envelope = %#v", decoded)
	}
}
