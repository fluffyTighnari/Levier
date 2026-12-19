// Levier — internal/cli/flags parser tests.
// Copyright 2026 The Levier Authors.
package flags

import (
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/registry"
)

func demoCommand() *registry.Command {
	return &registry.Command{
		Path:    "demo",
		Role:    "leaf",
		Handler: "demo",
		Flags: []registry.Flag{
			{Name: "--json", Type: "bool", Description: "json"},
			{Name: "--name", Short: "-n", Type: "string", Description: "name"},
			{Name: "--count", Type: "int", Description: "count", StaticDefault: float64(2)},
			{Name: "--mode", Type: "enum", EnumValues: []string{"a", "b"}, StaticDefault: "a"},
			{Name: "--timeout", Type: "duration", Description: "timeout"},
			{Name: "--url", Type: "url", Description: "url"},
			{Name: "--tag", Type: "string", Repeatable: true},
			{Name: "--required", Type: "string", Required: true},
			{Name: "--build", Type: "bool", MutuallyExclusiveWith: []string{"--no-build"}},
			{Name: "--no-build", Type: "bool"},
			{Name: "--force", Type: "bool", DependsOn: []string{"--name"}},
			{Name: "--yes", Type: "bool"},
		},
		Positionals: []registry.Positional{
			{Name: "item", Min: 1, Max: 2, Variadic: true, Join: " "},
		},
		Destructive: "conditional",
		DestructiveWhen: []registry.DestructiveClause{
			{All: []registry.DestructiveCondition{
				{Flag: "--yes", Equals: true},
				{Flag: "--mode", Equals: "b"},
			}},
		},
	}
}

func parseDemo(t *testing.T, args ...string) (*Result, *clierr.Error) {
	t.Helper()
	return Parse(demoCommand(), args)
}

func TestParseBasicAndDefaults(t *testing.T) {
	result, err := parseDemo(t, "item1", "--required", "x", "--name", "demo", "--tag", "a", "--tag", "b", "--count", "5")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if result.JSON() {
		t.Fatal("json should default false")
	}
	if result.Value("--name") != "demo" || !result.IsSet("--name") || !result.IsSet("-n") {
		t.Fatalf("name = %q set=%v", result.Value("--name"), result.IsSet("--name"))
	}
	if got := result.Values("--tag"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("tags = %#v", got)
	}
	if count, ok := result.Int("--count"); !ok || count != 5 {
		t.Fatalf("count = %d, %v", count, ok)
	}
	if result.Value("--mode") != "a" || result.Destructive() {
		t.Fatalf("mode = %q", result.Value("--mode"))
	}
	if len(result.Positionals) != 1 || result.JoinedPositionals(" ") != "item1" {
		t.Fatalf("positionals = %#v", result.Positionals)
	}
}

func TestParseFlagFormsAndRepeats(t *testing.T) {
	result, err := parseDemo(t, "--required=r", "first", "second", "--json=TRUE", "-n", "x", "--name=last")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !result.JSON() || result.Value("--name") != "last" {
		t.Fatalf("json=%v name=%q", result.JSON(), result.Value("--name"))
	}
	if len(result.Positionals) != 2 {
		t.Fatalf("positionals = %#v", result.Positionals)
	}
	result, err = parseDemo(t, "--required", "r", "--json=false", "item")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if result.JSON() {
		t.Fatal("--json=false must be false")
	}
}

func TestParseBoolSeparatedValueRejected(t *testing.T) {
	for _, args := range [][]string{
		{"--required", "r", "--json", "true", "item"},
		{"--required", "r", "--json", "false", "item"},
		{"--required", "r", "--json", "1", "item"},
		{"--required", "r", "--json", "0", "item"},
		{"--required", "r", "--json", "yes", "item"},
	} {
		if _, err := parseDemo(t, args...); err == nil || clierr.ExitCode(err) != 2 {
			t.Errorf("Parse(%v) err = %v, want exit 2", args, err)
		}
		if _, err := parseDemo(t, "--required", "r", "--json=1", "item"); err == nil || clierr.ExitCode(err) != 2 {
			t.Errorf("Parse(--json=1) err = %v, want exit 2", err)
		}
	}
}

func TestParseHelpWinsOverValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--bogus", "--help"},
		{"--required", "--help"}, // missing value before real help token
		{"--help", "--json", "false"},
		{"-h"},
	} {
		if _, err := parseDemo(t, args...); err != nil {
			t.Errorf("Parse(%v) err = %v, want help", args, err)
		}
	}
	// --help after -- is a positional, not help.
	result, err := parseDemo(t, "--required", "r", "first", "--", "--help")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if result.Help || len(result.Positionals) != 2 || result.Positionals[1] != "--help" {
		t.Fatalf("result = help:%v positionals:%#v", result.Help, result.Positionals)
	}
	// --help=true is not the help token.
	if _, err := parseDemo(t, "--required", "r", "--help=true", "item"); err == nil {
		t.Fatal("--help=true must not be treated as help")
	}
}

func TestParseDoubleDashPositionals(t *testing.T) {
	result, err := parseDemo(t, "--required", "r", "--", "--name", "-x")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if result.Value("--name") != "" || len(result.Positionals) != 2 ||
		result.Positionals[0] != "--name" || result.Positionals[1] != "-x" {
		t.Fatalf("result = name=%q positionals=%#v", result.Value("--name"), result.Positionals)
	}
}

func TestParseErrors(t *testing.T) {
	cases := [][]string{
		{"--bogus", "item", "--required", "r"},
		{"--required", "r"},                                  // missing positional
		{"--required", "r", "a", "b", "c"},                   // too many positionals
		{"--required", "r", "item", "--name"},                // missing value
		{"--required", "r", "item", "--count", "x"},          // invalid int
		{"--required", "r", "item", "--timeout", "nope"},     // invalid duration
		{"--required", "r", "item", "--mode", "c"},           // invalid enum
		{"--required", "r", "item", "--url", "bad url"},      // invalid url
		{"--required", "r", "item", "--build", "--no-build"}, // mutual exclusion
		{"--required", "r", "item", "--force"},               // missing dependency
		{"item"},                                             // missing required flag
	}
	for _, args := range cases {
		_, err := parseDemo(t, args...)
		if err == nil || clierr.ExitCode(err) != 2 {
			t.Errorf("Parse(%v) err = %v, want exit 2", args, err)
		}
	}
	if _, err := parseDemo(t, "--required", "r", "item", "--timeout", "1500ms", "--url", "http://127.0.0.1:3520"); err != nil {
		t.Fatalf("valid flags rejected: %v", err)
	}
	if _, err := parseDemo(t, "--required", "r", "item", "--url", "127.0.0.1:3520"); err != nil {
		t.Fatalf("host:port url rejected: %v", err)
	}
}

func TestParseDependencySatisfiedAndDestructiveDNF(t *testing.T) {
	result, err := parseDemo(t, "--required", "r", "item", "--force", "--name", "n", "--yes", "--mode", "b")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !result.Destructive() {
		t.Fatal("expected destructive with --yes --mode b")
	}
	result, err = parseDemo(t, "--required", "r", "item", "--yes", "--mode", "a")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if result.Destructive() {
		t.Fatal("--mode a must not be destructive")
	}
	if timeout, ok := result.Duration("--timeout"); ok || timeout != 0 {
		t.Fatalf("timeout = %v, %v", timeout, ok)
	}
	result, err = parseDemo(t, "--required", "r", "item", "--timeout", "2m")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if timeout, ok := result.Duration("--timeout"); !ok || timeout != 2*time.Minute {
		t.Fatalf("timeout = %v, %v", timeout, ok)
	}
}

func TestParseRealRegistryCommands(t *testing.T) {
	reg, loadErr := registry.Default()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	version, _ := reg.Lookup("version")
	result, err := Parse(version, []string{"--json"})
	if err != nil || !result.JSON() {
		t.Fatalf("version --json: result=%+v err=%v", result, err)
	}
	if _, err := Parse(version, []string{"--nope"}); err == nil || clierr.ExitCode(err) != 2 {
		t.Fatalf("version --nope err = %v", err)
	}
	prune, _ := reg.Lookup("admin maintenance prune")
	result, err = Parse(prune, []string{"--yes"})
	if err != nil || !result.Destructive() || !result.Bool("--yes") {
		t.Fatalf("prune --yes: result=%+v err=%v", result, err)
	}
	result, err = Parse(prune, []string{})
	if err != nil || result.Destructive() || !result.Bool("--dry-run") {
		t.Fatalf("prune default plan: result=%+v err=%v", result, err)
	}
	if _, err := Parse(prune, []string{"--dry-run", "--yes"}); err == nil || clierr.ExitCode(err) != 2 {
		t.Fatalf("prune --dry-run --yes err = %v, want exit 2", err)
	}
	down, _ := reg.Lookup("down")
	result, err = Parse(down, []string{"--volumes"})
	if err != nil || !result.Destructive() {
		t.Fatalf("down --volumes: result=%+v err=%v", result, err)
	}
}
