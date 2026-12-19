package commands

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
)

// runDev starts the App in the current project without asking for credential,
// server, or MCP flags.
func runDev(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dev", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "App file (default: app.py)")
	python := flags.String("python", "", "Python executable")
	server := flags.String("server", "", "Levier HTTP address")
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	mcpRefs := flags.String("mcp-ref", "", "comma-separated MCP refs")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	appFile, err := resolveProjectFile(*file, "app.py", "levier_app.py")
	if err != nil {
		fmt.Fprintln(stderr, "dev:", err)
		fmt.Fprintln(stderr, "create app.py with: from levier import App, tool")
		return 2
	}
	if strings.TrimSpace(*credentialsPath) == "" {
		fmt.Fprintln(stderr, "no App is initialized; run: levier init")
		return 3
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(stderr, "no App is initialized; run: levier init")
		} else {
			fmt.Fprintf(stderr, "dev: %v\n", err)
		}
		return 3
	}
	serverURL := resolveServer(*server, &credentials)
	env := environment()
	env = setEnv(env, "LEVIER_CREDENTIALS", *credentialsPath)
	env = setEnv(env, "LEVIER_APP_CREDENTIALS", *credentialsPath)
	env = setEnv(env, "LEVIER_SERVER", serverBase(serverURL))
	refs := strings.TrimSpace(*mcpRefs)
	if refs == "" {
		refs = defaultMCPRefsValue()
	}
	if refs != "" {
		env = setEnv(env, "LEVIER_APP_MCP_REFS", refs)
	}
	fmt.Fprintf(stdout, "app:     %s\n", appFile)
	fmt.Fprintf(stdout, "server:  %s\n", serverBase(serverURL))
	if err := execPython(*python, appFile, nil, env, stdout, stderr); err != nil {
		return childProcessExitCode("dev", err, stdout, stderr)
	}
	return 0
}

type runtimeLocator struct {
	RuntimeName string `json:"runtime_name,omitempty"`
	Entrypoint  string `json:"entrypoint,omitempty"`
	Server      string `json:"server,omitempty"`
	Python      string `json:"python,omitempty"`
}

func loadRuntimeLocator() runtimeLocator {
	data, err := os.ReadFile(".levier-runtime.json")
	if err != nil {
		return runtimeLocator{}
	}
	var locator runtimeLocator
	if json.Unmarshal(data, &locator) != nil {
		return runtimeLocator{}
	}
	return locator
}

func defaultRuntimeName(explicit string) string {
	name := resolveRuntimeName(explicit)
	if name == "" {
		workingDir, err := os.Getwd()
		if err == nil {
			name = safeAppName(filepath.Base(workingDir))
		}
	}
	if name == "" || name == "app" {
		name = "local"
	}
	return name
}

