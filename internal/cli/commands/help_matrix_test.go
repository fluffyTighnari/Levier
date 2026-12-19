package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fluffyTighnari/levier/internal/cli/registry"
)

func TestRegistryHelpMatrix(t *testing.T) {
	reg, err := registry.Default()
	if err != nil {
		t.Fatalf("registry.Default: %v", err)
	}
	for _, command := range reg.Commands {
		if strings.TrimSpace(command.Handler) == "" {
			continue
		}
		if command.Role == "alias" || command.Role == "group" {
			continue
		}
		t.Run(command.Path, func(t *testing.T) {
			args := append(strings.Fields(command.Path), "--help")
			var stdout, stderr bytes.Buffer
			code := Run(args, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("levier %v = %d; stdout=%s stderr=%s", args, code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), "usage:") {
				t.Fatalf("levier %v help missing usage: %s", args, stdout.String())
			}
		})
	}
}

func TestUnknownCommandAndFlagMatrix(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"not-a-command"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown command = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("unknown command wrote stdout: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Fatalf("unknown command stderr: %s", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"status", "--not-a-flag"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown flag = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("unknown flag wrote stdout: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"status", "--help=false"}, &stdout, &stderr); code != 2 {
		t.Fatalf("--help=false = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "usage:") {
		t.Fatalf("--help=false treated as help: %s", stdout.String())
	}
}

func TestExtraPositionalsAndSeparatedBooleanAreUsageErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"console", "unexpected"}, &stdout, &stderr); code != 2 {
		t.Fatalf("console extra positional = %d, want 2", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"mcp", "list", "--json", "unexpected"}, &stdout, &stderr); code != 2 {
		t.Fatalf("mcp list extra positional = %d, want 2", code)
	}
	decoded := decodeEnvelope(t, stdout.String())
	if decoded.Error.Code != "INVALID_ARGUMENT" {
		t.Fatalf("envelope = %#v", decoded)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"run", "--watch", "false", "hello"}, &stdout, &stderr); code != 2 {
		t.Fatalf("run separated boolean = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}
