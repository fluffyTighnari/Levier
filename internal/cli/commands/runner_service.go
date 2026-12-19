// Levier — host runner OS service commands.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/fluffyTighnari/levier/internal/runner"
)

func runRunnerService(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printRunnerServiceUsage(stdout)
		return 0
	}
	action := strings.ToLower(strings.TrimSpace(args[0]))
	switch action {
	case "install":
		return runRunnerServiceInstall(args[1:], stdout, stderr)
	case "uninstall":
		return runRunnerServiceUninstall(args[1:], stdout, stderr)
	case "status":
		return runRunnerServiceStatus(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printRunnerServiceUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "runner service: unknown action %q\n", action)
		printRunnerServiceUsage(stderr)
		return 2
	}
}

func runRunnerServiceInstall(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runner service install", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", defaultRunnerConfigValue(), "runner YAML path")
	name := flags.String("name", runner.DefaultServiceName, "service name")
	binary := flags.String("binary", "", "levier binary (defaults to this executable)")
	logFile := flags.String("log-file", "", "runner diagnostics log file")
	userMode := flags.Bool("user", false, "install a per-user systemd service (Linux)")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	*configPath = expandUserPath(*configPath)
	if _, err := runner.LoadConfig(*configPath); err != nil {
		fmt.Fprintf(stderr, "runner service install: %v\n", err)
		return 2
	}
	status, err := runner.InstallService(runner.ServiceOptions{
		Name:       *name,
		ConfigPath: *configPath,
		BinaryPath: *binary,
		LogFile:    *logFile,
		UserMode:   *userMode,
	})
	if err != nil {
		fmt.Fprintf(stderr, "runner service install: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, status.String())
	fmt.Fprintln(stdout, "next:")
	fmt.Fprintf(stdout, "  levier runner service status --name %s\n", *name)
	fmt.Fprintf(stdout, "  levier runner service uninstall --name %s\n", *name)
	return 0
}

func runRunnerServiceUninstall(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runner service uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("name", runner.DefaultServiceName, "service name")
	userMode := flags.Bool("user", false, "remove a per-user systemd service (Linux)")
	yes := flags.Bool("yes", false, "confirm service removal")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "runner service uninstall: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	if ok, code := requireConfirmation(*yes, false, fmt.Sprintf("Uninstall runner service %s?", *name), stdout, stderr); !ok {
		return code
	}
	status, err := runner.UninstallService(runner.ServiceOptions{Name: *name, UserMode: *userMode})
	if err != nil {
		fmt.Fprintf(stderr, "runner service uninstall: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, status.String())
	return 0
}

func runRunnerServiceStatus(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runner service status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("name", runner.DefaultServiceName, "service name")
	userMode := flags.Bool("user", false, "query a per-user systemd service (Linux)")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	status, err := runner.QueryService(runner.ServiceOptions{Name: *name, UserMode: *userMode})
	if err != nil {
		fmt.Fprintf(stderr, "runner service status: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, status.String())
	return 0
}

func printRunnerServiceUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: levier runner service <install|uninstall|status> [flags]")
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "  install    install and start the runner service (root/admin)")
	fmt.Fprintln(out, "  uninstall  stop and remove the runner service")
	fmt.Fprintln(out, "  status     report whether the service is installed and running")
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "common flags:")
	fmt.Fprintln(out, "  --name NAME       service name (default levier-runner)")
	fmt.Fprintln(out, "  --user            per-user systemd service (Linux)")
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "install flags:")
	fmt.Fprintln(out, "  --config PATH     runner.yaml (required)")
	fmt.Fprintln(out, "  --binary PATH     levier binary (default: current executable)")
	fmt.Fprintln(out, "  --log-file PATH   runner diagnostics log file")
}