func registerRuntimeIdentity(ctx context.Context, name string) (bool, error) {
	server := defaultServerValue()
	admin, tokenErr := resolveAdminToken(server)
	if tokenErr != nil {
		return false, tokenErr
	}
	if admin == "" {
		return false, nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client := newAPIClient(server, admin, 5*time.Second)
	return true, client.registerRuntime(requestCtx, name)
}

// runRuntimeStart starts a runtime file with profile-derived identity and
// connectivity. Runtime token and YAML are optional in the golden path.
func runRuntimeStart(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runtime start", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "runtime file (default: runtime.py)")
	name := flags.String("name", "", "runtime routing name (default: locator or current directory)")
	token := flags.String("token", "", "runtime credential (or profile / LEVIER_RUNTIME_TOKEN)")
	runtimeTokenAlias := flags.String("runtime-token", "", "alias for --token")
	tokenFile := flags.String("token-file", "", "file containing the runtime credential")
	runtimeTokenFileAlias := flags.String("runtime-token-file", "", "alias for --token-file")
	address := flags.String("grpc", defaultMiddlewareAddressValue(), "Levier gRPC address")
	python := flags.String("python", "", "Python executable")
	config := flags.String("config", "", "optional runtime YAML")
	logLevel := flags.String("log-level", "", "log level")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "runtime start: unexpected argument: %s\n\n", flags.Arg(0))
		return 2
	}
	configExplicit := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			configExplicit = true
		}
	})
	runtimeConfigPath := strings.TrimSpace(*config)
	if !configExplicit && runtimeConfigPath == "" {
		runtimeConfigPath = strings.TrimSpace(envValue("LEVIER_RUNTIME_CONFIG"))
	}
	if runtimeConfigPath != "" {
		if configErr := validateRuntimeConfigFile(runtimeConfigPath); configErr != nil {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, configErr)
		}
	}
	locator := loadRuntimeLocator()
	if strings.TrimSpace(*file) == "" && strings.TrimSpace(locator.Entrypoint) != "" {
		*file = locator.Entrypoint
	}
	runtimeFile, err := resolveProjectFile(*file, "runtime.py", "levier_runtime.py", "my_runtime.py")
	if err != nil {
		fmt.Fprintln(stderr, "runtime start:", err)
		fmt.Fprintln(stderr, "create runtime.py with: levier runtime init")
		return 2
	}
	if *name == "" {
		*name = locator.RuntimeName
	}
	*name = defaultRuntimeName(*name)
	if *python == "" {
		*python = locator.Python
	}
	explicitToken := strings.TrimSpace(*token)
	if explicitToken == "" {
		explicitToken = strings.TrimSpace(*runtimeTokenAlias)
	}
	explicitTokenFile := strings.TrimSpace(*tokenFile)
	if explicitTokenFile == "" {
		explicitTokenFile = strings.TrimSpace(*runtimeTokenFileAlias)
	}
	resolvedToken, tokenErr := resolveRuntimeToken(explicitToken, explicitTokenFile, *config, configExplicit, *address)
	if tokenErr != nil {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, tokenErr)
	}
	*token = resolvedToken
	env := environment()
	env = setEnv(env, "LEVIER_RUNTIME_NAME", *name)
	env = setEnv(env, "LEVIER_RUNTIME_TOKEN", *token)
	env = setEnv(env, "LEVIER_MIDDLEWARE_ADDRESS", *address)
	if value := strings.TrimSpace(loadProfile().MCPSocket); value != "" &&
		strings.TrimSpace(envValue("LEVIER_MCP_RUNTIME_SOCKET")) == "" {
		env = setEnv(env, "LEVIER_MCP_RUNTIME_SOCKET", value)
	}
	if *config != "" {
		env = setEnv(env, "LEVIER_RUNTIME_CONFIG", *config)
	}
	if *logLevel != "" {
		env = setEnv(env, "LEVIER_RUNTIME_LOG_LEVEL", *logLevel)
	}
	fmt.Fprintf(stdout, "runtime: %s\n", *name)
	fmt.Fprintf(stdout, "file:    %s\n", runtimeFile)
	fmt.Fprintf(stdout, "server:  %s\n", *address)
	if err := execPython(*python, runtimeFile, nil, env, stdout, stderr); err != nil {
		return childProcessExitCode("runtime start", err, stdout, stderr)
	}
	return 0
}

func validateRuntimeConfigFile(configPath string) *clierr.Error {
	path := expandUserPath(strings.TrimSpace(configPath))
	data, err := os.ReadFile(path)
	if err != nil {
		return clierr.New(clierr.ConfigError, fmt.Sprintf("read runtime config %s: %v", path, err)).
			WithFix("check --config path")
	}
	var parsed any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return clierr.New(clierr.ConfigError, fmt.Sprintf("parse runtime config %s: %v", path, err)).
			WithFix("fix the runtime YAML syntax")
	}
	return nil
}

