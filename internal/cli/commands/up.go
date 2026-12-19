package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/runner"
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
	dryRun := flags.Bool("dry-run", false, "print the docker compose commands")
	waitTimeout := flags.Duration("timeout", 3*time.Minute, "readiness timeout")
	envFileFlag := flags.String("env-file", "", "environment file (default: .env next to the compose file)")
	mode := flags.String("mode", "containers", "runtime mode: containers or host")
	runnerConfig := flags.String("runner-config", defaultRunnerConfigValue(), "host runner YAML (for --mode host)")
	noOpen := flags.Bool("no-open", false, "do not open the console in a browser")
	allowWeak := flags.Bool("allow-weak-secrets", false, "allow development placeholder tokens")
	runnerToken := flags.String("token", "", "runner token for --mode host (or LEVIER_RUNNER_TOKEN)")
	runnerTokenFile := flags.String("token-file", "", "file containing the runner token for --mode host")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(false, stdout, stderr, "up", "unexpected argument: "+flags.Arg(0), "")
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
	runnerTokenValue := ""
	if *mode == "host" {
		configPath := hostRunnerConfigPath(target.projectDir, *runnerConfig)
		if _, tokenErr := resolveRunnerTokenForHost(
			strings.TrimSpace(*runnerToken), strings.TrimSpace(*runnerTokenFile), configPath, "", true); tokenErr != nil {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, tokenErr)
		}
	}

	if *dryRun {
		if buildMode == "always" {
			fmt.Fprintln(stdout, formatCommand(composePlanWithArgs(target, append([]string{"build"}, buildServices...)...)))
		}
		fmt.Fprintln(stdout, formatCommand(composePlanWithArgs(target, append([]string{"up", "--detach"}, services...)...)))
		if withAgent {
			fmt.Fprintf(stdout, "# after readiness: initialize %s credentials at %s\n", demoAppName(), demoCredentialsPath(target.projectDir))
			fmt.Fprintln(stdout, formatCommand(composePlanWithArgs(target, "up", "--detach", "agent")))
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
	if *mode == "host" {
		configPath := hostRunnerConfigPath(target.projectDir, *runnerConfig)
		token, tokenErr := resolveRunnerTokenForHost(
			strings.TrimSpace(*runnerToken), strings.TrimSpace(*runnerTokenFile), configPath, envFile, false)
		if tokenErr != nil {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, tokenErr)
		}
		runnerTokenValue = token
	}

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
			return 1
		}
		if code := runCompose(buildCommand, target, false, stdout, stderr); code != 0 {
			return code
		}
	}

	upCommand, err := composeWithArgs(target, append([]string{"up", "--detach"}, services...)...)
	if err != nil {
		fmt.Fprintln(stderr, "up:", err)
		return 1
	}
	if code := runCompose(upCommand, target, false, stdout, stderr); code != 0 {
		return code
	}

	fmt.Fprintf(stdout, "waiting for %s ...\n", serverURL)
	if err := waitForReady("control plane", serverURL, *waitTimeout); err != nil {
		printUpFailureHints(stderr)
		return failWith(false, stdout, stderr,
			clierr.New(clierr.OperationTimeout, fmt.Sprintf("up readiness timed out: %v", err)).
				WithFix("increase --timeout or check docker compose logs"))
	}
	fmt.Fprintf(stdout, "waiting for %s ...\n", consoleURL)
	if err := waitForReady("console", consoleURL, *waitTimeout); err != nil {
		printUpFailureHints(stderr)
		return failWith(false, stdout, stderr,
			clierr.New(clierr.OperationTimeout, fmt.Sprintf("up readiness timed out: %v", err)).
				WithFix("increase --timeout or check docker compose logs"))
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
			return 1
		}
		if code := runCompose(agentCommand, target, false, stdout, stderr); code != 0 {
			return code
		}
		fmt.Fprintln(stdout, "agent started")
	}

	if *mode == "host" {
		configPath := hostRunnerConfigPath(target.projectDir, *runnerConfig)
		if err := startHostRunner(target.projectDir, configPath, serverURL, runnerTokenValue, stdout, stderr); err != nil {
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
	previous := profile
	profile.Server = serverURL
	profile.StackFile = target.file
	profile.MiddlewareAddress = middlewareAddressFor(serverURL)
	profile = reconcileProfileTokens(previous, profile, false, false)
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

// resolveRunnerTokenForHost implements CLI-RES-025 for `up --mode host`:
// explicit flag/token-file -> env -> runner.yaml token/token_file -> env-file
// token -> config-dir runner.token -> missing exit 3.
func resolveRunnerTokenForHost(explicitToken, explicitTokenFile, configPath, stackEnvFile string, preflightOnly bool) (string, *clierr.Error) {
	if explicitToken != "" && explicitTokenFile != "" {
		return "", clierr.New(clierr.InvalidArgument, "--token and --token-file are mutually exclusive").
			WithFix("pass either --token or --token-file")
	}
	if explicitToken != "" {
		return explicitToken, nil
	}
	if explicitTokenFile != "" {
		value, err := readTokenFile(explicitTokenFile)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check --token-file path and permissions (0600 on POSIX)")
		}
		return value, nil
	}
	if value := strings.TrimSpace(envValue("LEVIER_RUNNER_TOKEN")); value != "" {
		return value, nil
	}
	if filePath := strings.TrimSpace(envValue("LEVIER_RUNNER_TOKEN_FILE")); filePath != "" {
		value, err := readTokenFile(filePath)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check LEVIER_RUNNER_TOKEN_FILE path and permissions")
		}
		return value, nil
	}
	if info, err := os.Stat(configPath); err == nil && !info.IsDir() {
		cfg, err := runner.LoadConfig(configPath)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, fmt.Sprintf("runner config: %v", err)).
				WithFix("fix --runner-config or create runner.yaml")
		}
		if value := strings.TrimSpace(cfg.Token); value != "" {
			return value, nil
		}
		if strings.TrimSpace(cfg.TokenFile) != "" {
			value, err := readTokenFile(cfg.TokenFile)
			if err != nil {
				return "", clierr.New(clierr.ConfigError, err.Error()).
					WithFix("check runner.yaml token_file and permissions (0600 on POSIX)")
			}
			return value, nil
		}
	}
	configDir := filepath.Dir(configPath)
	if value := dotEnvValue(filepath.Join(configDir, ".env"), "LEVIER_RUNNER_TOKEN"); value != "" {
		return value, nil
	}
	runnerTokenPath := filepath.Join(configDir, "runner.token")
	if info, err := os.Stat(runnerTokenPath); err == nil && !info.IsDir() {
		value, err := readTokenFile(runnerTokenPath)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check runner.token permissions (0600 on POSIX)")
		}
		return value, nil
	}
	if stackEnvFile != "" {
		if value := localStackTokenFromFile(stackEnvFile, "LEVIER_RUNNER_TOKEN"); value != "" {
			return value, nil
		}
	}
	if preflightOnly {
		return "", nil
	}
	return "", clierr.New(clierr.AuthRequired, "runner token is required for --mode host").
		WithFix("pass --token/--token-file, set LEVIER_RUNNER_TOKEN, or configure runner.yaml")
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
	yes := flags.Bool("yes", false, "confirm freeing resources")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "down: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	dryRunSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "dry-run" {
			dryRunSet = true
		}
	})
	if err := render.ValidateDryRunYes(dryRunSet, *dryRun, *yes); err != nil {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, err)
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
	if *volumes && !*dryRun {
		if ok, code := requireConfirmation(*yes, false, "Remove named volumes? This deletes local data.", stdout, stderr); !ok {
			return code
		}
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 1
	}
	if err := stopHostRunner(target.projectDir, *dryRun, stdout); err != nil {
		fmt.Fprintln(stderr, "down:", err)
		return 1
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
	tail := flags.Int("tail", 0, "number of lines to show from the end of the logs")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	flagArgs, services := splitArgs(normalizeLogArgs(args), map[string]bool{"file": true, "env-file": true, "tail": true})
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
		return 1
	}
	compose = append(compose, "logs")
	if *tail > 0 {
		compose = append(compose, fmt.Sprintf("--tail=%d", *tail))
	}
	if *follow {
		compose = append(compose, "--follow")
	}
	compose = append(compose, services...)
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func normalizeLogArgs(args []string) []string {
	normalized := make([]string, len(args))
	for index, arg := range args {
		switch {
		case arg == "-f" || arg == "--f":
			normalized[index] = "--follow"
		case strings.HasPrefix(arg, "-f=") || strings.HasPrefix(arg, "--f="):
			normalized[index] = "--follow=" + arg[strings.IndexByte(arg, '=')+1:]
		default:
			normalized[index] = arg
		}
	}
	return normalized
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
		return 1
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
