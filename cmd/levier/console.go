// Levier — `levier console` entry point.
//
// Copyright 2026 The Levier Authors.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/fluffyTighnari/levier/internal/console"
)

func runConsole(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("console", flag.ContinueOnError)
	listen := flags.String("listen", console.DefaultListenAddr, "console listen address")
	upstream := flags.String("upstream", defaultServerValue(), "Levier control-plane base URL")
	adminToken := flags.String("admin-token", "", "admin token (prefer --admin-token-file or LEVIER_ADMIN_TOKEN)")
	adminTokenFile := flags.String("admin-token-file", "", "file containing the admin token")
	consoleToken := flags.String("console-token", "", "token sent as X-Console-Token (optional)")
	consoleTokenFile := flags.String("console-token-file", "", "file containing the console token (optional)")
	allowOrigin := flags.String("allow-origin", "", "comma-separated extra origins allowed to send writes")
	staticDir := flags.String("static-dir", "", "serve console assets from this directory (development)")
	timeout := flags.Duration("timeout", 30*time.Second, "upstream response header timeout")
	shutdownTimeout := flags.Duration("shutdown-timeout", 10*time.Second, "graceful shutdown timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}

	upstreamURL, err := parseConsoleUpstream(*upstream)
	if err != nil {
		fmt.Fprintf(stderr, "console: %v\n", err)
		return 2
	}
	adminValue, adminSource, err := resolveConsoleAdminToken(*adminToken, *adminTokenFile)
	if err != nil {
		fmt.Fprintf(stderr, "console: %v\n", err)
		return 2
	}
	consoleValue, consoleSource, err := resolveConsoleToken(*consoleToken, *consoleTokenFile)
	if err != nil {
		fmt.Fprintf(stderr, "console: %v\n", err)
		return 2
	}
	origins, err := parseConsoleOrigins(*allowOrigin)
	if err != nil {
		fmt.Fprintf(stderr, "console: %v\n", err)
		return 2
	}
	if strings.TrimSpace(*listen) == "" {
		fmt.Fprintln(stderr, "console: --listen is required")
		return 2
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = *timeout
	transport.MaxIdleConns = 32
	transport.MaxIdleConnsPerHost = 8

	handler, err := console.NewHandler(console.Config{
		Upstream:       upstreamURL,
		AdminToken:     adminValue,
		ConsoleToken:   consoleValue,
		AllowedOrigins: origins,
		StaticDir:      strings.TrimSpace(*staticDir),
		Transport:      transport,
		Logger:         cliConsoleLogger(stderr),
	})
	if err != nil {
		fmt.Fprintf(stderr, "console: %v\n", err)
		return 2
	}

	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "console: listen %s: %v\n", *listen, err)
		return 1
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	fmt.Fprintf(stdout, "levier console listening on %s\n", consoleDisplayURL(*listen))
	fmt.Fprintf(stdout, "upstream: %s\n", redactedConsoleURL(upstreamURL))
	fmt.Fprintf(stdout, "admin token: loaded from %s (not shown)\n", adminSource)
	if consoleValue == "" {
		fmt.Fprintln(stdout, "console token: disabled (actor trust headers will not be sent)")
	} else {
		fmt.Fprintf(stdout, "console token: configured from %s\n", consoleSource)
	}

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "console: serve: %v\n", err)
			return 1
		}
		return 0
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), *shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(stderr, "console: shutdown: %v\n", err)
		_ = server.Close()
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "console: serve: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "levier console stopped")
	return 0
}

func parseConsoleUpstream(value string) (*url.URL, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, errors.New("--upstream is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid --upstream: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("--upstream must be http or https, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return nil, errors.New("--upstream must include a host")
	}
	return parsed, nil
}

func resolveConsoleAdminToken(flagValue, filePath string) (string, string, error) {
	value, source, err := resolveConsoleSecret(flagValue, filePath, []string{
		"LEVIER_ADMIN_TOKEN",
		"LEVIER_HTTP_ADMIN_TOKEN",
	})
	if err != nil {
		return "", "", err
	}
	if value == "" {
		if profileToken := strings.TrimSpace(loadProfile().AdminToken); profileToken != "" {
			return profileToken, "profile", nil
		}
		return "", "", errors.New("admin token is required: use --admin-token-file, --admin-token, or LEVIER_ADMIN_TOKEN")
	}
	return value, source, nil
}

func resolveConsoleToken(flagValue, filePath string) (string, string, error) {
	value, source, err := resolveConsoleSecret(flagValue, filePath, []string{
		"LEVIER_CONSOLE_TOKEN",
	})
	if err != nil {
		return "", "", err
	}
	return value, source, nil
}

func resolveConsoleSecret(flagValue, filePath string, envs []string) (string, string, error) {
	if value := strings.TrimSpace(flagValue); value != "" {
		return value, "flag", nil
	}
	if strings.TrimSpace(filePath) != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", "", fmt.Errorf("read token file %s: %w", filePath, err)
		}
		value := strings.TrimSpace(string(data))
		if value == "" {
			return "", "", fmt.Errorf("token file %s is empty", filePath)
		}
		return value, "file", nil
	}
	for _, env := range envs {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			return value, env, nil
		}
	}
	return "", "", nil
}

func parseConsoleOrigins(value string) ([]string, error) {
	var origins []string
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parsed, err := url.Parse(item)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf("invalid --allow-origin %q", item)
		}
		origins = append(origins, parsed.Scheme+"://"+parsed.Host)
	}
	return origins, nil
}

func consoleDisplayURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func redactedConsoleURL(value *url.URL) string {
	if value == nil {
		return ""
	}
	copied := *value
	copied.User = nil
	return copied.String()
}

func cliConsoleLogger(stderr io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}