// resolveRuntimeToken implements CLI-RES-024:
// explicit flag/token-file -> env -> explicit runtime YAML -> bound profile token -> error 3.
func resolveRuntimeToken(explicitToken, explicitTokenFile, configPath string, configExplicit bool, address string) (string, error) {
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
	if value := strings.TrimSpace(envValue("LEVIER_RUNTIME_TOKEN")); value != "" {
		return value, nil
	}
	if filePath := strings.TrimSpace(envValue("LEVIER_RUNTIME_TOKEN_FILE")); filePath != "" {
		value, err := readTokenFile(filePath)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check LEVIER_RUNTIME_TOKEN_FILE path and permissions (0600 on POSIX)")
		}
		return value, nil
	}
	if configExplicit && strings.TrimSpace(configPath) != "" {
		path := expandUserPath(strings.TrimSpace(configPath))
		data, err := os.ReadFile(path)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, fmt.Sprintf("read runtime config %s: %v", path, err)).
				WithFix("check --config path")
		}
		var runtimeConfig struct {
			Middleware struct {
				AuthToken     string `yaml:"auth_token"`
				AuthTokenFile string `yaml:"auth_token_file"`
			} `yaml:"middleware"`
		}
		if err := yaml.Unmarshal(data, &runtimeConfig); err != nil {
			return "", clierr.New(clierr.ConfigError, fmt.Sprintf("parse runtime config %s: %v", path, err)).
				WithFix("fix the runtime YAML syntax")
		}
		if value := strings.TrimSpace(runtimeConfig.Middleware.AuthToken); value != "" {
			return value, nil
		}
		if filePath := strings.TrimSpace(runtimeConfig.Middleware.AuthTokenFile); filePath != "" {
			filePath = expandUserPath(filePath)
			if !filepath.IsAbs(filePath) {
				filePath = filepath.Join(filepath.Dir(path), filePath)
			}
			value, err := readTokenFile(filePath)
			if err != nil {
				return "", clierr.New(clierr.ConfigError, err.Error()).
					WithFix("check middleware.auth_token_file in the runtime YAML")
			}
			return value, nil
		}
	}
	profile := loadProfile()
	if token := strings.TrimSpace(profile.RuntimeToken); token != "" && runtimeTokenMatchesAddress(profile, address) {
		return token, nil
	}
	return "", clierr.New(clierr.AuthRequired, "runtime credential is required").
		WithFix("run `levier up`, pass --token/--token-file, or set LEVIER_RUNTIME_TOKEN")
}

func runtimeTokenMatchesAddress(profile cliProfile, address string) bool {
	target := strings.TrimSpace(address)
	if target == "" {
		return false
	}
	bound := strings.TrimSpace(profile.MiddlewareAddress)
	if bound == "" {
		server := strings.TrimSpace(profile.Server)
		if server == "" {
			return false
		}
		if !strings.Contains(server, "://") {
			server = "http://" + server
		}
		if parsed, err := url.Parse(server); err == nil && parsed.Hostname() != "" {
			bound = net.JoinHostPort(parsed.Hostname(), "3522")
		}
	}
	if bound == "" {
		return false
	}
	return sameGRPCEndpoint(target, bound)
}

func sameGRPCEndpoint(left, right string) bool {
	normalize := func(value string) (string, bool) {
		value = strings.TrimSpace(value)
		if parsed, err := url.Parse(value); err == nil && parsed.Host != "" {
			value = parsed.Host
		}
		host, port, err := net.SplitHostPort(value)
		if err != nil {
			return "", false
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		if isLoopbackHost(host) {
			host = "loopback"
		}
		return net.JoinHostPort(host, port), true
	}
	leftNorm, leftOK := normalize(left)
	rightNorm, rightOK := normalize(right)
	if !leftOK || !rightOK {
		return strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
	}
	return leftNorm == rightNorm
}

func childProcessExitCode(label string, err error, stdout, stderr io.Writer) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		status := exitErr.ExitCode()
		message := fmt.Sprintf("%s process exited with status %d", label, status)
		cliErr := clierr.New(clierr.ChildProcessFailed, message).WithDetail("exit_code", status)
		if status < 0 {
			message = fmt.Sprintf("%s process was terminated by a signal", label)
			cliErr = clierr.New(clierr.ChildProcessFailed, message)
			if exitErr.ProcessState != nil {
				cliErr.WithDetail("exit_code", status).WithDetail("signal", exitErr.ProcessState.String())
			}
		}
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, cliErr)
	}
	return render.Failure(render.Streams{Out: stdout, Err: stderr}, false,
		clierr.New(clierr.ExecutionFailed, fmt.Sprintf("%s: %v", label, err)).
			WithFix("verify the interpreter (--python) and entry file"))
}

