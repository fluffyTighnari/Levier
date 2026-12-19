// Levier — shared classification for diagnostic/check command failures.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"fmt"
	"strings"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

// checkFailureError maps a diagnostic check exit class to a structured error
// (CLI-RUN-014 / CLI-EXIT-009): config 2, auth 3, network/upstream 4, check 1.
func checkFailureError(exitCode int, message string, failed []string) *clierr.Error {
	if strings.TrimSpace(message) == "" {
		message = "check failed"
	}
	var code clierr.Code
	switch exitCode {
	case 2:
		code = clierr.ConfigError
	case 3:
		code = clierr.AuthRequired
	case 4:
		code = clierr.UpstreamError
	case 5:
		code = clierr.Conflict
	default:
		code = clierr.CheckFailed
	}
	cliErr := clierr.New(code, message)
	if len(failed) > 0 {
		cliErr.WithDetail("failed", failed)
	}
	fix := "inspect the failed checks and rerun"
	if exitCode == 3 {
		fix = "check tokens/credentials and permissions"
	}
	if exitCode == 4 {
		fix = "check the control plane/network connectivity and rerun"
	}
	if exitCode == 2 {
		fix = "check the configuration path and contents"
	}
	return cliErr.WithFix(fix)
}

// classifyCheckMessage classifies free-form diagnostic messages when a check
// hop did not preserve a typed error.
func classifyCheckMessage(text string) int {
	lower := strings.ToLower(text)
	switch {
	case containsAny(lower,
		"status 401", "status 403", "unauthorized", "forbidden",
		"auth_required", "credentials_error", "credential", "permission denied"):
		return 3
	case containsAny(lower,
		"connection refused", "connection reset", "no such host", "dial tcp",
		"dial udp", "network is unreachable", "i/o timeout", "deadline exceeded",
		"request timed out", "upstream_error", "network_error", "rate_limited",
		"status 429", "status 500", "status 502", "status 503", "status 504",
		"database unavailable", "connect database failed", "failed to connect"):
		return 4
	default:
		return 1
	}
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func failedNames(items []string) string {
	return strings.Join(items, ", ")
}

func checkFailureMessage(prefix string, failed []string) string {
	if len(failed) == 0 {
		return prefix
	}
	return fmt.Sprintf("%s: %s", prefix, failedNames(failed))
}

// mergeCheckExit merges exit classes using CLI-EXIT-004 priority:
// local config (2) > auth (3) > network/upstream (4) > state (5) > check (1).
func mergeCheckExit(current, candidate int) int {
	if candidate == 0 {
		return current
	}
	if current == 0 {
		return candidate
	}
	rank := func(code int) int {
		switch code {
		case 2:
			return 0
		case 3:
			return 1
		case 4:
			return 2
		case 5:
			return 3
		default:
			return 4
		}
	}
	if rank(candidate) < rank(current) {
		return candidate
	}
	return current
}
