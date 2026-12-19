// Levier — internal/cli/registry tests.
// Copyright 2026 The Levier Authors.
package registry

import "testing"

func TestDefaultRegistrySnapshot(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	if len(reg.Commands) != 81 {
		t.Fatalf("commands = %d, want 81", len(reg.Commands))
	}
	if len(reg.Entrypoints) != 9 {
		t.Fatalf("entrypoints = %d, want 9", len(reg.Entrypoints))
	}
	if _, ok := reg.Lookup("provider"); ok {
		t.Fatal("provider must not be registered")
	}
	alias, ok := reg.Lookup("model delete")
	if !ok || alias.Role != "alias" || alias.Target != "model remove" {
		t.Fatalf("model delete = %+v, %v", alias, ok)
	}
	canonical := reg.Canonical(alias)
	if canonical == nil || canonical.Path != "model remove" {
		t.Fatalf("canonical = %+v", canonical)
	}
	command, ok := reg.Lookup("admin ops runs list")
	if !ok || command.Role != "leaf" || command.Handler == "" {
		t.Fatalf("admin ops runs list = %+v, %v", command, ok)
	}
	flag, ok := FindFlag(command, "--json")
	if !ok || flag.Type != "bool" {
		t.Fatalf("--json flag = %+v, %v", flag, ok)
	}
	if got := DefaultFlagValue(&Flag{StaticDefault: true}); got != "true" {
		t.Fatalf("DefaultFlagValue(true) = %q", got)
	}
	if got := DefaultFlagValue(&Flag{StaticDefault: "value"}); got != "value" {
		t.Fatalf("DefaultFlagValue(string) = %q", got)
	}
	if got := DefaultFlagValue(&Flag{}); got != "" {
		t.Fatalf("DefaultFlagValue(nil) = %q", got)
	}
}

func TestResolveArgsAndChildren(t *testing.T) {
	reg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	command, rest := reg.ResolveArgs([]string{"admin", "migrate", "up", "--config", "x.yaml"})
	if command == nil || command.Path != "admin migrate up" {
		t.Fatalf("command = %+v", command)
	}
	if len(rest) != 2 || rest[0] != "--config" {
		t.Fatalf("rest = %#v", rest)
	}
	command, rest = reg.ResolveArgs([]string{"logs", "postgres", "levier"})
	if command == nil || command.Path != "logs" || len(rest) != 2 {
		t.Fatalf("logs = %+v, rest=%#v", command, rest)
	}
	command, rest = reg.ResolveArgs([]string{"unknown", "rest"})
	if command != nil || len(rest) != 2 {
		t.Fatalf("unknown = %+v, rest=%#v", command, rest)
	}
	command, rest = reg.ResolveArgs([]string{"run", "submit", "--prompt", "hi"})
	if command == nil || command.Path != "run submit" || len(rest) != 2 {
		t.Fatalf("run submit = %+v, rest=%#v", command, rest)
	}
	roots := reg.Roots()
	foundAdmin := false
	for _, root := range roots {
		if root.Path == "admin" {
			foundAdmin = true
		}
	}
	if !foundAdmin {
		t.Fatal("admin missing from roots")
	}
	children := reg.Children("admin migrate")
	paths := map[string]bool{}
	for _, child := range children {
		paths[child.Path] = true
	}
	if !paths["admin migrate up"] || !paths["admin migrate status"] {
		t.Fatalf("admin migrate children = %v", paths)
	}
	if len(reg.Paths()) != len(reg.Commands) {
		t.Fatalf("Paths() = %d, want %d", len(reg.Paths()), len(reg.Commands))
	}
}

func TestParseRejectsInvalidRegistry(t *testing.T) {
	if _, err := Parse([]byte(`{"schema_version":2,"commands":[],"entrypoints":[]}`)); err == nil {
		t.Fatal("schema_version 2 must fail")
	}
	if _, err := Parse([]byte(`{"schema_version":1,"commands":[{"path":"a","parent":"missing"}],"entrypoints":[]}`)); err == nil {
		t.Fatal("missing parent must fail")
	}
	if _, err := Parse([]byte(`{"schema_version":1,"commands":[{"path":"a","role":"alias","target":"b"}],"entrypoints":[]}`)); err == nil {
		t.Fatal("missing alias target must fail")
	}
	if _, err := Parse([]byte(`not-json`)); err == nil {
		t.Fatal("bad JSON must fail")
	}
}
