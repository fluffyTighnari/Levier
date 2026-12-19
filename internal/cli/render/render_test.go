// Levier — internal/cli/render tests.
// Copyright 2026 The Levier Authors.
package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

func TestJSONSuccessAddsOK(t *testing.T) {
	var out bytes.Buffer
	type result struct {
		RunID string `json:"run_id"`
	}
	if err := JSONSuccess(&out, result{RunID: "run_1"}); err != nil {
		t.Fatalf("JSONSuccess: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v (%s)", err, out.String())
	}
	if decoded["ok"] != true || decoded["run_id"] != "run_1" {
		t.Fatalf("decoded = %#v", decoded)
	}
	if strings.Count(strings.TrimSpace(out.String()), "\n}") != 0 && !json.Valid(out.Bytes()) {
		t.Fatalf("not a single JSON document: %s", out.String())
	}
}

func TestJSONSuccessRejectsScalar(t *testing.T) {
	var out bytes.Buffer
	if err := JSONSuccess(&out, "text"); err == nil {
		t.Fatal("scalar success payload must fail")
	}
}

func TestJSONErrorEnvelopeAndRedaction(t *testing.T) {
	err := clierr.New(clierr.AuthRequired, "admin token is required").
		WithFix("set LEVIER_ADMIN_TOKEN or pass --admin-token").
		WithRequestID("req-7").
		WithDetail("authorization", "Bearer super-secret").
		WithDetail("token_source", "env").
		WithDetail("database_url", "postgres://example-user:example-pass@db/levier")
	var out bytes.Buffer
	if err := JSONError(&out, err); err != nil {
		t.Fatalf("JSONError: %v", err)
	}
	var decoded struct {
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
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.OK || decoded.Error.Code != "AUTH_REQUIRED" {
		t.Fatalf("decoded = %#v", decoded)
	}
	if decoded.Error.Fix == "" || decoded.Error.RequestID != "req-7" || decoded.Error.Retryable {
		t.Fatalf("fields = %#v", decoded.Error)
	}
	if decoded.Error.Details["authorization"] != "***" || decoded.Error.Details["database_url"] != "***" {
		t.Fatalf("secrets not redacted: %#v", decoded.Error.Details)
	}
	if decoded.Error.Details["token_source"] != "env" {
		t.Fatalf("safe metadata redacted: %#v", decoded.Error.Details)
	}
	if strings.Contains(out.String(), "super-secret") || strings.Contains(out.String(), "pass@db") {
		t.Fatalf("secret leaked: %s", out.String())
	}
}

func TestJSONWaitingShape(t *testing.T) {
	var out bytes.Buffer
	if err := JSONWaiting(&out, NewWaiting("run_1", map[string]any{"call": "approve"}, "")); err != nil {
		t.Fatalf("JSONWaiting: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded["ok"] != true || decoded["status"] != "waiting" || decoded["run_id"] != "run_1" {
		t.Fatalf("decoded = %#v", decoded)
	}
	if _, hasError := decoded["error"]; hasError {
		t.Fatalf("waiting must not carry error: %#v", decoded)
	}
}

func TestFailureHumanAndJSON(t *testing.T) {
	err := clierr.New(clierr.Conflict, "run already finished").WithFix("inspect with levier run show")
	var out, errBuf bytes.Buffer
	code := Failure(Streams{Out: &out, Err: &errBuf}, false, err)
	if code != 5 {
		t.Fatalf("human exit = %d, want 5", code)
	}
	if out.Len() != 0 {
		t.Fatalf("human mode wrote stdout: %s", out.String())
	}
	if !strings.Contains(errBuf.String(), "error: run already finished (CONFLICT)") ||
		!strings.Contains(errBuf.String(), "fix: inspect with levier run show") {
		t.Fatalf("human error = %s", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = Failure(Streams{Out: &out, Err: &errBuf}, true, err)
	if code != 5 {
		t.Fatalf("json exit = %d, want 5", code)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("json mode wrote stderr: %s", errBuf.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("json decode: %v (%s)", err, out.String())
	}
	if decoded["ok"] != false {
		t.Fatalf("decoded = %#v", decoded)
	}
}

func TestRedactionNested(t *testing.T) {
	input := map[string]any{
		"nested": map[string]any{
			"api_key":       "mw_secret",
			"token_source":  "flag",
			"retry_count":   3,
			"authorization": "Bearer abc",
		},
		"items": []any{map[string]any{"password": "hunter2"}},
		"note":  "Bearer xyz",
	}
	out := Redact(input).(map[string]any)
	nested := out["nested"].(map[string]any)
	if nested["api_key"] != "***" || nested["authorization"] != "***" {
		t.Fatalf("nested secrets: %#v", nested)
	}
	if nested["token_source"] != "flag" || nested["retry_count"] != 3 {
		t.Fatalf("nested safe: %#v", nested)
	}
	if out["note"] != "Bearer ***" {
		t.Fatalf("bearer = %#v", out["note"])
	}
	items := out["items"].([]any)
	if items[0].(map[string]any)["password"] != "***" {
		t.Fatalf("items = %#v", items)
	}
	if RedactMap(nil) != nil {
		t.Fatal("empty details must stay nil")
	}
}

func TestConfirmSharedRules(t *testing.T) {
	if err := Confirm(ConfirmOptions{Yes: true, JSON: true, IsTTY: false}); err != nil {
		t.Fatalf("--yes must accept: %v", err)
	}
	for _, opts := range []ConfirmOptions{
		{Yes: false, JSON: true, IsTTY: false, Command: "init --force"},
		{Yes: false, JSON: true, IsTTY: true, Command: "init --force"},
		{Yes: false, JSON: false, IsTTY: false, Command: "init --force"},
	} {
		err := Confirm(opts)
		if err == nil || clierr.ExitCode(err) != 5 {
			t.Fatalf("confirm %+v = %v", opts, err)
		}
		cliErr, _ := clierr.As(err)
		if cliErr.Code != clierr.ConfirmationRequired || cliErr.Fix == "" {
			t.Fatalf("confirm error = %#v", cliErr)
		}
	}
	var prompt bytes.Buffer
	if err := Confirm(ConfirmOptions{
		IsTTY:  true,
		In:     strings.NewReader("y\n"),
		Err:    &prompt,
		Prompt: "Remove volumes?",
	}); err != nil {
		t.Fatalf("tty yes: %v", err)
	}
	if !strings.Contains(prompt.String(), "Remove volumes? [y/N]: ") {
		t.Fatalf("prompt = %q", prompt.String())
	}
	if err := Confirm(ConfirmOptions{
		IsTTY: true,
		In:    strings.NewReader("n\n"),
		Err:   &prompt,
	}); clierr.ExitCode(err) != 5 {
		t.Fatalf("tty no = %v", err)
	}
	// Declined prompt must not wait for EOF-only stdin (empty answer = no).
	if err := Confirm(ConfirmOptions{
		IsTTY: true,
		In:    strings.NewReader(""),
		Err:   &prompt,
	}); clierr.ExitCode(err) != 5 {
		t.Fatalf("tty empty = %v", err)
	}
}

func TestValidateDryRunYes(t *testing.T) {
	if err := ValidateDryRunYes(true, true, true); clierr.ExitCode(err) != 2 {
		t.Fatalf("dry-run+yes = %v", err)
	}
	for _, args := range [][3]bool{
		{false, false, true},
		{true, true, false},
		{true, false, true},
	} {
		if err := ValidateDryRunYes(args[0], args[1], args[2]); err != nil {
			t.Fatalf("ValidateDryRunYes(%v) = %v", args, err)
		}
	}
}
