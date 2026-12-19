// Levier — host-local Runtime revision approval.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/runner"
)

func runRunnerApprove(args []string, stdout, stderr io.Writer) int {
	return runRunnerApproval(args, stdout, stderr, true)
}

func runRunnerRevoke(args []string, stdout, stderr io.Writer) int {
	return runRunnerApproval(args, stdout, stderr, false)
}

func runRunnerApproval(args []string, stdout, stderr io.Writer, approve bool) int {
	action := "approve"
	if !approve {
		action = "revoke"
	}
	flags := flag.NewFlagSet("runner "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", defaultRunnerConfigValue(), "runner YAML path")
	approvedBy := flags.String("by", defaultApprover(), "approval actor name")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		revision := args[0]
		args = append(append([]string{}, args[1:]...), revision)
	}
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	*configPath = expandUserPath(*configPath)
	rest := flags.Args()
	if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
		fmt.Fprintf(stderr, "usage: levier runner %s --config runner.yaml <revision-id>\n", action)
		return 2
	}
	revisionID := strings.TrimSpace(rest[0])
	cfg, err := runner.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "runner %s: %v\n", action, err)
		return 2
	}
	manager, err := workspace.New(cfg.Sandbox.WorkspaceRoot, workspace.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "runner %s: %v\n", action, err)
		return 2
	}
	if approve {
		approval, err := manager.ApproveRevision(revisionID, "", "", *approvedBy)
		if err != nil {
			fmt.Fprintf(stderr, "runner approve: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "approved: %s\n", approval.RevisionID)
		fmt.Fprintf(stdout, "by: %s\n", approval.ApprovedBy)
	} else {
		if err := manager.RevokeRevision(revisionID); err != nil {
			fmt.Fprintf(stderr, "runner revoke: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "revoked: %s\n", revisionID)
	}
	fmt.Fprintf(stdout, "workspace: %s\n", manager.Root())
	return 0
}

func defaultApprover() string {
	for _, key := range []string{"USERNAME", "USER"} {
		if value := strings.TrimSpace(envValue(key)); value != "" {
			return value
		}
	}
	if hostname, err := os.Hostname(); err == nil {
		return hostname
	}
	return "host"
}
