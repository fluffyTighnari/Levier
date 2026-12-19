// Package flags parses argv for a registered command using only the metadata
// from contracts/cli/commands.yaml (CLI-ARG-001..015).
//
// Levier — internal/cli/flags
// Copyright 2026 The Levier Authors.
package flags

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/registry"
)

// Result is the parsed representation of one command invocation.
type Result struct {
	Command     *registry.Command
	Positionals []string
	Help        bool

	values map[string][]string
	set    map[string]bool
}

// Parse parses args for command. --help/-h before `--` wins over every other
// validation rule (CLI-ARG-007). Errors are structured usage errors (exit 2).
func Parse(command *registry.Command, args []string) (*Result, *clierr.Error) {
	if command == nil {
		return nil, usageError("", "command is not registered")
	}
	result := &Result{
		Command: command,
		values:  map[string][]string{},
		set:     map[string]bool{},
	}
	for _, token := range args {
		if token == "--" {
			break
		}
		if token == "-h" || token == "--help" {
			result.Help = true
			return result, nil
		}
	}

	afterDash := false
	for index := 0; index < len(args); index++ {
		token := args[index]
		if afterDash {
			result.Positionals = append(result.Positionals, token)
			continue
		}
		if token == "--" {
			afterDash = true
			continue
		}
		if token == "-" || !strings.HasPrefix(token, "-") {
			result.Positionals = append(result.Positionals, token)
			continue
		}
		name, inline, hasInline := splitToken(token)
		flag, ok := registry.FindFlag(command, name)
		if !ok {
			return nil, usageError(command.Path, "flag provided but not defined: "+name)
		}
		canonical := flag.Name
		if flag.Type == "bool" {
			if hasInline {
				value, err := parseBool(inline)
				if err != nil {
					return nil, usageError(command.Path, fmt.Sprintf("invalid boolean value for %s: %q (use true or false)", canonical, inline))
				}
				result.assign(flag, strconv.FormatBool(value))
				continue
			}
			if index+1 < len(args) && isSeparatedBoolLiteral(args[index+1]) {
				return nil, usageError(command.Path, fmt.Sprintf("%s does not accept a separated value; use %s=true|false", canonical, canonical))
			}
			result.assign(flag, "true")
			continue
		}
		value := inline
		if !hasInline {
			if index+1 >= len(args) {
				return nil, usageError(command.Path, fmt.Sprintf("flag %s requires a value", canonical))
			}
			index++
			value = args[index]
		}
		if err := validateValue(flag, value); err != nil {
			return nil, usageError(command.Path, err.Error())
		}
		result.assign(flag, value)
	}

	if err := result.validate(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Result) assign(flag *registry.Flag, value string) {
	canonical := flag.Name
	if flag.Repeatable {
		r.values[canonical] = append(r.values[canonical], value)
	} else {
		r.values[canonical] = []string{value}
	}
	r.set[canonical] = true
}

func (r *Result) validate() *clierr.Error {
	command := r.Command
	for index := range command.Flags {
		flag := &command.Flags[index]
		if flag.Required && !r.set[flag.Name] {
			return usageError(command.Path, "missing required flag: "+flag.Name)
		}
	}
	for index := range command.Flags {
		flag := &command.Flags[index]
		if !r.set[flag.Name] {
			continue
		}
		for _, other := range flag.MutuallyExclusiveWith {
			otherFlag, ok := registry.FindFlag(command, other)
			if ok && r.set[otherFlag.Name] {
				return usageError(command.Path, fmt.Sprintf("flags %s and %s are mutually exclusive", flag.Name, otherFlag.Name))
			}
		}
		for _, dependency := range flag.DependsOn {
			depFlag, ok := registry.FindFlag(command, dependency)
			if !ok || !r.set[depFlag.Name] {
				return usageError(command.Path, fmt.Sprintf("flag %s requires %s", flag.Name, dependency))
			}
		}
	}
	minArgs, maxArgs := 0, 0
	firstRequired := ""
	for _, positional := range command.Positionals {
		minArgs += positional.Min
		maxArgs += positional.Max
		if positional.Min > 0 && firstRequired == "" {
			firstRequired = positional.Name
		}
	}
	if len(r.Positionals) < minArgs {
		message := fmt.Sprintf("missing required argument (need %d, got %d)", minArgs, len(r.Positionals))
		if firstRequired != "" {
			message = "missing required argument: " + firstRequired
		}
		return usageError(command.Path, message)
	}
	if len(r.Positionals) > maxArgs {
		return usageError(command.Path, "unexpected argument: "+r.Positionals[maxArgs])
	}
	return nil
}

func splitToken(token string) (name, value string, hasValue bool) {
	if equals := strings.Index(token, "="); equals >= 0 {
		return token[:equals], token[equals+1:], true
	}
	return token, "", false
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("invalid bool")
	}
}

