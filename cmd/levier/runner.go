// Levier — host runner entry point.
//
// Copyright 2026 The Levier Authors.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/fluffyTighnari/levier/internal/runner"
)

func runRunner(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "service") {
		return runRunnerService(args[1:], stdout, stderr)
	}
	if len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "approve") {
		return runRunnerApprove(args[1:], stdout, stderr)
	}
	if len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "revoke") {
		return runRunnerRevoke(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("runner", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", defaultRunnerConfigValue(), "runner YAML path")
	server := flags.String("server", "", "Levier control-plane URL (overrides runner.yaml)")
	token := flags.String("token", "", "runner token (overrides runner.yaml)")
	tokenFile := flags.String("token-file", "", "file containing the runner token")
	runnerID := flags.String("id", "", "runner id (overrides runner.yaml)")
	interval := flags.Duration("interval", 0, "heartbeat interval (overrides runner.yaml)")
	serviceName := flags.String("service-name", "", "internal: OS service name")
	logFile := flags.String("log-file", "", "write runner diagnostics to this file")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}

	cfg, err := runner.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "runner: %v\n", err)
		fmt.Fprintf(stderr, "create %s with approved specs first\n", *configPath)
		return 2
	}
	if value := strings.TrimSpace(*server); value != "" {
		cfg.Server = value
	}
	if value := strings.TrimSpace(*runnerID); value != "" {
		cfg.RunnerID = value
	}
	if *interval > 0 {
		cfg.Interval = runner.Duration(*interval)
	}
	if value := strings.TrimSpace(*token); value != "" {
		cfg.Token = value
	}
	if value := strings.TrimSpace(*tokenFile); value != "" {
		data, err := os.ReadFile(value)
		if err != nil {
			fmt.Fprintf(stderr, "runner: read token file: %v\n", err)
			return 2
		}
		cfg.Token = strings.TrimSpace(string(data))
		if cfg.Token == "" {
			fmt.Fprintf(stderr, "runner: token file %s is empty\n", value)
			return 2
		}
	}
	if strings.TrimSpace(cfg.Token) == "" {
		fmt.Fprintln(stderr, "runner: token is required (use --token-file, --token, or runner.yaml)")
		return 2
	}

	loggerWriter := stderr
	var logHandle *os.File
	if value := strings.TrimSpace(*logFile); value != "" {
		file, err := os.OpenFile(value, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprintf(stderr, "runner: open log file: %v\n", err)
			return 2
		}
		logHandle = file
		defer logHandle.Close()
		loggerWriter = file
	}
	logger := slog.New(slog.NewTextHandler(loggerWriter, &slog.HandlerOptions{Level: slog.LevelInfo}))
	hostRunner, err := runner.NewRunner(cfg, logger)
	if err != nil {
		fmt.Fprintf(stderr, "runner: %v\n", err)
		return 2
	}
	if handled, err := runner.RunAsService(*serviceName, func(ctx context.Context) error {
		return hostRunner.Run(ctx)
	}); handled {
		if err != nil {
			fmt.Fprintf(stderr, "runner: service: %v\n", err)
			return 1
		}
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "runner: %s\n", cfg.RunnerID)
	fmt.Fprintf(stdout, "server: %s\n", cfg.Server)
	fmt.Fprintln(stdout, "specs:")
	for _, spec := range cfg.Specs {
		fmt.Fprintf(stdout, "  %s (%s) restart=%s  %s\n", spec.Name, spec.Kind, spec.RestartPolicy(), spec.Cwd)
	}
	fmt.Fprintln(stdout, "approval is local: only these specs can be started or stopped")
	if err := hostRunner.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "runner: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "runner stopped")
	return 0
}

func defaultRunnerConfigValue() string {
	if value := strings.TrimSpace(os.Getenv("LEVIER_RUNNER_CONFIG")); value != "" {
		return value
	}
	return "runner.yaml"
}
