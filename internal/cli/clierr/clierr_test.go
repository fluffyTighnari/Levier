// Levier — internal/cli/clierr tests.
// Copyright 2026 The Levier Authors.
package clierr

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestExitCodeForCode(t *testing.T) {
	cases := map[Code]int{
		InvalidArgument:        2,
		ConfigError:            2,
		NotFound:               2,
		AuthRequired:           3,
		CredentialsError:       3,
		Unauthorized:           3,
		Forbidden:              3,
		NetworkError:           4,
		UpstreamError:          4,
		RateLimited:            4,
		RequestTimeout:         4,
		ResponseTooLarge:       4,
		ConfirmationRequired:   5,
		Conflict:               5,
		PreconditionFailed:     5,
		Cancelled:              5,
		OperationTimeout:       5,
		ChildProcessFailed:     6,
		ConfigValidationFailed: 1,
		ExecutionFailed:        1,
		CheckFailed:            1,
		Internal:               1,
	}
	for code, want := range cases {
		if got := ExitCodeForCode(code); got != want {
			t.Errorf("ExitCodeForCode(%s) = %d, want %d", code, got, want)
		}
		if got := New(code, "x").ExitCode(); got != want {
			t.Errorf("New(%s).ExitCode() = %d, want %d", code, got, want)
		}
	}
	if got := New(Code("NOT_A_STANDARD_CODE"), "x").ExitCode(); got != 1 {
		t.Fatalf("unknown code exit = %d, want 1", got)
	}
}

func TestHTTPClassification(t *testing.T) {
	cases := []struct {
		status   int
		upstream string
		code     Code
		exit     int
	}{
		{400, "", InvalidArgument, 2},
		{400, "INVALID_ARGUMENT", InvalidArgument, 2},
		{404, "", NotFound, 2},
		{422, "", InvalidArgument, 2},
		{422, "CONFIG_ERROR", ConfigError, 2},
		{401, "", Unauthorized, 3},
		{401, "AUTH_REQUIRED", AuthRequired, 3},
		{403, "FORBIDDEN", Forbidden, 3},
		{409, "", Conflict, 5},
		{409, "CONFLICT", Conflict, 5},
		{409, "RUN_ALREADY_TERMINAL", UpstreamError, 4},
		{412, "", PreconditionFailed, 5},
		{412, "CONFLICT", Conflict, 5},
		{429, "", RateLimited, 4},
		{500, "", UpstreamError, 4},
		{503, "EXECUTION_FAILED", UpstreamError, 4},
		{418, "", UpstreamError, 4},
		{418, "CHECK_FAILED", CheckFailed, 1},
		{418, "MADE_UP_CODE", UpstreamError, 4},
	}
	for _, test := range cases {
		err := FromHTTP(test.status, test.upstream, "boom", "", false)
		if err.Code != test.code {
			t.Errorf("FromHTTP(%d, %q).Code = %s, want %s", test.status, test.upstream, err.Code, test.code)
		}
		if err.ExitCode() != test.exit {
			t.Errorf("FromHTTP(%d, %q) exit = %d, want %d", test.status, test.upstream, err.ExitCode(), test.exit)
		}
	}
	unknown := FromHTTP(418, "MADE_UP_CODE", "boom", "req-1", false)
	if unknown.Details["upstream_code"] != "MADE_UP_CODE" {
		t.Fatalf("unknown code details = %#v", unknown.Details)
	}
	if unknown.RequestID != "req-1" {
		t.Fatalf("request id = %q", unknown.RequestID)
	}
	if !FromHTTP(409, "", "", "", false).Retryable == false {
		t.Fatalf("conflict must not be retryable")
	}
	if FromHTTP(409, "", "", "", false).Message == "" {
		t.Fatalf("missing default message")
	}
	if !FromHTTP(500, "", "x", "", false).Retryable {
		t.Fatalf("5xx should be retryable")
	}
	if !FromHTTP(429, "", "x", "", false).Retryable {
		t.Fatalf("429 should be retryable")
	}
}

func TestTransportClassification(t *testing.T) {
	if err := FromTransport(fmt.Errorf("wrap: %w", context.DeadlineExceeded)); err.Code != RequestTimeout || err.ExitCode() != 4 {
		t.Fatalf("deadline = %+v", err)
	}
	if err := FromTransport(context.Canceled); err.Code != Cancelled || err.ExitCode() != 5 {
		t.Fatalf("canceled = %+v", err)
	}
	wrapped := &Error{Code: AuthRequired, Message: "auth"}
	if got := FromTransport(wrapped); got != wrapped {
		t.Fatalf("structured error should pass through")
	}
	plain := FromTransport(errors.New("dial tcp 127.0.0.1:3520: connect: connection refused"))
	if plain.Code != NetworkError || plain.ExitCode() != 4 {
		t.Fatalf("network = %+v", plain)
	}
}

func TestAsAndExitCode(t *testing.T) {
	if ExitCode(nil) != 0 {
		t.Fatal("nil exit")
	}
	if ExitCode(errors.New("plain")) != 1 {
		t.Fatal("plain exit")
	}
	wrapped := fmt.Errorf("outer: %w", &Error{Code: Conflict, Message: "state"})
	if ExitCode(wrapped) != 5 {
		t.Fatalf("wrapped exit = %d", ExitCode(wrapped))
	}
	if _, ok := As(wrapped); !ok {
		t.Fatal("As failed")
	}
}

func TestKnown(t *testing.T) {
	if code, ok := Known(" conflict "); !ok || code != Conflict {
		t.Fatalf("Known conflict = %q, %v", code, ok)
	}
	if _, ok := Known(""); ok {
		t.Fatal("empty code must not be known")
	}
	if _, ok := Known("HTTP_409"); ok {
		t.Fatal("HTTP_409 must not be a standard code")
	}
}
