package commands

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	cliflags "github.com/fluffyTighnari/levier/internal/cli/flags"
	"github.com/fluffyTighnari/levier/internal/cli/registry"
	"github.com/fluffyTighnari/levier/internal/cli/render"
)

// failWith renders a structured CLI error in human or JSON form depending on
// the command's --json mode (CLI-OUT-003/009).
func failWith(jsonMode bool, stdout, stderr io.Writer, err *clierr.Error) int {
	return render.Failure(render.Streams{Out: stdout, Err: stderr}, jsonMode, err)
}

// failUsage reports a local usage/configuration error with exit code 2.
func failUsage(jsonMode bool, stdout, stderr io.Writer, command, message, fix string) int {
	if fix == "" {
		fix = "run `levier " + command + " --help` for usage"
	}
	return failWith(jsonMode, stdout, stderr, clierr.New(clierr.InvalidArgument, message).WithFix(fix))
}

// parseFlagSet parses a subcommand flag set.
//
// --help is a successful command: usage goes to stdout and the exit code is 0.
// Invalid flags remain usage errors: diagnostics and usage go to stderr, exit 2.
// Commands that declare --json and were invoked in JSON mode get the unified
// error envelope on stdout so stdout stays a single JSON document.
func parseFlagSet(flags *flag.FlagSet, args []string, stdout, stderr io.Writer) (bool, int) {
	flags.SetOutput(stderr)
	flags.Usage = func() {}
	command := registryCommandForUsage(flags.Name())
	if command == nil {
		return parseFlagSetLegacy(flags, args, stdout, stderr)
	}
	parsed, cliErr := cliflags.Parse(command, args)
	if cliErr != nil {
		return reportFlagParseError(flags, args, stdout, stderr, cliErr)
	}
	if parsed.Help {
		printFlagUsage(stdout, flags)
		return false, 0
	}
	for _, meta := range command.Flags {
		values := parsed.Values(meta.Name)
		if len(values) == 0 {
			continue
		}
		goName := strings.TrimPrefix(meta.Name, "--")
		if flags.Lookup(goName) == nil {
			return reportFlagParseError(flags, args, stdout, stderr,
				clierr.New(clierr.Internal, "flag not implemented: "+meta.Name))
		}
		for _, value := range values {
			if err := flags.Set(goName, value); err != nil {
				return reportFlagParseError(flags, args, stdout, stderr,
					clierr.New(clierr.InvalidArgument,
						fmt.Sprintf("invalid value for %s: %v", meta.Name, err)).
						WithFix("run `levier "+command.Path+" --help` for usage"))
			}
		}
	}
	positionalArgs := append([]string{"--"}, parsed.Positionals...)
	if err := flags.Parse(positionalArgs); err != nil {
		return reportFlagParseError(flags, args, stdout, stderr,
			clierr.New(clierr.InvalidArgument, err.Error()))
	}
	return true, 0
}

func reportFlagParseError(flags *flag.FlagSet, args []string, stdout, stderr io.Writer, cliErr *clierr.Error) (bool, int) {
	printFlagUsage(stderr, flags)
	if flags.Lookup("json") != nil && jsonRequested(args) {
		_ = render.JSONError(stdout, cliErr)
	} else {
		fmt.Fprintf(stderr, "error: %s (%s)\n", cliErr.Message, cliErr.Code)
	}
	return false, 2
}

// parseFlagSetLegacy is the fallback for synthetic FlagSets in tests that
// have no registry command metadata.
func parseFlagSetLegacy(flags *flag.FlagSet, args []string, stdout, stderr io.Writer) (bool, int) {
	if hasHelpToken(args) {
		printFlagUsage(stdout, flags)
		return false, 0
	}
	if message := argumentValidationError(flags, args); message != "" {
		printFlagUsage(stderr, flags)
		return false, 2
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printFlagUsage(stdout, flags)
			return false, 0
		}
		printFlagUsage(stderr, flags)
		return false, 2
	}
	return true, 0
}

