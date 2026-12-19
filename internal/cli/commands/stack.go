package commands

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
)

func runStack(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printStackUsage(stdout)
		return 0
	}
	switch args[0] {
	case "up":
		return runStackUp(args[1:], stdout, stderr)
	case "down":
		return runStackDown(args[1:], stdout, stderr)
	case "ps":
		return runStackPS(args[1:], stdout, stderr)
	case "logs":
		return runStackLogs(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printStackUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown stack command: %s\n\n", args[0])
		printStackUsage(stderr)
		return 2
	}
}

func printStackUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier stack up [--file path] [--build] [--profile name]")
	fmt.Fprintln(out, "  levier stack down [--file path] [--volumes]")
	fmt.Fprintln(out, "  levier stack ps [--file path]")
	fmt.Fprintln(out, "  levier stack logs [--file path] [--follow]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "The compose file defaults to --file, LEVIER_STACK_FILE, the path saved by")
	fmt.Fprintln(out, "`levier setup --stack-file`, or docker-compose.yml in the current directory.")
	fmt.Fprintln(out, "Commands run with the compose file's directory as the project directory.")
}

type stackTarget struct {
	file        string
	projectDir  string
	projectName string
	profiles    string
	envFile     string
}

func resolveStackTarget(fileFlag, projectDirFlag, projectName string) (stackTarget, error) {
	file, err := resolveStackFile(fileFlag)
	if err != nil {
		return stackTarget{}, err
	}
	absolute, err := filepath.Abs(file)
	if err != nil {
		return stackTarget{}, err
	}
	projectDir := strings.TrimSpace(projectDirFlag)
	if projectDir != "" {
		projectDir = expandUserPath(projectDir)
	}
	if projectDir == "" {
		projectDir = filepath.Dir(absolute)
	}
	projectDir, err = filepath.Abs(projectDir)
	if err != nil {
		return stackTarget{}, err
	}
	return stackTarget{
		file:        absolute,
		projectDir:  projectDir,
		projectName: strings.TrimSpace(projectName),
	}, nil
}

func resolveStackFile(explicit string) (string, error) {
	candidates := []string{}
	if value := strings.TrimSpace(explicit); value != "" {
		candidates = append(candidates, value)
	} else {
		// A cloned repository in the current directory should win over an old
		// profile path. Installed stacks are the fallback for other directories.
		if value := strings.TrimSpace(envValue("LEVIER_COMPOSE_FILE")); value != "" {
			candidates = append(candidates, value)
		}
		candidates = append(candidates, "docker-compose.yml", "docker-compose.yaml")
		if value := defaultStackFileValue(); value != "" {
			candidates = append(candidates, value)
		}
		if value := installedStackFileValue(); value != "" {
			candidates = append(candidates, value)
		}
	}
	for _, candidate := range candidates {
		candidate = expandUserPath(candidate)
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if strings.TrimSpace(explicit) != "" {
		return "", fmt.Errorf("compose file not found: %s", explicit)
	}
	return "", fmt.Errorf("no compose file found; pass --file or run `levier setup --stack-file <path>`")
}

func runStackUp(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("stack up", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	projectDir := flags.String("project-directory", "", "compose project directory")
	projectName := flags.String("project-name", "", "compose project name")
	profiles := flags.String("profile", "", "comma-separated compose profiles")
	build := flags.Bool("build", false, "build images before starting")
	detach := flags.Bool("detach", true, "run in the background")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "stack up: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	target, err := resolveStackTarget(*file, *projectDir, *projectName)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 2
	}
	target.profiles = *profiles
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 1
	}
	compose = append(compose, "up")
	if *build {
		compose = append(compose, "--build")
	}
	if *detach {
		compose = append(compose, "--detach")
	}
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func runStackDown(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("stack down", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	projectDir := flags.String("project-directory", "", "compose project directory")
	projectName := flags.String("project-name", "", "compose project name")
	volumes := flags.Bool("volumes", false, "remove named volumes")
	removeOrphans := flags.Bool("remove-orphans", true, "remove orphan containers")
	yes := flags.Bool("yes", false, "confirm removing volumes")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "stack down: unexpected argument: %s\n", flags.Arg(0))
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
	target, err := resolveStackTarget(*file, *projectDir, *projectName)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 2
	}
	if *volumes && !*dryRun {
		if ok, code := requireConfirmation(*yes, false, "Remove named volumes? This deletes local data.", stdout, stderr); !ok {
			return code
		}
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 1
	}
	compose = append(compose, "down")
	if *volumes {
		compose = append(compose, "--volumes")
	}
	if *removeOrphans {
		compose = append(compose, "--remove-orphans")
	}
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func runStackPS(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("stack ps", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	projectDir := flags.String("project-directory", "", "compose project directory")
	projectName := flags.String("project-name", "", "compose project name")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "stack ps: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	target, err := resolveStackTarget(*file, *projectDir, *projectName)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 2
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 1
	}
	compose = append(compose, "ps")
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func runStackLogs(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("stack logs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("file", "", "docker-compose file")
	projectDir := flags.String("project-directory", "", "compose project directory")
	projectName := flags.String("project-name", "", "compose project name")
	follow := flags.Bool("follow", false, "follow log output")
	dryRun := flags.Bool("dry-run", false, "print the docker compose command")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "stack logs: unexpected argument: %s\n", flags.Arg(0))
		return 2
	}
	target, err := resolveStackTarget(*file, *projectDir, *projectName)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 2
	}
	compose, err := composeCommand(target)
	if err != nil {
		fmt.Fprintln(stderr, "stack:", err)
		return 1
	}
	compose = append(compose, "logs")
	if *follow {
		compose = append(compose, "--follow")
	}
	return runCompose(compose, target, *dryRun, stdout, stderr)
}

