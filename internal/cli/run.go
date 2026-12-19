// Package cli is the shared Levier CLI kernel entry point.
//
// Levier — internal/cli
// Copyright 2026 The Levier Authors.
package cli

import (
	"io"

	"github.com/fluffyTighnari/levier/internal/cli/commands"
)

// Stdio is the process I/O surface passed to Run by L0 entry points.
type Stdio struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Run executes the canonical CLI with argv (excluding program name), stdio
// streams and environment and returns the process exit code.
func Run(argv []string, stdio Stdio, env []string) int {
	return commands.RunWithIO(argv, stdio.In, stdio.Out, stdio.Err, env)
}
