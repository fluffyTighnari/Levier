// Package registry loads the generated command registry snapshot produced from
// contracts/cli/commands.yaml (CLI-CMD-009/013).
//
// Levier — internal/cli/registry
// Copyright 2026 The Levier Authors.
package registry

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

//go:embed registry_gen.json
var registryJSON []byte

// Flag describes one registered command flag (CLI-CMD-010).
type Flag struct {
	Name                  string   `json:"name"`
	Short                 string   `json:"short,omitempty"`
	Type                  string   `json:"type"`
	Description           string   `json:"description"`
	Repeatable            bool     `json:"repeatable"`
	Required              bool     `json:"required"`
	StaticDefault         any      `json:"static_default,omitempty"`
	EnumValues            []string `json:"enum_values,omitempty"`
	Secret                bool     `json:"secret"`
	Aliases               []string `json:"aliases,omitempty"`
	MutuallyExclusiveWith []string `json:"mutually_exclusive_with,omitempty"`
	DependsOn             []string `json:"depends_on,omitempty"`
	TimeoutScope          string   `json:"timeout_scope,omitempty"`
	Unit                  string   `json:"unit,omitempty"`
}

// DestructiveCondition is one condition inside a DNF destructive_when clause.
type DestructiveCondition struct {
	Flag   string `json:"flag"`
	Equals any    `json:"equals"`
}

// DestructiveClause is a conjunction of flag conditions.
type DestructiveClause struct {
	All []DestructiveCondition `json:"all"`
}

// Positional describes one command positional argument (CLI-CMD-011).
type Positional struct {
	Name     string `json:"name"`
	Min      int    `json:"min"`
	Max      int    `json:"max"`
	Variadic bool   `json:"variadic"`
	Join     string `json:"join,omitempty"`
}

// JSONSchemas references the schemas rendered for --json output.
type JSONSchemas struct {
	Success *string `json:"success"`
	Waiting *string `json:"waiting"`
	Error   *string `json:"error"`
}

// Streams declares the stdout/stderr output policy.
type Streams struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}

// Command is one registered command record.
type Command struct {
	Path              string              `json:"path"`
	Parent            string              `json:"parent"`
	Role              string              `json:"role"`
	Category          string              `json:"category"`
	Summary           string              `json:"summary"`
	LongRunning       bool                `json:"long_running"`
	Handler           string              `json:"handler,omitempty"`
	Target            string              `json:"target,omitempty"`
	LegacyMapping     map[string]any      `json:"legacy_mapping,omitempty"`
	Flags             []Flag              `json:"flags"`
	Positionals       []Positional        `json:"positionals"`
	SupportsJSON      bool                `json:"supports_json"`
	SupportsDryRun    bool                `json:"supports_dry_run"`
	SupportsYes       bool                `json:"supports_yes"`
	Destructive       string              `json:"destructive"`
	DestructiveWhen   []DestructiveClause `json:"destructive_when"`
	JSONSchemas       JSONSchemas         `json:"json_schemas"`
	Streams           Streams             `json:"streams"`
	Deprecated        bool                `json:"deprecated"`
	ReplacedBy        *string             `json:"replaced_by"`
	RemoveIn          *string             `json:"remove_in"`
	ClauseIDs         []string            `json:"clause_ids"`
	VerificationGates []string            `json:"verification_gates"`
}

// Entrypoint describes a non-levier CLI entrypoint covered by the baseline.
type Entrypoint struct {
	Name              string         `json:"name"`
	Kind              string         `json:"kind"`
	Target            string         `json:"target"`
	LegacyMapping     map[string]any `json:"legacy_mapping"`
	Deprecated        bool           `json:"deprecated"`
	RemoveIn          *string        `json:"remove_in"`
	ClauseIDs         []string       `json:"clause_ids"`
	VerificationGates []string       `json:"verification_gates"`
}

// Registry is the parsed command registry.
type Registry struct {
	SchemaVersion int          `json:"schema_version"`
	Commands      []Command    `json:"commands"`
	Entrypoints   []Entrypoint `json:"entrypoints"`

	byPath map[string]*Command
}

var (
	defaultOnce     sync.Once
	defaultRegistry *Registry
	defaultErr      error
)