// argumentValidationError enforces CLI-ARG-001 (no separated boolean values)
// and CLI-ARG-007 (--help=false is not help) before Go's flag package sees them.
func argumentValidationError(flags *flag.FlagSet, args []string) string {
	for index := 0; index < len(args); index++ {
		token := args[index]
		if token == "--" {
			break
		}
		if strings.HasPrefix(token, "--help=") || strings.HasPrefix(token, "-help=") || strings.HasPrefix(token, "-h=") {
			return "invalid boolean value for help flag: use -h or --help without a value"
		}
		if !strings.HasPrefix(token, "-") || token == "-" {
			continue
		}
		body := strings.TrimLeft(token, "-")
		name := body
		inline := ""
		hasInline := false
		if equals := strings.Index(body, "="); equals >= 0 {
			name = body[:equals]
			inline = body[equals+1:]
			hasInline = true
		}
		item := flags.Lookup(name)
		if item == nil || flagValueType(item.Value) != "bool" {
			continue
		}
		if hasInline {
			lower := strings.ToLower(inline)
			if lower != "true" && lower != "false" {
				return "invalid boolean value for " + token + ": use true or false"
			}
			continue
		}
		if index+1 < len(args) && isSeparatedBoolLiteral(args[index+1]) {
			return "flag " + token + " does not accept a separated value; use " + token + "=true|false"
		}
	}
	return ""
}

func isSeparatedBoolLiteral(value string) bool {
	switch strings.ToLower(value) {
	case "true", "false", "1", "0", "yes", "no":
		return true
	default:
		return false
	}
}

// hasHelpToken implements CLI-ARG-007: -h/--help before `--` wins over every
// other argument validation rule.
func hasHelpToken(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

// jsonRequested detects --json/--json=true before `--` so parse and preflight
// failures can still emit the JSON error envelope. --help takes precedence.
func jsonRequested(args []string) bool {
	requested := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "-h" || arg == "--help" {
			return false
		}
		if arg == "--json" {
			requested = true
			continue
		}
		if strings.HasPrefix(arg, "--json=") {
			value := strings.ToLower(strings.TrimPrefix(arg, "--json="))
			requested = value == "true"
		}
	}
	return requested
}

// splitArgs lets flags appear before or after positional arguments, which is
// how people type `levier run "hello" --runtime echo1`.
func splitArgs(args []string, valueFlags map[string]bool) ([]string, []string) {
	var flags []string
	var positionals []string
	afterDoubleDash := false
	for index := 0; index < len(args); index++ {
		item := args[index]
		if afterDoubleDash {
			positionals = append(positionals, item)
			continue
		}
		if item == "--" {
			afterDoubleDash = true
			continue
		}
		if !strings.HasPrefix(item, "-") {
			positionals = append(positionals, item)
			continue
		}
		flags = append(flags, item)
		name := strings.TrimLeft(item, "-")
		if equals := strings.Index(name, "="); equals >= 0 {
			name = name[:equals]
		}
		if valueFlags[name] && !strings.Contains(item, "=") && index+1 < len(args) {
			index++
			flags = append(flags, args[index])
		} else if !valueFlags[name] && !strings.Contains(item, "=") && index+1 < len(args) && isSeparatedBoolLiteral(args[index+1]) {
			// CLI-ARG-001: keep separated boolean literals in the flag slice so
			// parseFlagSet rejects them instead of turning them into positionals.
			index++
			flags = append(flags, args[index])
		}
	}
	return flags, positionals
}

func canonicalUsageName(name string) string {
	reg, err := registry.Default()
	if err != nil {
		return name
	}
	if command, ok := reg.Lookup(name); ok {
		return reg.Canonical(command).Path
	}
	if command, ok := reg.Lookup("admin " + name); ok {
		return reg.Canonical(command).Path
	}
	return name
}

func flagValueType(value flag.Value) string {
	switch fmt.Sprintf("%T", value) {
	case "*flag.boolValue":
		return "bool"
	case "*flag.intValue", "*flag.int64Value", "*flag.uintValue", "*flag.uint64Value":
		return "int"
	case "*flag.float64Value":
		return "number"
	case "*flag.durationValue":
		return "duration"
	case "*flag.stringValue":
		return "string"
	default:
		return "value"
	}
}

func registryCommandForUsage(name string) *registry.Command {
	reg, err := registry.Default()
	if err != nil {
		return nil
	}
	command, ok := reg.Lookup(name)
	if !ok {
		command, ok = reg.Lookup("admin " + name)
	}
	if !ok {
		return nil
	}
	return reg.Canonical(command)
}

