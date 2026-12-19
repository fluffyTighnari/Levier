// Levier — shared API client retry/limit tests.
// Copyright 2026 The Levier Authors.
package commands

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

func withFastRetries(t *testing.T) {
	t.Helper()
	previousBase, previousCap, previousMax := apiRetryBase, apiRetryCap, apiMaxAttempts
	apiRetryBase = time.Millisecond
	apiRetryCap = 5 * time.Millisecond
	apiMaxAttempts = 3
	t.Cleanup(func() {
		apiRetryBase, apiRetryCap, apiMaxAttempts = previousBase, previousCap, previousMax
	})
}

func TestAPIClientRetriesIdempotentGetOn5xx(t *testing.T) {
	withFastRetries(t)
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL","message":"temporary"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apps":[]}`))
	}))
	defer server.Close()
	client := newAPIClient(server.URL, "admin", 5*time.Second)
	if _, err := client.listApps(context.Background()); err != nil {
		t.Fatalf("listApps: %v", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
}

func TestAPIClientDoesNotRetryConflictOrUnsafePost(t *testing.T) {
	withFastRetries(t)
	var conflictAttempts atomic.Int32
	conflictServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conflictAttempts.Add(1)
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"CONFLICT","message":"state conflict"}}`))
	}))
	defer conflictServer.Close()
	client := newAPIClient(conflictServer.URL, "admin", 5*time.Second)
	_, err := client.listApps(context.Background())
	if err == nil || clierr.ExitCode(err) != 5 {
		t.Fatalf("conflict err = %v", err)
	}
	if conflictAttempts.Load() != 1 {
		t.Fatalf("409 retried: attempts = %d", conflictAttempts.Load())
	}

	var postAttempts atomic.Int32
	postServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		postAttempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer postServer.Close()
	client = newAPIClient(postServer.URL, "admin", 5*time.Second)
	if err := client.do(context.Background(), http.MethodPost, "/admin/apps", map[string]any{"name": "x"}, nil); err == nil {
		t.Fatal("expected error")
	}
	if postAttempts.Load() != 1 {
		t.Fatalf("non-idempotent POST retried: attempts = %d", postAttempts.Load())
	}
}

func TestAPIClientRetriesIdempotentPostAndHonorsRetryAfter(t *testing.T) {
	withFastRetries(t)
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			if r.Header.Get("Idempotency-Key") != "key-1" {
				t.Errorf("missing Idempotency-Key on attempt 1")
			}
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("Idempotency-Key") != "key-1" {
			t.Errorf("missing Idempotency-Key on retry")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"app":{"app_id":"app_1"},"api_key":"secret"}`))
	}))
	defer server.Close()
	client := newAPIClient(server.URL, "admin", 5*time.Second)
	var response createAppResponse
	err := client.doWithHeaders(
		context.Background(), http.MethodPost, "/admin/apps",
		map[string]any{"name": "demo"}, &response,
		map[string]string{"Idempotency-Key": "key-1"},
	)
	if err != nil {
		t.Fatalf("idempotent create: %v", err)
	}
	if response.App.AppID != "app_1" || attempts.Load() != 2 {
		t.Fatalf("response = %+v attempts = %d", response, attempts.Load())
	}
}

func TestAPIClientRetryAfterUsesCallerOverallDeadline(t *testing.T) {
	if testing.Short() {
		t.Skip("waits about one second for Retry-After")
	}
	withFastRetries(t)
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apps":[]}`))
	}))
	defer server.Close()
	// Per-request timeout is much shorter than Retry-After, while the caller's
	// overall deadline is long enough to honor it (CLI-RUN-002).
	client := newAPIClient(server.URL, "admin", 200*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.listApps(ctx); err != nil {
		t.Fatalf("listApps with long overall deadline: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}
}

func TestAPIClientRetryAfterExceedsDeadlineFailsFast(t *testing.T) {
	withFastRetries(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := newAPIClient(server.URL, "admin", 5*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := client.listApps(ctx)
	if err == nil || clierr.ExitCode(err) != 4 {
		t.Fatalf("err = %v, exit=%d", err, clierr.ExitCode(err))
	}
	if time.Since(started) > time.Second {
		t.Fatalf("waited too long for Retry-After: %s", time.Since(started))
	}
}

func TestHTTPGetRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, maxCLIResponseBytes+10))
	}))
	defer server.Close()
	if _, _, err := httpGet(context.Background(), server.Client(), server.URL, ""); err == nil {
		t.Fatal("oversized response accepted")
	}
}
