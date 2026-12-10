// Levier — console reverse proxy.
//
// Copyright 2026 The Levier Authors.
package console

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

func newProxy(upstream url.URL, cfg Config) *httputil.ReverseProxy {
	transport := cfg.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = upstream.Scheme
			pr.Out.URL.Host = upstream.Host
			pr.Out.URL.Path = joinURLPath(upstream.Path, pr.In.URL.Path)
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			pr.Out.Host = upstream.Host

			// Never let the browser choose the credential or pretend to be
			// the console. Forwarding metadata is rebuilt below.
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Proxy-Authorization")
			pr.Out.Header.Del("Cookie")
			stripConsoleHeaders(pr.Out.Header)
			stripForwardedHeaders(pr.Out.Header)

			pr.Out.Header.Set("Authorization", "Bearer "+cfg.AdminToken)
			if cfg.ConsoleToken != "" {
				pr.Out.Header.Set(ConsoleTokenHeader, cfg.ConsoleToken)
			}
			pr.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			cfg.Logger.Warn("console upstream request failed",
				"method", r.Method,
				"path", r.URL.Path,
				"err", err,
			)
			writeConsoleError(w, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE",
				"control plane is unavailable")
		},
	}
}

func joinURLPath(basePath, requestPath string) string {
	basePath = strings.TrimSuffix(basePath, "/")
	if requestPath == "" {
		requestPath = "/"
	}
	return basePath + requestPath
}

func stripConsoleHeaders(header http.Header) {
	for key := range header {
		if strings.HasPrefix(strings.ToLower(key), "x-console-") {
			header.Del(key)
		}
	}
}

func stripForwardedHeaders(header http.Header) {
	for _, key := range []string{
		"Forwarded",
		"X-Forwarded-For",
		"X-Forwarded-Host",
		"X-Forwarded-Proto",
		"X-Forwarded-Port",
		"X-Real-IP",
	} {
		header.Del(key)
	}
}

// originAllowed implements the CSRF/Origin gate for console writes.
//
// Non-browser clients (curl, scripts) do not send Origin or Referer and are
// allowed. A browser request must name the console's own origin, or an origin
// explicitly configured by the operator. Anything marked cross-site by the
// Fetch Metadata headers is rejected even when the Origin header is absent or
// malformed.
func (h *handler) originAllowed(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		origin = strings.TrimSpace(r.Header.Get("Referer"))
	}
	if origin == "" {
		return true
	}
	if strings.EqualFold(origin, "null") {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if strings.EqualFold(parsed.Host, r.Host) {
		return true
	}
	for _, allowed := range h.allowedOrigins {
		allowedURL, err := url.Parse(allowed)
		if err != nil || allowedURL.Host == "" {
			continue
		}
		if strings.EqualFold(parsed.Scheme, allowedURL.Scheme) &&
			strings.EqualFold(parsed.Host, allowedURL.Host) {
			return true
		}
	}
	return false
}
