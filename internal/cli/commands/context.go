// Runtime I/O context for the shared CLI entry point (CLI-LAY-007).
//
// Levier - internal/cli/commands
// Copyright 2026 The Levier Authors.
package commands

import (
	"io"
	"os"
	"strings"
	"sync"
)

type runtimeContext struct {
	stdin  io.Reader
	env    map[string]string
	hasEnv bool
}

var (
	runtimeContextMu sync.RWMutex
	activeRuntime    *runtimeContext
)

// RunWithIO executes the canonical CLI using the supplied stdio and
// environment instead of the process globals. cmd/levier calls this through
// internal/cli.Run; unit tests that call Run/runCLI keep using process env and
// process stdin as before.
func RunWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer, env []string) int {
	ctx := &runtimeContext{stdin: stdin, env: make(map[string]string, len(env)), hasEnv: env != nil}
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			ctx.env[entry] = ""
			continue
		}
		ctx.env[key] = value
	}
	runtimeContextMu.Lock()
	previous := activeRuntime
	activeRuntime = ctx
	runtimeContextMu.Unlock()
	defer func() {
		runtimeContextMu.Lock()
		activeRuntime = previous
		runtimeContextMu.Unlock()
	}()
	return runCLI(args, stdout, stderr)
}

func currentRuntime() *runtimeContext {
	runtimeContextMu.RLock()
	ctx := activeRuntime
	runtimeContextMu.RUnlock()
	return ctx
}

// envValue reads one environment variable from the injected environment,
// falling back to the process environment outside RunWithIO.
func envValue(key string) string {
	if ctx := currentRuntime(); ctx != nil && ctx.hasEnv {
		return ctx.env[key]
	}
	value, _ := os.LookupEnv(key)
	return value
}

// environment returns the injected environment (or os.Environ outside
// RunWithIO) for child processes.
func environment() []string {
	ctx := currentRuntime()
	if ctx == nil || !ctx.hasEnv {
		return os.Environ()
	}
	out := make([]string, 0, len(ctx.env))
	for key, value := range ctx.env {
		out = append(out, key+"="+value)
	}
	return out
}

// stdinReader returns the injected stdin or the process stdin.
func stdinReader() io.Reader {
	if ctx := currentRuntime(); ctx != nil && ctx.stdin != nil {
		return ctx.stdin
	}
	return os.Stdin
}

// stdinFile returns the injected/process stdin when it is an *os.File.
func stdinFile() *os.File {
	file, _ := stdinReader().(*os.File)
	return file
}

// stdinIsTerminal reports whether the injected/process stdin is a TTY.
func stdinIsTerminal() bool {
	if file := stdinFile(); file != nil {
		return isTerminal(file)
	}
	return false
}
