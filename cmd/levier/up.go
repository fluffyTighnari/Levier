package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func runUp(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("up", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	server := flags.String("server", defaultUpServerValue(), "Levier HTTP address")
	profiles := flags.String("profile", "", "comma-separated compose profiles")
	build := flags.Bool("build", false, "build images before starting")
	noBuild := flags.Bool("no-build", false, "never build images")
	all := flags.Bool("all", false, "also initialize and start the example App")
	demo := flags.Bool("demo", false, "initialize the example App credentials and start the agent")
	wait := flags.Bool("wait", true, "wait until the control plane is ready")
	dryRun := flags.Bool("dry-run", false, "print the docker compose commands")
	waitTimeout := flags.Duration("timeout", 3*time.Minute, "readiness timeout")
	envFileFlag := flags.String("env-file", "", "environment file (default: .env next to the compose file)")
	mode := flags.String("mode", "containers", "runtime mode: containers or host")
	runnerConfig := flags.String("runner-config", defaultRunnerConfigValue(), "host runner YAML (for --mode host)")
	noOpen := flags.Bool("no-open", false, "do not open the console in a browser")
	allowWeak := flags.Bool("allow-weak-secrets", false, "allow development placeholder tokens")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if *build && *noBuild {
		fmt.Fprintln(stderr, "up: --build and --no-build cannot be used together")
		return 2
	}
	*mode = strings.ToLower(strings.TrimSpace(*mode))
	if *mode != "containers" && *mode != "host" {
		fmt.Fprintln(stderr, "up: --mode must be containers or host")
		return 2
	}
	buildMode := "auto"
	if *build {
		buildMode = "always"
	} else if *noBuild {
		buildMode = "never"
	}

	target, err := resolveStackTarget(*file, "", "")
	if err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 2
	}
	target.profiles = *profiles
	envFile, err := resolveStackEnvFile(target.projectDir, *envFileFlag)
	if err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 2
	}
	target.envFile = envFile

	withAgent := *all || *demo
	services, buildServices := selectedStackServices(*mode, withAgent)
	serverURL := serverBase(*server)
	consoleURL := consoleURLValue()

	if *dryRun {
		if buildMode == "always" {
			buildCommand, err := composeWithArgs(target, append([]string{"build"}, buildServices...)...)
			if err != nil {
				fmt.Fprintln(stderr, "up:", err)
				return 2
			}
			fmt.Fprintln(stdout, formatCommand(buildCommand))
		}
		upCommand, err := composeWithArgs(target, append([]string{"up", "--detach"}, services...)...)
		if err != nil {
			fmt.Fprintln(stderr, "up:", err)
			return 2
		}
		fmt.Fprintln(stdout, formatCommand(upCommand))
		if withAgent {
			fmt.Fprintf(stdout, "# after readiness: initialize %s credentials at %s\n", demoAppName(), demoCredentialsPath(target.projectDir))
			agentCommand, err := composeWithArgs(target, "up", "--detach", "agent")
			if err != nil {
				fmt.Fprintln(stderr, "up:", err)
				return 2
			}
			fmt.Fprintln(stdout, formatCommand(agentCommand))
		}
		if *mode == "host" {
			fmt.Fprintf(stdout, "# after readiness: start host runner with %s\n", hostRunnerConfigPath(target.projectDir, *runnerConfig))
		}
		return 0
	}

	if err := dockerReady(); err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 1
	}
	if err := checkLocalStackPorts(consoleURL); err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 1
	}
	if err := prepareStackEnv(target.projectDir, envFile, *allowWeak, stackEnvDeps{}, stderr); err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 1
	}
	fmt.Fprintf(stdout, "environment: %s\n", envFile)

	needBuild := false
	switch buildMode {
	case "always":
		needBuild = true
	case "auto":
		needBuild = missingStackImages(requiredStackImages(*mode, withAgent))
	case "never":
		if missingStackImages(requiredStackImages(*mode, withAgent)) {
			fmt.Fprintln(stderr, "up: required images are missing but --no-build was passed")
			return 1
		}
	}
	if needBuild {
		fmt.Fprintln(stdout, "building images ...")
		buildCommand, err := composeWithArgs(target, append([]string{"build"}, buildServices...)...)
		if err != nil {
			fmt.Fprintln(stderr, "up:", err)
			return 2
		}
		if code := runCompose(buildCommand, target, false, stdout, stderr); code != 0 {
			return code
		}
	}

	upCommand, err := composeWithArgs(target, append([]string{"up", "--detach"}, services...)...)
	if err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 2
	}
	if code := runCompose(upCommand, target, false, stdout, stderr); code != 0 {
		return code
	}

	if *wait {
		fmt.Fprintf(stdout, "waiting for %s ...\n", serverURL)
		if err := waitForReady("control plane", serverURL, *waitTimeout); err != nil {
			fmt.Fprintf(stderr, "up: %v\n", err)
			printUpFailureHints(stderr)
			return 1
		}
		fmt.Fprintf(stdout, "waiting for %s ...\n", consoleURL)
		if err := waitForReady("console", consoleURL, *waitTimeout); err != nil {
			fmt.Fprintf(stderr, "up: %v\n", err)
			printUpFailureHints(stderr)
			return 1
		}
	}

	if err := syncUpProfile(target, envFile, serverURL, stderr); err != nil {
		fmt.Fprintf(stderr, "up: save profile: %v\n", err)
		return 1
	}

	if withAgent {
		if err := ensureDemoAgent(target.projectDir, envFile, serverURL, stdout); err != nil {
			fmt.Fprintln(stderr, "up:", err)
			return 1
		}
		agentCommand, err := composeWithArgs(target, "up", "--detach", "agent")
		if err != nil {
			fmt.Fprintln(stderr, "up:", err)
			return 2
		}
		if code := runCompose(agentCommand, target, false, stdout, stderr); code != 0 {
			return code
		}
		fmt.Fprintln(stdout, "agent started")
	}

	if *mode == "host" {
		configPath := hostRunnerConfigPath(target.projectDir, *runnerConfig)
		token := localStackTokenFromFile(envFile, "LEVIER_RUNNER_TOKEN")
		if err := startHostRunner(target.projectDir, configPath, serverURL, token, stdout, stderr); err != nil {
			fmt.Fprintln(stderr, "up:", err)
			return 1
		}
	}

	fmt.Fprintln(stdout, "levier is ready")
	fmt.Fprintf(stdout, "console: %s\n", consoleURL)
	maybeOpenConsole(stdout, consoleURL, *noOpen)
	fmt.Fprintln(stdout, "next:")
	fmt.Fprint(stdout, "  levier model connect --url https://api.deepseek.com --key sk-... --model deepseek-chat\n")
	fmt.Fprintln(stdout, "  levier init")
	return 0
}