func runRuntimeInit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("runtime init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "runtime.py", "runtime file to create")
	name := flags.String("name", "", "runtime routing name (default: current directory)")
	template := flags.String("template", runtimeproject.TemplateEcho, "runtime template: echo or session-chat")
	force := flags.Bool("force", false, "overwrite an existing file")
	yes := flags.Bool("yes", false, "confirm overwriting an existing runtime file")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "runtime init: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	entrypoint, err := runtimeproject.PythonFor(*template)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *force {
		if ok, code := requireConfirmation(*yes, false, fmt.Sprintf("Overwrite %s?", *file), stdout, stderr); !ok {
			return code
		}
	}
	if _, err := os.Stat(*file); err == nil && !*force {
		fmt.Fprintf(stderr, "runtime file already exists: %s\n", *file)
		return 2
	}
	runtimeName := defaultRuntimeName(*name)
	if err := os.WriteFile(*file, []byte(entrypoint), 0o644); err != nil {
		fmt.Fprintf(stderr, "write %s: %v\n", *file, err)
		return 1
	}
	fmt.Fprintf(stdout, "created %s\n", *file)
	guidePath := filepath.Join(filepath.Dir(*file), runtimeproject.GuideFilename)
	created, err := writeGuideIfMissing(guidePath, runtimeproject.GuideFor(filepath.Base(*file)))
	if err != nil {
		fmt.Fprintf(stderr, "write %s: %v\n", guidePath, err)
		return 1
	}
	if created {
		fmt.Fprintf(stdout, "created %s\n", guidePath)
	} else {
		fmt.Fprintf(stdout, "%s already exists; left unchanged\n", guidePath)
	}
	if strings.EqualFold(strings.TrimSpace(*template), runtimeproject.TemplateSessionChat) {
		configPath := filepath.Join(filepath.Dir(*file), "runtime.yaml")
		if _, err := os.Stat(configPath); os.IsNotExist(err) {
			starter := fmt.Sprintf(`middleware:
  address: "127.0.0.1:3522"
  # `+"`levier runtime start`"+` injects LEVIER_RUNTIME_TOKEN; for direct python
  # execution set auth_token or auth_token_file here.
runtime:
  name: %q
  instance_id: %s-local
  type: longterm
  max_concurrent_runs: 4
  session:
    store: file
    path: sessions
logging:
  level: info
`, runtimeName, runtimeName)
			if err := os.WriteFile(configPath, []byte(starter), 0o644); err != nil {
				fmt.Fprintf(stderr, "write %s: %v\n", configPath, err)
				return 1
			}
			fmt.Fprintf(stdout, "created %s\n", configPath)
		} else if err != nil {
			fmt.Fprintf(stderr, "stat %s: %v\n", configPath, err)
			return 1
		} else {
			fmt.Fprintf(stdout, "%s already exists; left unchanged\n", configPath)
		}
	}
	locatorPath := filepath.Join(filepath.Dir(*file), ".levier-runtime.json")
	if _, err := os.Stat(locatorPath); os.IsNotExist(err) {
		locator := map[string]any{
			"runtime_name": runtimeName,
			"entrypoint":   filepath.ToSlash(filepath.Base(*file)),
			"server":       serverBase(defaultServerValue()),
			"created_at":   time.Now().UTC().Format(time.RFC3339),
		}
		encoded, err := json.MarshalIndent(locator, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "encode %s: %v\n", locatorPath, err)
			return 1
		}
		if err := os.WriteFile(locatorPath, append(encoded, '\n'), 0o644); err != nil {
			fmt.Fprintf(stderr, "write %s: %v\n", locatorPath, err)
			return 1
		}
		fmt.Fprintf(stdout, "created %s\n", locatorPath)
	} else if err != nil {
		fmt.Fprintf(stderr, "stat %s: %v\n", locatorPath, err)
		return 1
	}
	registered, err := registerRuntimeIdentity(context.Background(), runtimeName)
	if err != nil {
		fmt.Fprintf(stderr, "warning: runtime created locally, but identity could not be registered: %v\n", err)
	} else if registered {
		fmt.Fprintf(stdout, "registered runtime: %s\n", runtimeName)
	} else {
		fmt.Fprintln(stdout, "runtime identity not registered (admin token unavailable)")
	}
	fmt.Fprintln(stdout, "start it with: levier runtime start")
	return 0
}