func printFlagUsage(out io.Writer, flags *flag.FlagSet) {
	// Render static registry metadata only. Runtime-resolved defaults (profile,
	// environment, credentials) are never printed by help (CLI-ARG-011 /
	// CLI-ARG-012 / CLI-ARG-014 / CLI-SEC-001).
	if command := registryCommandForUsage(flags.Name()); command != nil {
		printRegistryUsage(out, command)
		return
	}
	fmt.Fprintf(out, "usage: levier %s [flags]\n\n", canonicalUsageName(flags.Name()))
	flags.VisitAll(func(item *flag.Flag) {
		name := item.Name
		if len(name) > 1 {
			name = "-" + name
		}
		name = "-" + name
		fmt.Fprintf(out, "  %s %s", name, flagValueType(item.Value))
		if item.Usage != "" {
			fmt.Fprintf(out, "  %s", item.Usage)
		}
		fmt.Fprintln(out)
	})
}

func printRegistryUsage(out io.Writer, command *registry.Command) {
	positionalSuffix := ""
	requiredFlags := []string{}
	for _, positional := range command.Positionals {
		label := positional.Name
		if positional.Min > 0 {
			label = "<" + label + ">"
			positionalSuffix += " " + label
		} else {
			positionalSuffix += " [" + label + "]"
		}
	}
	fmt.Fprintf(out, "usage: levier %s [flags]%s\n", command.Path, positionalSuffix)
	if command.Summary != "" {
		fmt.Fprintf(out, "\n%s\n", command.Summary)
	}
	if command.Destructive != "never" {
		fmt.Fprintf(out, "\nDestructive: %s", command.Destructive)
		if command.SupportsDryRun {
			fmt.Fprint(out, " (supports --dry-run)")
		}
		if command.SupportsYes {
			fmt.Fprint(out, " (requires --yes)")
		}
		fmt.Fprintln(out)
	} else if command.SupportsDryRun {
		fmt.Fprintln(out, "\nSupports --dry-run.")
	}
	if len(command.Positionals) > 0 {
		fmt.Fprintln(out, "\nArguments:")
		for _, positional := range command.Positionals {
			kind := "optional"
			if positional.Min > 0 {
				kind = "required"
			}
			if positional.Variadic {
				kind += ", variadic"
			}
			fmt.Fprintf(out, "  %s  %s\n", positional.Name, kind)
		}
	}
	if len(command.Flags) > 0 {
		fmt.Fprintln(out, "\nFlags:")
		for _, flag := range command.Flags {
			if flag.Required {
				requiredFlags = append(requiredFlags, flag.Name)
			}
			label := flag.Name
			if flag.Short != "" {
				label = flag.Short + ", " + label
			}
			valueType := flag.Type
			if valueType != "bool" {
				label += " <" + valueType + ">"
			}
			fmt.Fprintf(out, "  %s  %s", label, flag.Description)
			var annotations []string
			if flag.Required {
				annotations = append(annotations, "required")
			}
			if flag.Secret {
				annotations = append(annotations, "secret")
			} else if flag.StaticDefault != nil {
				annotations = append(annotations, fmt.Sprintf("default: %v", flag.StaticDefault))
			}
			if len(flag.EnumValues) > 0 {
				annotations = append(annotations, "values: "+strings.Join(flag.EnumValues, ","))
			}
			if flag.TimeoutScope != "" {
				annotations = append(annotations, "scope: "+flag.TimeoutScope)
			}
			if len(flag.Aliases) > 0 {
				annotations = append(annotations, "aliases: "+strings.Join(flag.Aliases, ","))
			}
			if len(flag.MutuallyExclusiveWith) > 0 {
				annotations = append(annotations, "excludes: "+strings.Join(flag.MutuallyExclusiveWith, ","))
			}
			if len(flag.DependsOn) > 0 {
				annotations = append(annotations, "requires: "+strings.Join(flag.DependsOn, ","))
			}
			if len(annotations) > 0 {
				fmt.Fprintf(out, " [%s]", strings.Join(annotations, "; "))
			}
			fmt.Fprintln(out)
		}
	}
	if len(requiredFlags) > 0 {
		fmt.Fprintf(out, "\nRequired flags: %s\n", strings.Join(requiredFlags, ", "))
	}
}
