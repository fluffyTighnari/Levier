// Package console serves the Levier web console.
//
// The console is a separate listener from the control plane: it serves the
// built SPA and forwards the API paths the browser needs through a same-origin
// reverse proxy. The admin credential is injected on the server and never
// reaches the browser.
//
// Copyright 2026 The Levier Authors.
package console

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

const (
	// ConsoleTokenHeader marks requests forwarded by the console proxy. A
	// control plane that configures a console token trusts actor metadata only
	// on requests carrying this header.
	ConsoleTokenHeader = "X-Console-Token"

	// DefaultListenAddr keeps the console on loopback unless an operator
	// deliberately exposes it to the LAN.
	DefaultListenAddr = "127.0.0.1:3521"

	// DefaultUpstream is the local control-plane HTTP address.
	DefaultUpstream = "http://127.0.0.1:3520"
)

const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"frame-ancestors 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'"

// Config describes one console handler.
type Config struct {
	// Upstream is the control-plane base URL. It must be absolute.
	Upstream *url.URL
	// AdminToken is injected as a bearer token on every proxied request.
	AdminToken string
	// ConsoleToken is forwarded as X-Console-Token when non-empty. The control
	// plane needs the same value configured to trust actor metadata.
	ConsoleToken string
	// AllowedOrigins lists extra origins permitted to send non-GET requests.
	// The console's own origin is always allowed.
	AllowedOrigins []string
	// Static supplies the SPA files. When nil, StaticDir or the embedded build
	// is used.
	Static fs.FS
	// StaticDir serves the SPA from disk, which is useful during development.
	StaticDir string
	// Logger receives proxy diagnostics. It never receives the admin token.
	Logger *slog.Logger
	// Transport overrides the HTTP transport used for proxied requests.
	Transport http.RoundTripper
}

// NewHandler builds the console HTTP handler.
func NewHandler(cfg Config) (http.Handler, error) {
	if cfg.Upstream == nil {
		return nil, errors.New("console: upstream is required")
	}
	if cfg.Upstream.Scheme != "http" && cfg.Upstream.Scheme != "https" {
		return nil, fmt.Errorf("console: upstream scheme must be http or https, got %q", cfg.Upstream.Scheme)
	}
	if cfg.Upstream.Host == "" {
		return nil, errors.New("console: upstream host is required")
	}
	if strings.TrimSpace(cfg.AdminToken) == "" {
		return nil, errors.New("console: admin token is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Static == nil && cfg.StaticDir != "" {
		info, err := os.Stat(cfg.StaticDir)
		if err != nil {
			return nil, fmt.Errorf("console: static dir: %w", err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("console: static dir %q is not a directory", cfg.StaticDir)
		}
		cfg.Static = os.DirFS(cfg.StaticDir)
	}
	if cfg.Static == nil {
		cfg.Static = embeddedStatic()
	}
	index, err := fs.ReadFile(cfg.Static, "index.html")
	if err != nil {
		return nil, fmt.Errorf("console: read index.html: %w", err)
	}
	upstream := *cfg.Upstream
	upstream.Path = strings.TrimSuffix(upstream.Path, "/")
	return &handler{
		proxy:          newProxy(upstream, cfg),
		static:         cfg.Static,
		index:          index,
		allowedOrigins: append([]string(nil), cfg.AllowedOrigins...),
	}, nil
}

type handler struct {
	proxy          *httputil.ReverseProxy
	static         fs.FS
	index          []byte
	allowedOrigins []string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setCommonHeaders(w)
	if isBackendPath(r.URL.Path) {
		if isWriteMethod(r.Method) && !h.originAllowed(r) {
			writeConsoleError(w, http.StatusForbidden, "ORIGIN_REJECTED",
				"cross-site console writes are not allowed")
			return
		}
		h.proxy.ServeHTTP(w, r)
		return
	}
	h.serveStatic(w, r)
}

func (h *handler) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeConsoleError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED",
			"the console serves read-only static content")
		return
	}
	setStaticHeaders(w)

	cleanPath := path.Clean("/" + r.URL.Path)
	if cleanPath == "/" {
		h.serveIndex(w, r)
		return
	}
	name := strings.TrimPrefix(cleanPath, "/")
	data, err := fs.ReadFile(h.static, name)
	if err != nil {
		// A missing file with an extension is a real 404, not a client-side
		// route. Returning index.html for /assets/app.js would turn a broken
		// build into a confusing content-type error.
		if path.Ext(name) != "" {
			writeConsoleError(w, http.StatusNotFound, "NOT_FOUND", "console asset not found")
			return
		}
		h.serveIndex(w, r)
		return
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", contentType)
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(h.index))
}

func setCommonHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
}

func setStaticHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
}

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead:
		return false
	default:
		return true
	}
}

func isBackendPath(requestPath string) bool {
	switch requestPath {
	case "/admin", "/api", "/status", "/healthz", "/readyz", "/metrics", "/meta":
		return true
	}
	for _, prefix := range []string{"/admin/", "/api/"} {
		if strings.HasPrefix(requestPath, prefix) {
			return true
		}
	}
	return false
}

func writeConsoleError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}