func resolveProjectFile(explicit string, candidates ...string) (string, error) {
	if value := strings.TrimSpace(explicit); value != "" {
		if _, err := os.Stat(value); err != nil {
			return "", fmt.Errorf("file not found: %s", value)
		}
		return value, nil
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			absolute, err := filepath.Abs(candidate)
			if err == nil {
				return absolute, nil
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no %s found in %s", strings.Join(candidates, " / "), filepath.Dir(candidates[0]))
}

func execPython(explicit, file string, args []string, env []string, stdout, stderr io.Writer) error {
	command, err := launchPython(explicit, file, args, env, stdout, stderr, stdinReader())
	if err != nil {
		return err
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	for {
		select {
		case waitErr := <-done:
			return waitErr
		case sig := <-signals:
			if command.Process != nil {
				_ = command.Process.Signal(sig)
			}
		}
	}
}

func launchPython(explicit, file string, args []string, env []string, stdout, stderr io.Writer, stdin io.Reader) (*exec.Cmd, error) {
	python := strings.TrimSpace(explicit)
	if python == "" {
		python = strings.TrimSpace(envValue("LEVIER_PYTHON"))
	}
	if python == "" {
		for _, candidate := range []string{"python", "python3"} {
			if path, err := exec.LookPath(candidate); err == nil {
				python = path
				break
			}
		}
	}
	if python == "" {
		return nil, fmt.Errorf("Python was not found; install Python or pass --python")
	}
	commandArgs := append([]string{file}, args...)
	command := exec.Command(python, commandArgs...)
	command.Env = env
	command.Stdout = stdout
	command.Stderr = stderr
	command.Stdin = stdin
	if err := command.Start(); err != nil {
		return nil, err
	}
	return command, nil
}

type appProcess struct {
	command *exec.Cmd
	done    chan error
}

func startAppProcess(file, python, server, credentials, refs string, stdout, stderr io.Writer) (*appProcess, error) {
	env := environment()
	env = setEnv(env, "LEVIER_CREDENTIALS", credentials)
	env = setEnv(env, "LEVIER_APP_CREDENTIALS", credentials)
	env = setEnv(env, "LEVIER_SERVER", serverBase(server))
	if strings.TrimSpace(refs) != "" {
		env = setEnv(env, "LEVIER_APP_MCP_REFS", refs)
	}
	command, err := launchPython(python, file, nil, env, stdout, stderr, nil)
	if err != nil {
		return nil, err
	}
	process := &appProcess{command: command, done: make(chan error, 1)}
	go func() { process.done <- command.Wait() }()
	return process, nil
}

func (p *appProcess) stop() {
	if p == nil || p.command == nil || p.command.Process == nil {
		return
	}
	_ = p.command.Process.Kill()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
}

func appConnections(server string) (int, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	code, body, err := httpGet(context.Background(), client, serverBase(server)+"/status", "")
	if err != nil {
		return 0, err
	}
	if code != http.StatusOK {
		return 0, fmt.Errorf("status returned %d", code)
	}
	var snapshot struct {
		Apps struct {
			WebSocketConnections int `json:"websocket_connections"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return 0, err
	}
	return snapshot.Apps.WebSocketConnections, nil
}

func waitForAppConnection(server string, baseline int, process *appProcess, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case err := <-process.done:
			process.done <- err // keep the result for stop()
			if err == nil {
				return fmt.Errorf("App process exited before connecting")
			}
			return fmt.Errorf("App process exited before connecting: %w", err)
		default:
		}
		count, err := appConnections(server)
		if err == nil && count > baseline {
			return nil
		}
		if err != nil && time.Until(deadline) < timeout-2*time.Second {
			// Older control planes may not expose /status; give the SDK a
			// short grace period rather than blocking the run forever.
			time.Sleep(time.Second)
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("App did not connect within %s", timeout)
}

func appWaitError(err error) *clierr.Error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		status := exitErr.ExitCode()
		if status < 0 {
			result := clierr.New(clierr.ChildProcessFailed, "App process was terminated by a signal before connecting").
				WithDetail("exit_code", status)
			if exitErr.ProcessState != nil {
				result.WithDetail("signal", exitErr.ProcessState.String())
			}
			return result
		}
		return clierr.New(clierr.ChildProcessFailed, fmt.Sprintf("App process exited with status %d before connecting", status)).
			WithDetail("exit_code", status).
			WithFix("check the App stderr output and app.py")
	}
	return clierr.New(clierr.OperationTimeout, fmt.Sprintf("wait for App: %v", err)).
		WithFix("start the App with levier dev and retry")
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	for index, item := range env {
		if strings.HasPrefix(item, prefix) {
			env[index] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func hostOnly(address string) string {
	if strings.HasPrefix(address, "[") {
		if end := strings.Index(address, "]"); end > 0 {
			return address[1:end]
		}
	}
	if index := strings.LastIndex(address, ":"); index > 0 {
		return address[:index]
	}
	return address
}