func isSeparatedBoolLiteral(value string) bool {
	switch strings.ToLower(value) {
	case "true", "false", "1", "0", "yes", "no":
		return true
	default:
		return false
	}
}

func validateValue(flag *registry.Flag, value string) error {
	switch flag.Type {
	case "int":
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("invalid integer for %s: %q", flag.Name, value)
		}
	case "duration":
		if _, err := time.ParseDuration(value); err != nil {
			return fmt.Errorf("invalid duration for %s: %q", flag.Name, value)
		}
	case "enum":
		for _, allowed := range flag.EnumValues {
			if value == allowed {
				return nil
			}
		}
		return fmt.Errorf("invalid value for %s: %q (allowed: %s)", flag.Name, value, strings.Join(flag.EnumValues, ", "))
	case "url":
		if strings.ContainsAny(value, " \t\r\n") || value == "" {
			return fmt.Errorf("invalid URL for %s: %q", flag.Name, value)
		}
		if strings.Contains(value, "://") {
			parsed, err := url.Parse(value)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				return fmt.Errorf("invalid URL for %s: %q", flag.Name, value)
			}
			return nil
		}
		fallback, err := url.Parse("http://" + value)
		if err != nil || fallback.Host == "" {
			return fmt.Errorf("invalid URL for %s: %q", flag.Name, value)
		}
	}
	return nil
}

func usageError(commandPath, message string) *clierr.Error {
	fix := "run `levier --help` for usage"
	if commandPath != "" {
		fix = "run `levier " + commandPath + " --help` for usage"
	}
	return clierr.New(clierr.InvalidArgument, message).WithFix(fix)
}

// IsSet reports whether the flag was explicitly supplied on argv.
func (r *Result) IsSet(name string) bool {
	if r == nil {
		return false
	}
	flag, ok := registry.FindFlag(r.Command, name)
	if !ok {
		return false
	}
	return r.set[flag.Name]
}

// Values returns all supplied values for the flag (repeatable flags retain
// order; scalar flags keep the last occurrence).
func (r *Result) Values(name string) []string {
	if r == nil {
		return nil
	}
	flag, ok := registry.FindFlag(r.Command, name)
	if !ok {
		return nil
	}
	return r.values[flag.Name]
}

// Value returns the last supplied value, or the static default.
func (r *Result) Value(name string) string {
	if r == nil {
		return ""
	}
	flag, ok := registry.FindFlag(r.Command, name)
	if !ok {
		return ""
	}
	if values := r.values[flag.Name]; len(values) > 0 {
		return values[len(values)-1]
	}
	return registry.DefaultFlagValue(flag)
}

// Bool returns the effective boolean value.
func (r *Result) Bool(name string) bool {
	value, err := parseBool(r.Value(name))
	return err == nil && value
}

// Int returns the parsed integer value and whether it was valid.
func (r *Result) Int(name string) (int, bool) {
	value, err := strconv.Atoi(r.Value(name))
	return value, err == nil
}

// Duration returns the parsed duration value and whether it was valid.
func (r *Result) Duration(name string) (time.Duration, bool) {
	value, err := time.ParseDuration(r.Value(name))
	return value, err == nil
}

// JSON reports whether --json is enabled.
func (r *Result) JSON() bool {
	return r.Bool("--json")
}

// JoinedPositionals joins all positional tokens with sep.
func (r *Result) JoinedPositionals(sep string) string {
	return strings.Join(r.Positionals, sep)
}

// Destructive evaluates the registry destructive_when DNF clauses against the
// effective flag values (CLI-RUN-004).
func (r *Result) Destructive() bool {
	if r == nil || r.Command == nil {
		return false
	}
	if r.Command.Destructive == "always" {
		return true
	}
	for _, clause := range r.Command.DestructiveWhen {
		if len(clause.All) == 0 {
			continue
		}
		matched := true
		for _, condition := range clause.All {
			if !r.conditionMatches(condition) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func (r *Result) conditionMatches(condition registry.DestructiveCondition) bool {
	flag, ok := registry.FindFlag(r.Command, condition.Flag)
	if !ok {
		return false
	}
	switch expected := condition.Equals.(type) {
	case bool:
		return r.Bool(flag.Name) == expected
	case string:
		return r.Value(flag.Name) == expected
	case float64:
		value, valid := r.Int(flag.Name)
		return valid && float64(value) == expected
	case int:
		value, valid := r.Int(flag.Name)
		return valid && value == expected
	default:
		return false
	}
}
