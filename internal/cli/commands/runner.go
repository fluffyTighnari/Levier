// Levier — host runner entry point.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/fluffyTighnari/levier/internal/runner"
)

func runRunner(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && len(args) == 1 && strings.EqualFold(strings.TrimSpace(args[0]), "help") {
		args = []string{"--help"}
	}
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
	*configPath = expandUserPath(*configPath)
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "runner: unexpected argument: %s\n\n", flags.Arg(0))
		return 2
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
	explicitToken := strings.TrimSpace(*token)
	explicitTokenFile := strings.TrimSpace(*tokenFile)
	if explicitToken != "" && explicitTokenFile != "" {
		fmt.Fprintln(stderr, "runner: --token and --token-file are mutually exclusive")
		return 2
	}
	switch {
	case explicitToken != "":
		cfg.Token = explicitToken
		cfg.TokenFile = ""
	case explicitTokenFile != "":
		read, err := readTokenFile(explicitTokenFile)
		if err != nil {
			fmt.Fprintf(stderr, "runner: %v\n", err)
			return 2
		}
		cfg.Token = read
		cfg.TokenFile = ""
	default:
		// CLI-RES-025: environment overrides runner.yaml token/token_file.
		if value := strings.TrimSpace(envValue("LEVIER_RUNNER_TOKEN")); value != "" {
			cfg.Token = value
			cfg.TokenFile = ""
		} else if filePath := strings.TrimSpace(envValue("LEVIER_RUNNER_TOKEN_FILE")); filePath != "" {
			read, err := readTokenFile(filePath)
			if err != nil {
				fmt.Fprintf(stderr, "runner: %v\n", err)
				return 2
			}
			cfg.Token = read
			cfg.TokenFile = ""
		}
	}
	if strings.TrimSpace(cfg.Token) == "" && strings.TrimSpace(cfg.TokenFile) == "" {
		configDir := filepath.Dir(*configPath)
		if absolute, err := filepath.Abs(*configPath); err == nil {
			configDir = filepath.Dir(absolute)
		}
		if value := dotEnvValue(filepath.Join(configDir, ".env"), "LEVIER_RUNNER_TOKEN"); value != "" {
			cfg.Token = value
		} else if _, err := os.Stat(filepath.Join(configDir, "runner.token")); err == nil {
			read, readErr := readTokenFile(filepath.Join(configDir, "runner.token"))
			if readErr != nil {
				fmt.Fprintf(stderr, "runner: %v\n", readErr)
				return 2
			}
			cfg.Token = read
		}
	}
	if err := cfg.ResolveToken(); err != nil {
		fmt.Fprintf(stderr, "runner: %v\n", err)
		return 2
	}
	if strings.TrimSpace(cfg.Token) == "" {
		fmt.Fprintln(stderr, "runner: token is required: pass --token/--token-file, set LEVIER_RUNNER_TOKEN, or add token/token_file to runner.yaml")
		return 3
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
	if value := strings.TrimSpace(envValue("LEVIER_RUNNER_CONFIG")); value != "" {
		return value
	}
	return "runner.yaml"
}

func dotEnvValue(path, key string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "export ")
		if strings.HasPrefix(line, key+"=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, key+"="))
			value = strings.Trim(value, `"'`)
			return value
		}
	}
	return ""
}