func syncUpProfile(target stackTarget, envFile, serverURL string, stderr io.Writer) error {
	profile := loadProfile()
	profile.Server = serverURL
	profile.StackFile = target.file
	profile.MiddlewareAddress = middlewareAddressFor(serverURL)
	if isLoopbackServer(serverURL) {
		if adminToken := localStackTokenFromFile(envFile, "LEVIER_ADMIN_TOKEN"); adminToken != "" {
			profile.AdminToken = adminToken
		}
		if runtimeToken := localStackTokenFromFile(envFile, "LEVIER_RUNTIME_TOKEN"); runtimeToken != "" {
			profile.RuntimeToken = runtimeToken
		}
	}
	const legacyMCPDefault = "tcp://127.0.0.1:9091"
	if isLoopbackServer(serverURL) && (strings.TrimSpace(profile.MCPSocket) == "" || profile.MCPSocket == legacyMCPDefault) {
		profile.MCPSocket = "tcp://127.0.0.1:3523"
	}
	if strings.TrimSpace(profile.RuntimeToken) == "" && isLoopbackServer(serverURL) {
		profile.RuntimeToken = "change-me"
	}
	if _, err := saveProfile(profile); err != nil {
		return err
	}
	project := loadProjectConfig()
	if project.Server != "" || project.AppName != "" {
		project.Server = serverURL
		if err := saveProjectConfig(project); err != nil {
			fmt.Fprintf(stderr, "warning: could not update .levier.json: %v\n", err)
		}
	}
	return nil
}

func localAdminToken(projectDir string) string {
	return localStackToken(projectDir, "LEVIER_ADMIN_TOKEN")
}

func localRuntimeToken(projectDir string) string {
	return localStackToken(projectDir, "LEVIER_RUNTIME_TOKEN")
}

func localStackToken(projectDir, key string) string {
	return localStackTokenFromFile(filepath.Join(projectDir, ".env"), key)
}

func runDown(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("down", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	envFileFlag := flags.String("env-file", "", "environment file (default: .env next to the compose file)")
	volumes := flags.Bool("volumes", false, "remove named volumes")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	target, err := resolveStackTarget(*file, "", "")
	if err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 2
	}
	if err := configureOptionalStackEnvFile(&target, *envFileFlag); err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 2
	}
	if err := stopHostRunner(target.projectDir, *dryRun, stdout); err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 1
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 2
	}
	compose = append(compose, "down", "--remove-orphans")
	if *volumes {
		compose = append(compose, "--volumes")
	}
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func runLogs(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("logs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	envFileFlag := flags.String("env-file", "", "environment file (default: .env next to the compose file)")
	follow := flags.Bool("follow", false, "follow log output")
	followShort := flags.Bool("f", false, "follow log output")
	tail := flags.Int("tail", 0, "number of lines to show from the end of the logs")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	flagArgs, services := splitArgs(args, map[string]bool{"file": true, "env-file": true, "tail": true})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if *tail < 0 {
		fmt.Fprintln(stderr, "logs: --tail must be zero or positive")
		return 2
	}
	target, err := resolveStackTarget(*file, "", "")
	if err != nil {
		fmt.Fprintln(stderr, "logs:", err)
		return 2
	}
	if err := configureOptionalStackEnvFile(&target, *envFileFlag); err != nil {
		fmt.Fprintln(stderr, "logs:", err)
		return 2
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "logs:", err)
		return 2
	}
	compose = append(compose, "logs")
	if *tail > 0 {
		compose = append(compose, fmt.Sprintf("--tail=%d", *tail))
	}
	if *follow || *followShort {
		compose = append(compose, "--follow")
	}
	compose = append(compose, services...)
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func runPS(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("ps", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	envFileFlag := flags.String("env-file", "", "environment file (default: .env next to the compose file)")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	target, err := resolveStackTarget(*file, "", "")
	if err != nil {
		fmt.Fprintln(stderr, "ps:", err)
		return 2
	}
	if err := configureOptionalStackEnvFile(&target, *envFileFlag); err != nil {
		fmt.Fprintln(stderr, "ps:", err)
		return 2
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "ps:", err)
		return 2
	}
	compose = append(compose, "ps")
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func waitForReady(label, serverURL string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		if code, _, err := httpGet(ctx, client, serverURL+"/readyz", ""); err == nil && code == http.StatusOK {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s did not become ready within %s", label, timeout)
		case <-time.After(time.Second):
		}
	}
}

func middlewareAddressFor(server string) string {
	parsed, err := url.Parse(server)
	if err != nil || parsed.Hostname() == "" {
		return "127.0.0.1:3522"
	}
	return net.JoinHostPort(parsed.Hostname(), "3522")
}
