package commands

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type hostRunnerPaths struct {
	pidFile   string
	tokenFile string
	logFile   string
	outLog    string
	errLog    string
}

func newHostRunnerPaths(projectDir string) hostRunnerPaths {
	runDir := filepath.Join(projectDir, "data", "run")
	logDir := filepath.Join(projectDir, "data", "logs")
	return hostRunnerPaths{
		pidFile:   filepath.Join(runDir, "runner.pid"),
		tokenFile: filepath.Join(runDir, "runner_token"),
		logFile:   filepath.Join(logDir, "runner.log"),
		outLog:    filepath.Join(logDir, "runner.out.log"),
		errLog:    filepath.Join(logDir, "runner.err.log"),
	}
}

func hostRunnerConfigPath(projectDir, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = defaultRunnerConfigValue()
	}
	value = expandUserPath(value)
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Clean(filepath.Join(projectDir, value))
}

func readRunnerPID(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func hostRunnerState(projectDir string) (int, bool) {
	pid := readRunnerPID(newHostRunnerPaths(projectDir).pidFile)
	if pid <= 0 || !processAlive(pid) {
		return pid, false
	}
	return pid, true
}

func stopHostRunner(projectDir string, dryRun bool, stdout io.Writer) error {
	paths := newHostRunnerPaths(projectDir)
	pid := readRunnerPID(paths.pidFile)
	if pid <= 0 || !processAlive(pid) {
		if !dryRun {
			_ = os.Remove(paths.pidFile)
		}
		return nil
	}
	if dryRun {
		fmt.Fprintf(stdout, "# would stop host runner (pid %d)\n", pid)
		return nil
	}
	fmt.Fprintf(stdout, "stopping host runner (pid %d)\n", pid)
	if err := terminateHostRunnerProcess(pid); err != nil {
		return err
	}
	_ = os.Remove(paths.pidFile)
	fmt.Fprintln(stdout, "host runner stopped")
	return nil
}

func startHostRunner(projectDir, configPath, serverURL, token string, stdout, stderr io.Writer) error {
	paths := newHostRunnerPaths(projectDir)
	if pid, running := hostRunnerState(projectDir); running {
		fmt.Fprintf(stdout, "host runner already running (pid %d)\n", pid)
		return nil
	}
	info, err := os.Stat(configPath)
	if err != nil || info.IsDir() {
		return fmt.Errorf("runner config not found: %s (create runner.yaml with approved specs first)", configPath)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("LEVIER_RUNNER_TOKEN is missing from the stack environment")
	}
	if err := os.MkdirAll(filepath.Dir(paths.tokenFile), 0o700); err != nil {
		return fmt.Errorf("create runner state directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(paths.logFile), 0o700); err != nil {
		return fmt.Errorf("create runner log directory: %w", err)
	}
	if err := os.WriteFile(paths.tokenFile, []byte(token+"\n"), 0o600); err != nil {
		return fmt.Errorf("write runner token file: %w", err)
	}
	_ = os.Chmod(paths.tokenFile, 0o600)

	executable, err := os.Executable()
	if err != nil || strings.TrimSpace(executable) == "" {
		executable = os.Args[0]
	}
	cmd := exec.Command(executable,
		"runner",
		"--config", configPath,
		"--server", serverURL,
		"--token-file", paths.tokenFile,
		"--log-file", paths.logFile,
	)
	outFile, err := os.OpenFile(paths.outLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open runner stdout log: %w", err)
	}
	errFile, err := os.OpenFile(paths.errLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		outFile.Close()
		return fmt.Errorf("open runner stderr log: %w", err)
	}
	cmd.Stdout = outFile
	cmd.Stderr = errFile
	configureBackgroundProcess(cmd)
	err = cmd.Start()
	outFile.Close()
	errFile.Close()
	if err != nil {
		return fmt.Errorf("start host runner: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	if err := os.WriteFile(paths.pidFile, []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		_ = terminateHostRunnerProcess(pid)
		return fmt.Errorf("write runner pid file: %w", err)
	}
	time.Sleep(time.Second)
	if !processAlive(pid) {
		_ = os.Remove(paths.pidFile)
		if tail := tailFile(paths.errLog, 40); tail != "" {
			fmt.Fprintln(stderr, tail)
		}
		return fmt.Errorf("host runner exited during startup")
	}
	fmt.Fprintf(stdout, "host runner started (pid %d)\n", pid)
	return nil
}

func tailFile(path string, maxLines int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
