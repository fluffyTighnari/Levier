// Levier — internal/cli/render confirmation and dry-run rules.
// Copyright 2026 The Levier Authors.
package render

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

// ConfirmOptions controls the shared confirmation behavior (CLI-RUN-004).
type ConfirmOptions struct {
	Yes     bool
	JSON    bool
	IsTTY   bool
	In      io.Reader
	Err     io.Writer
	Prompt  string
	Command string
}

// Confirm implements the shared destructive-operation confirmation rule:
//   - --yes accepts without prompting;
//   - --json or non-TTY refuses with CONFIRMATION_REQUIRED (exit 5) without
//     reading stdin;
//   - TTY prompts "[y/N]" on stderr and reads stdin; a declined answer also
//     returns CONFIRMATION_REQUIRED (exit 5).
func Confirm(options ConfirmOptions) error {
	if options.Yes {
		return nil
	}
	command := strings.TrimSpace(options.Command)
	fix := "pass --yes to confirm"
	if command != "" {
		fix = "re-run with --yes to confirm: levier " + command + " --yes"
	}
	if options.JSON || !options.IsTTY {
		message := "confirmation required"
		if options.Prompt != "" {
			message = options.Prompt
		}
		return clierr.New(clierr.ConfirmationRequired, message).WithFix(fix)
	}
	prompt := options.Prompt
	if prompt == "" {
		prompt = "Proceed?"
	}
	fmt.Fprintf(options.Err, "%s [y/N]: ", prompt)
	reader := bufio.NewReader(options.In)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" && !errors.Is(err, io.EOF) {
		return clierr.New(clierr.ConfirmationRequired, "failed to read confirmation").WithFix(fix)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return clierr.New(clierr.ConfirmationRequired, "confirmation declined").WithFix(fix)
}

// ValidateDryRunYes rejects explicit --dry-run combined with --yes with exit
// code 2 (CLI-RUN-005).
func ValidateDryRunYes(dryRunSet, dryRun, yes bool) error {
	if dryRunSet && dryRun && yes {
		return clierr.New(clierr.InvalidArgument, "--dry-run and --yes cannot be used together; use one, not both").
			WithFix("pass --dry-run to preview or --yes to execute, not both")
	}
	return nil
}
