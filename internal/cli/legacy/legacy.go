// Package legacy implements thin compatibility forwarding for legacy CLI binaries.
//
// Levier — internal/cli/legacy
// Copyright 2026 The Levier Authors.
package legacy

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// LevierBinary locates the canonical `levier` binary next to this executable
// (or via LEVIER_BINARY / PATH) and returns its path.
func LevierBinary() (string, error) {
	name := "levier"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	if explicit := os.Getenv("LEVIER_BINARY"); explicit != "" {
		candidates = append(candidates, explicit)
	}
	if executable, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(executable), name))
	}
	if path, err := exec.LookPath(name); err == nil {
		candidates = append(candidates, path)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("levier binary not found next to this wrapper; build or install levier (make build) or set LEVIER_BINARY")
}

// Forward executes the canonical `levier` binary with args, forwarding stdio
// and returning the binary's exit code (1 when it cannot be launched).
func Forward(args []string) int {
	binary, err := LevierBinary()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	command := exec.Command(binary, args...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "levier: %v\n", err)
		return 1
	}
	return 0
}