// Default returns the embedded registry snapshot.
func Default() (*Registry, error) {
	defaultOnce.Do(func() {
		defaultRegistry, defaultErr = Parse(registryJSON)
	})
	return defaultRegistry, defaultErr
}

// Parse decodes a registry JSON snapshot and validates basic invariants.
func Parse(data []byte) (*Registry, error) {
	var reg Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, fmt.Errorf("decode command registry: %w", err)
	}
	if reg.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported command registry schema_version: %d", reg.SchemaVersion)
	}
	reg.byPath = make(map[string]*Command, len(reg.Commands))
	for index := range reg.Commands {
		command := &reg.Commands[index]
		if strings.TrimSpace(command.Path) == "" {
			return nil, fmt.Errorf("registry command at index %d has empty path", index)
		}
		if _, exists := reg.byPath[command.Path]; exists {
			return nil, fmt.Errorf("duplicate registry command path: %s", command.Path)
		}
		reg.byPath[command.Path] = command
	}
	for _, command := range reg.Commands {
		if command.Parent != "" {
			if _, ok := reg.byPath[command.Parent]; !ok {
				return nil, fmt.Errorf("%s: parent not found: %s", command.Path, command.Parent)
			}
		}
		if command.Role == "alias" {
			if _, ok := reg.byPath[command.Target]; !ok {
				return nil, fmt.Errorf("%s: alias target not found: %s", command.Path, command.Target)
			}
		}
	}
	return &reg, nil
}

// Lookup returns the command registered under the exact path.
func (r *Registry) Lookup(path string) (*Command, bool) {
	if r == nil || r.byPath == nil {
		return nil, false
	}
	command, ok := r.byPath[strings.TrimSpace(path)]
	return command, ok
}

// Canonical resolves alias targets until a non-alias command is reached.
func (r *Registry) Canonical(command *Command) *Command {
	if r == nil || command == nil {
		return nil
	}
	seen := map[string]bool{}
	current := command
	for current.Role == "alias" && current.Target != "" {
		if seen[current.Path] {
			return current
		}
		seen[current.Path] = true
		next, ok := r.Lookup(current.Target)
		if !ok {
			return current
		}
		current = next
	}
	return current
}

// ResolveArgs finds the longest registered command path matching argv
// (excluding global help/version handling) and returns the command and the
// unconsumed argument tokens. It never matches compatibility aliases with a
// different arity silently unless registered.
func (r *Registry) ResolveArgs(args []string) (*Command, []string) {
	if r == nil {
		return nil, args
	}
	var best *Command
	consumed := 0
	for index := 1; index <= len(args); index++ {
		candidate := strings.Join(args[:index], " ")
		command, ok := r.Lookup(candidate)
		if !ok {
			continue
		}
		// Groups and aliases may continue matching longer child paths.
		best = command
		consumed = index
	}
	if best == nil {
		return nil, args
	}
	return best, args[consumed:]
}

// Children returns direct children of parent in registry order.
func (r *Registry) Children(parent string) []*Command {
	if r == nil {
		return nil
	}
	var out []*Command
	for index := range r.Commands {
		command := &r.Commands[index]
		if command.Parent == parent {
			out = append(out, command)
		}
	}
	return out
}

// Roots returns top-level commands in registry order.
func (r *Registry) Roots() []*Command {
	return r.Children("")
}

// Paths returns all registered command paths sorted lexicographically.
func (r *Registry) Paths() []string {
	if r == nil {
		return nil
	}
	paths := make([]string, 0, len(r.byPath))
	for path := range r.byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// FindFlag returns the flag metadata matching name, alias or short form.
func FindFlag(command *Command, name string) (*Flag, bool) {
	if command == nil {
		return nil, false
	}
	for index := range command.Flags {
		flag := &command.Flags[index]
		if flag.Name == name || (flag.Short != "" && flag.Short == name) {
			return flag, true
		}
		for _, alias := range flag.Aliases {
			if alias == name {
				return flag, true
			}
		}
	}
	return nil, false
}

// DefaultFlagValue renders the static default string for a flag (empty when
// no static default is declared).
func DefaultFlagValue(flag *Flag) string {
	if flag == nil || flag.StaticDefault == nil {
		return ""
	}
	switch value := flag.StaticDefault.(type) {
	case bool:
		if value {
			return "true"
		}
		return "false"
	case string:
		return value
	default:
		return fmt.Sprint(value)
	}
}
