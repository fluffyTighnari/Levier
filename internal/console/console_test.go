package console

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

var testStatic = fstest.MapFS{
	"index.html": &fstest.MapFile{Data: []byte(
		"<!doctype html><html><head><title>console</title></head><body>index-marker</body></html>",
	)},
	"assets/app.js": &fstest.MapFile{Data: []byte("console.log('app')")},
}

type upstreamRequest struct {
	Method string
	Path   string
	Query  string
	Host   string
	Header http.Header
	Body   []byte
}

type recordingUpstream struct {
	mu       sync.Mutex
	requests []upstreamRequest
}

func (u *recordingUpstream) record(r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.requests = append(u.requests, upstreamRequest{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.RawQuery,
		Host:   r.Host,
		Header: r.Header.Clone(),
		Body:   body,
	})
}

func (u *recordingUpstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.requests)
}

func (u *recordingUpstream) last(t *testing.T) upstreamRequest {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.requests) == 0 {
		t.Fatal("upstream received no requests")
	}
	return u.requests[len(u.requests)-1]
}

func newUpstream(t *testing.T, status int, body string) (*httptest.Server, *recordingUpstream) {
	t.Helper()
	recorder := &recordingUpstream{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.record(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server, recorder
}

func newConsole(t *testing.T, upstream string, mutate func(*Config)) *httptest.Server {
	t.Helper()
	parsed, err := url.Parse(upstream)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	cfg := Config{
		Upstream:     parsed,
		AdminToken:   "admin-secret",
		ConsoleToken: "console-secret",
		Static:       testStatic,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	handler, err := NewHandler(cfg)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func testClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}

func TestProxyInjectsCredentialAndStripsClientHeaders(t *testing.T) {
	upstream, recorder := newUpstream(t, http.StatusOK, `{"ok":true}`)
	console := newConsole(t, upstream.URL, nil)

	req, err := http.NewRequest(http.MethodGet, console.URL+"/admin/apps?limit=5", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer attacker")
	req.Header.Set("X-Console-Token", "attacker")
	req.Header.Set("X-Console-Other", "attacker")
	req.Header.Set("Cookie", "session=attacker")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	resp, err := testClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("body = %s", body)
	}

	got := recorder.last(t)
	if got.Method != http.MethodGet || got.Path != "/admin/apps" || got.Query != "limit=5" {
		t.Fatalf("upstream request = %+v", got)
	}
	if got.Header.Get("Authorization") != "Bearer admin-secret" {
		t.Fatalf("Authorization = %q", got.Header.Get("Authorization"))
	}
	if got.Header.Get(ConsoleTokenHeader) != "console-secret" {
		t.Fatalf("%s = %q", ConsoleTokenHeader, got.Header.Get(ConsoleTokenHeader))
	}
	for _, key := range []string{"X-Console-Other", "Cookie"} {
		if value := got.Header.Get(key); value != "" {
			t.Fatalf("%s leaked to upstream: %q", key, value)
		}
	}
	if forwarded := got.Header.Get("X-Forwarded-For"); strings.Contains(forwarded, "203.0.113.9") {
		t.Fatalf("client X-Forwarded-For was trusted: %q", forwarded)
	}
	upstreamURL, _ := url.Parse(upstream.URL)
	if got.Host != upstreamURL.Host {
		t.Fatalf("upstream Host = %q, want %q", got.Host, upstreamURL.Host)
	}
}

func TestProxyForwardsWriteBodyAndQuery(t *testing.T) {
	upstream, recorder := newUpstream(t, http.StatusAccepted, `{"accepted":true}`)
	console := newConsole(t, upstream.URL, nil)

	req, err := http.NewRequest(http.MethodPost, console.URL+"/api/v1/runs?x=1", strings.NewReader(`{"app_id":"app-1"}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", console.URL)
	resp, err := testClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	got := recorder.last(t)
	if got.Method != http.MethodPost || got.Path != "/api/v1/runs" || got.Query != "x=1" {
		t.Fatalf("upstream request = %+v", got)
	}
	if string(got.Body) != `{"app_id":"app-1"}` {
		t.Fatalf("body = %s", got.Body)
	}
}

func TestOriginGate(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		referer    string
		fetchSite  string
		allowed    []string
		wantStatus int
	}{
		{name: "no browser metadata", wantStatus: http.StatusOK},
		{name: "same origin", origin: "same", wantStatus: http.StatusOK},
		{name: "same origin referer", referer: "same", wantStatus: http.StatusOK},
		{name: "cross origin", origin: "http://evil.example", wantStatus: http.StatusForbidden},
		{name: "null origin", origin: "null", wantStatus: http.StatusForbidden},
		{name: "cross-site fetch metadata", origin: "same", fetchSite: "cross-site", wantStatus: http.StatusForbidden},
		{name: "explicitly allowed origin", origin: "http://vite.local:5173",
			allowed: []string{"http://vite.local:5173"}, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			upstream, recorder := newUpstream(t, http.StatusOK, `{"ok":true}`)
			console := newConsole(t, upstream.URL, func(cfg *Config) {
				cfg.AllowedOrigins = tt.allowed
			})
			origin := tt.origin
			if origin == "same" {
				origin = console.URL
			}
			referer := tt.referer
			if referer == "same" {
				referer = console.URL + "/runs"
			}
			req, err := http.NewRequest(http.MethodPost, console.URL+"/admin/apps", strings.NewReader(`{}`))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			if referer != "" {
				req.Header.Set("Referer", referer)
			}
			if tt.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tt.fetchSite)
			}
			resp, err := testClient().Do(req)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tt.wantStatus {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want %d, body = %s", resp.StatusCode, tt.wantStatus, body)
			}
			wantUpstreamCalls := 0
			if tt.wantStatus == http.StatusOK {
				wantUpstreamCalls = 1
			}
			if got := recorder.count(); got != wantUpstreamCalls {
				t.Fatalf("upstream calls = %d, want %d", got, wantUpstreamCalls)
			}
		})
	}
}

func TestStaticFilesAndSPAFallback(t *testing.T) {
	upstream, recorder := newUpstream(t, http.StatusOK, `{"ok":true}`)
	console := newConsole(t, upstream.URL, nil)

	tests := []struct {
		name        string
		path        string
		wantStatus  int
		wantBody    string
		wantType    string
		wantCaching string
	}{
		{name: "index", path: "/", wantStatus: http.StatusOK, wantBody: "index-marker", wantType: "text/html"},
		{name: "spa route", path: "/runs/run-1", wantStatus: http.StatusOK, wantBody: "index-marker", wantType: "text/html"},
		{name: "asset", path: "/assets/app.js", wantStatus: http.StatusOK, wantBody: "console.log", wantType: "javascript", wantCaching: "immutable"},
		{name: "missing asset", path: "/assets/missing.js", wantStatus: http.StatusNotFound, wantBody: "NOT_FOUND"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := testClient().Get(console.URL + tt.path)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", resp.StatusCode, tt.wantStatus, body)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Fatalf("body = %s, want %q", body, tt.wantBody)
			}
			if !strings.Contains(resp.Header.Get("Content-Type"), tt.wantType) {
				t.Fatalf("content-type = %q, want %q", resp.Header.Get("Content-Type"), tt.wantType)
			}
			if tt.wantCaching != "" && !strings.Contains(resp.Header.Get("Cache-Control"), tt.wantCaching) {
				t.Fatalf("cache-control = %q, want %q", resp.Header.Get("Cache-Control"), tt.wantCaching)
			}
		})
	}
	if got := recorder.count(); got != 0 {
		t.Fatalf("static requests hit upstream %d times", got)
	}
	if csp := respHeader(t, console.URL+"/"); csp == "" {
		t.Fatal("static response has no Content-Security-Policy")
	}
}

func respHeader(t *testing.T, target string) string {
	t.Helper()
	resp, err := testClient().Get(target)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	return resp.Header.Get("Content-Security-Policy")
}

func TestBackendPathsAreNotShadowedBySPA(t *testing.T) {
	upstream, recorder := newUpstream(t, http.StatusNotFound, `{"error":{"code":"RUN_NOT_FOUND"}}`)
	console := newConsole(t, upstream.URL, nil)

	resp, err := testClient().Get(console.URL + "/admin/runs/missing")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "RUN_NOT_FOUND") {
		t.Fatalf("body = %s", body)
	}
	if got := recorder.count(); got != 1 {
		t.Fatalf("upstream calls = %d, want 1", got)
	}
}

func TestUpstreamUnavailableDoesNotLeakCredentials(t *testing.T) {
	upstream, _ := newUpstream(t, http.StatusOK, `{"ok":true}`)
	console := newConsole(t, upstream.URL, nil)
	upstream.Close()

	resp, err := testClient().Get(console.URL + "/status")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "UPSTREAM_UNAVAILABLE") {
		t.Fatalf("body = %s", body)
	}
	for _, secret := range []string{"admin-secret", "console-secret"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("error body leaked %q: %s", secret, body)
		}
	}
}

func TestNewHandlerValidation(t *testing.T) {
	validURL, _ := url.Parse("http://127.0.0.1:3520")
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "missing upstream", cfg: Config{AdminToken: "token", Static: testStatic}},
		{name: "bad scheme", cfg: Config{Upstream: mustURL(t, "ftp://example"), AdminToken: "token", Static: testStatic}},
		{name: "missing host", cfg: Config{Upstream: mustURL(t, "http:///"), AdminToken: "token", Static: testStatic}},
		{name: "missing admin token", cfg: Config{Upstream: validURL, Static: testStatic}},
		{name: "missing index", cfg: Config{Upstream: validURL, AdminToken: "token", Static: fstest.MapFS{}}},
		{name: "missing static dir", cfg: Config{Upstream: validURL, AdminToken: "token", StaticDir: "does-not-exist"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewHandler(tt.cfg); err == nil {
				t.Fatal("NewHandler succeeded, want error")
			}
		})
	}
	if _, err := NewHandler(Config{Upstream: validURL, AdminToken: "token", Static: testStatic}); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	return parsed
}

func TestIsBackendPath(t *testing.T) {
	backend := []string{"/admin", "/admin/apps", "/api", "/api/v1/runs", "/status", "/healthz", "/readyz", "/metrics", "/meta"}
	for _, path := range backend {
		if !isBackendPath(path) {
			t.Fatalf("%q should be a backend path", path)
		}
	}
	spa := []string{"/", "/runs", "/apps", "/administrator", "/status/extra", "/assets/app.js"}
	for _, path := range spa {
		if isBackendPath(path) {
			t.Fatalf("%q should be an SPA path", path)
		}
	}
}

func TestStaticPostRejected(t *testing.T) {
	upstream, _ := newUpstream(t, http.StatusOK, `{"ok":true}`)
	console := newConsole(t, upstream.URL, nil)
	req, _ := http.NewRequest(http.MethodPost, console.URL+"/runs", strings.NewReader(`{}`))
	req.Header.Set("Origin", console.URL)
	resp, err := testClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