func composeArguments(target stackTarget) []string {
	arguments := []string{
		"--file", target.file,
		"--project-directory", target.projectDir,
	}
	if target.envFile != "" {
		arguments = append(arguments, "--env-file", target.envFile)
	}
	if target.projectName != "" {
		arguments = append(arguments, "--project-name", target.projectName)
	}
	for _, profile := range splitCSV(target.profiles) {
		arguments = append(arguments, "--profile", profile)
	}
	return arguments
}

func composeCommand(target stackTarget) ([]string, error) {
	base := []string{"docker", "compose"}
	if _, err := exec.LookPath("docker"); err != nil {
		if _, composeErr := exec.LookPath("docker-compose"); composeErr != nil {
			return nil, fmt.Errorf("docker compose is not installed or not on PATH")
		}
		base = []string{"docker-compose"}
	}
	if len(base) == 1 {
		return append(append([]string{}, base...), composeArguments(target)...), nil
	}
	arguments := append([]string{}, base[1:]...)
	arguments = append(arguments, composeArguments(target)...)
	return append(base[:1], arguments...), nil
}

func composePlanWithArgs(target stackTarget, args ...string) []string {
	command := append([]string{"docker", "compose"}, composeArguments(target)...)
	return append(command, args...)
}

func runCompose(command []string, target stackTarget, dryRun bool, stdout, stderr io.Writer) int {
	if dryRun {
		fmt.Fprintln(stdout, formatCommand(command))
		return 0
	}
	fmt.Fprintln(stdout, "running:", formatCommand(command))
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = composeProcessEnv(target)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = stdinReader()
	if containsCommandArg(command, "--follow") {
		return runFollowCompose(cmd, stdout, stderr)
	}
	if err := cmd.Run(); err != nil {
		return composeFailure(err, stdout, stderr)
	}
	return 0
}

func containsCommandArg(command []string, want string) bool {
	for _, item := range command {
		if item == want {
			return true
		}
	}
	return false
}

// runFollowCompose keeps streaming logs alive until the user interrupts them.
// SIGINT/SIGTERM stops the child and is a successful graceful close (CLI-RUN-007).
func runFollowCompose(cmd *exec.Cmd, stdout, stderr io.Writer) int {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return composeFailure(err, stdout, stderr)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return composeFailure(err, stdout, stderr)
		}
		return 0
	case <-signals:
		if cmd.Process != nil {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		} else {
			<-done
		}
		return 0
	}
}

func composeFailure(err error, stdout, stderr io.Writer) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		status := exitErr.ExitCode()
		cliErr := clierr.New(clierr.ChildProcessFailed,
			fmt.Sprintf("compose command failed with exit code %d", status)).
			WithDetail("exit_code", status).
			WithFix("inspect the compose output and docker logs")
		if status < 0 && exitErr.ProcessState != nil {
			cliErr = clierr.New(clierr.ChildProcessFailed, "compose command was terminated by a signal").
				WithDetail("exit_code", status).
				WithDetail("signal", exitErr.ProcessState.String())
		}
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, false, cliErr)
	}
	return render.Failure(render.Streams{Out: stdout, Err: stderr}, false,
		clierr.New(clierr.ExecutionFailed, fmt.Sprintf("run docker compose: %v", err)).
			WithFix("install Docker Compose or check PATH"))
}

// composeProcessEnv supplies host paths derived from the compose directory.
// docker-compose.yml interpolates them for container workspace mounts; without
// these defaults they would follow the caller's PWD instead of the stack root.
func composeProcessEnv(target stackTarget) []string {
	env := environment()
	if strings.TrimSpace(envValue("LEVIER_RUNTIME_HOST_WORKSPACE_ROOT")) == "" {
		env = append(env, "LEVIER_RUNTIME_HOST_WORKSPACE_ROOT="+filepath.Join(target.projectDir, "data", "workspaces"))
	}
	if strings.TrimSpace(envValue("LEVIER_RUNTIME_HOST_REVISION_ROOT")) == "" {
		env = append(env, "LEVIER_RUNTIME_HOST_REVISION_ROOT="+filepath.Join(target.projectDir, "data", "revisions"))
	}
	return env
}

func formatCommand(command []string) string {
	parts := make([]string, 0, len(command))
	for _, item := range command {
		if strings.ContainsAny(item, " \t\"") {
			parts = append(parts, `"`+strings.ReplaceAll(item, `"`, `\"`)+`"`)
			continue
		}
		parts = append(parts, item)
	}
	return strings.Join(parts, " ")
}
