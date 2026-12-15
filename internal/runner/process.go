// Levier — OS process adapter for the host runner.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const maxLogLineBytes = 16 << 10

// Process is one started OS process.
type Process interface {
	PID() int
	Wait() error
	Terminate(force bool) error
	ExitCode() *int
}

// Launcher starts an approved local spec.
type Launcher interface {
	Start(spec Spec, emit func(stream, line string, truncated bool)) (Process, error)
}

// OSLauncher starts real processes.
type OSLauncher struct{}

// NewOSLauncher returns the production launcher.
func NewOSLauncher() *OSLauncher { return &OSLauncher{} }

// Start starts one process with the spec's cwd and environment.
func (l *OSLauncher) Start(spec Spec, emit func(stream, line string, truncated bool)) (Process, error) {
	if len(spec.Command) == 0 {
		return nil, fmt.Errorf("spec %q has no command", spec.Name)
	}
	cmd := exec.Command(spec.Command[0], spec.Command[1:]...)
	cmd.Dir = spec.Cwd
	env := append(os.Environ(), envPairs(spec.Env)...)
	env = append(env, correlationEnv(spec)...)
	cmd.Env = env
	configureProcess(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start process: %w", err)
	}
	process := &osProcess{
		cmd:       cmd,
		pid:       cmd.Process.Pid,
		startedAt: time.Now().UTC(),
		done:      make(chan struct{}),
	}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		readLogLines(stdout, func(line string, truncated bool) {
			emit("stdout", line, truncated)
		})
	}()
	go func() {
		defer readers.Done()
		readLogLines(stderr, func(line string, truncated bool) {
			emit("stderr", line, truncated)
		})
	}()
	go func() {
		readers.Wait()
		_ = process.Wait()
	}()
	return process, nil
}

type osProcess struct {
	cmd       *exec.Cmd
	pid       int
	startedAt time.Time

	once    sync.Once
	waitErr error
	done    chan struct{}
}

func (p *osProcess) PID() int { return p.pid }

func (p *osProcess) Wait() error {
	p.once.Do(func() {
		p.waitErr = p.cmd.Wait()
		close(p.done)
	})
	return p.waitErr
}

func (p *osProcess) Terminate(force bool) error {
	if p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	return terminateProcess(p.cmd, force)
}

func (p *osProcess) ExitCode() *int {
	if p.cmd == nil || p.cmd.ProcessState == nil {
		return nil
	}
	code := p.cmd.ProcessState.ExitCode()
	return &code
}

func envPairs(values map[string]string) []string {
	if len(values) == 0 {
		return nil
	}
	pairs := make([]string, 0, len(values))
	for key, value := range values {
		pairs = append(pairs, key+"="+value)
	}
	return pairs
}

// correlationEnv tells a Levier App which runner and local spec launched it.
// The values are non-secret; the control plane joins them to managed_processes.
// Only kind: app processes carry an App identity; a generic process must never
// be attributed to an App just because it happens to speak the SDK protocol.
func correlationEnv(spec Spec) []string {
	pairs := make([]string, 0, 3)
	if spec.Kind != KindApp {
		return pairs
	}
	if spec.RunnerID != "" && spec.Name != "" {
		pairs = append(pairs,
			"LEVIER_RUNNER_ID="+spec.RunnerID,
			"LEVIER_SPEC_NAME="+spec.Name,
		)
	}
	if spec.AppID != "" {
		pairs = append(pairs, "LEVIER_APP_ID="+spec.AppID)
	}
	return pairs
}

func readLogLines(reader io.Reader, emit func(line string, truncated bool)) {
	buffer := bufio.NewReaderSize(reader, 64<<10)
	var pending bytes.Buffer
	truncated := false
	for {
		chunk, err := buffer.ReadSlice('\n')
		if len(chunk) > 0 {
			remaining := maxLogLineBytes - pending.Len()
			if remaining > 0 {
				if len(chunk) <= remaining {
					_, _ = pending.Write(chunk)
				} else {
					_, _ = pending.Write(chunk[:remaining])
					truncated = true
				}
			} else {
				truncated = true
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if pending.Len() > 0 || len(chunk) > 0 {
			line := strings.TrimRight(pending.String(), "\r\n")
			emit(line, truncated)
		}
		pending.Reset()
		truncated = false
		if err != nil {
			return
		}
	}
}

func logProcessError(logger *slog.Logger, spec string, err error) {
	if logger != nil && err != nil {
		logger.Warn("managed process exited", "spec", spec, "err", err)
	}
}
