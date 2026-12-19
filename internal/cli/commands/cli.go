package commands

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/fluffyTighnari/levier/internal/cli/registry"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/platform/version"
)

const (
	cliSpecVersion          = "1.0"
	cliCommandSchemaVersion = 1
)

type versionInfo struct {
	Version              string `json:"version"`
	Commit               string `json:"commit"`
	Built                string `json:"built"`
	Go                   string `json:"go"`
	Platform             string `json:"platform"`
	SpecVersion          string `json:"spec_version"`
	CommandSchemaVersion int    `json:"command_schema_version"`
}

// Run is the L1 entry point for the levier command surface.
func Run(args []string, stdout, stderr io.Writer) int {
	return runCLI(args, stdout, stderr)
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	warnDeprecated(args, stderr)

	switch args[0] {
	case "version":
		return printVersion(args[1:], stdout, stderr)
	case "--version":
		return printVersion(args[1:], stdout, stderr)
	case "up":
		return runUp(args[1:], stdout, stderr)
	case "console":
		return runConsole(args[1:], stdout, stderr)
	case "runner":
		return runRunner(args[1:], stdout, stderr)
	case "down":
		return runDown(args[1:], stdout, stderr)
	case "logs":
		return runLogs(args[1:], stdout, stderr)
	case "ps":
		return runPS(args[1:], stdout, stderr)
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "dev":
		return runDev(args[1:], stdout, stderr)
	case "model":
		return runModel(args[1:], stdout, stderr)
	case "setup":
		return runSetup(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "status":
		return runStatus(args[1:], stdout, stderr)
	case "app":
		return runApp(args[1:], stdout, stderr)
	case "mcp":
		return runMCP(args[1:], stdout, stderr)
	case "run":
		return runRun(args[1:], stdout, stderr)
	case "runtime":
		return runRuntime(args[1:], stdout, stderr)
	case "stack":
		// Hidden compatibility; the public lifecycle is up/down/logs/ps.
		return runStack(args[1:], stdout, stderr)
	case "admin":
		return runAdmin(args[1:], stdout, stderr)
	// Compatibility aliases for deployment scripts and existing operators.
	case "ops":
		return runOps(args[1:], stdout, stderr)
	case "migrate":
		return runMigrate(args[1:], stdout, stderr)
	case "maintenance":
		return runMaintenance(args[1:], stdout, stderr)
	case "config":
		return runConfig(args[1:], stdout, stderr)
	case "daemon":
		return runDaemon(args[1:], stdout, stderr)
	case "describe":
		return runDescribe(args[1:], stdout, stderr)
	case "selfcheck":
		return runSelfcheck(args[1:], stdout, stderr)
	case "serve":
		return runServer(args[1:], stdout, stderr)
	case "help":
		return runHelp(args[1:], stdout, stderr)
	case "-h", "--help":
		printUsage(stdout)
		return 0
	}

	// Backward compatibility (CLI-CMD-017): `levier -config PATH` is only a
	// compatibility form of `levier serve --config PATH`. Other leading root
	// flags are usage errors.
	if args[0] == "-config" || args[0] == "--config" ||
		strings.HasPrefix(args[0], "-config=") || strings.HasPrefix(args[0], "--config=") {
		fmt.Fprintln(stderr, "warning: `levier -config/--config` is deprecated; use `levier serve --config` (remove_in: 3.0)")
		compatArgs := append([]string(nil), args...)
		if strings.HasPrefix(compatArgs[0], "-config") && !strings.HasPrefix(compatArgs[0], "--config") {
			compatArgs[0] = "-" + compatArgs[0]
		}
		return runServer(compatArgs, stdout, stderr)
	}
	if strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "unknown flag: %s\n\n", args[0])
		printUsage(stderr)
		return 2
	}

	fmt.Fprintf(stderr, "unknown command: %s\n\n", args[0])
	printUsage(stderr)
	return 2
}

func printVersion(args []string, stdout, stderr io.Writer) int {
	info := versionInfo{
		Version:              version.Version,
		Commit:               version.Commit,
		Built:                version.Built,
		Go:                   runtime.Version(),
		Platform:             runtime.GOOS + "/" + runtime.GOARCH,
		SpecVersion:          cliSpecVersion,
		CommandSchemaVersion: cliCommandSchemaVersion,
	}

	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "Print JSON")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "version", "unexpected argument: "+flags.Arg(0), "")
	}
	if *asJSON {
		if err := render.JSONSuccess(stdout, info); err != nil {
			fmt.Fprintf(stderr, "encode version: %v\n", err)
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "levier %s\n", info.Version)
	fmt.Fprintf(stdout, "commit: %s\n", info.Commit)
	fmt.Fprintf(stdout, "built: %s\n", info.Built)
	fmt.Fprintf(stdout, "go: %s\n", info.Go)
	fmt.Fprintf(stdout, "platform: %s\n", info.Platform)
	return 0
}

func warnDeprecated(args []string, stderr io.Writer) {
	reg, err := registry.Default()
	if err != nil {
		return
	}
	command, _ := reg.ResolveArgs(args)
	if command == nil || !command.Deprecated {
		return
	}
	replacement := ""
	if command.ReplacedBy != nil && strings.TrimSpace(*command.ReplacedBy) != "" {
		replacement = strings.TrimSpace(*command.ReplacedBy)
	} else if strings.TrimSpace(command.Target) != "" && command.Role == "alias" {
		replacement = strings.TrimSpace(command.Target)
	}
	message := fmt.Sprintf("warning: `levier %s` is deprecated", command.Path)
	if replacement != "" {
		message += "; use `levier " + replacement + "`"
	}
	if command.RemoveIn != nil && strings.TrimSpace(*command.RemoveIn) != "" {
		message += " (remove_in: " + strings.TrimSpace(*command.RemoveIn) + ")"
	}
	fmt.Fprintln(stderr, message)
}

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	if args[0] == "-h" || args[0] == "--help" {
		printHelpUsage(stdout)
		return 0
	}
	reg, err := registry.Default()
	if err != nil {
		fmt.Fprintf(stderr, "help unavailable: %v\n", err)
		return 1
	}
	path := strings.Join(args, " ")
	command, ok := reg.Lookup(path)
	var aliasPrefix *registry.Command
	if !ok {
		for index := len(args) - 1; index >= 1; index-- {
			prefix, found := reg.Lookup(strings.Join(args[:index], " "))
			if !found {
				continue
			}
			if prefix.Role == "alias" && strings.TrimSpace(prefix.Target) != "" {
				candidate := strings.TrimSpace(prefix.Target + " " + strings.Join(args[index:], " "))
				if resolved, resolvedOK := reg.Lookup(candidate); resolvedOK {
					command = resolved
					aliasPrefix = prefix
					ok = true
					break
				}
			}
		}
	}
	if !ok {
		fmt.Fprintf(stderr, "unknown help topic: %s\n\n", path)
		printUsage(stderr)
		return 2
	}
	if aliasPrefix != nil && aliasPrefix.Deprecated {
		note := fmt.Sprintf("note: %q is a deprecated alias of %q", aliasPrefix.Path, aliasPrefix.Target)
		if aliasPrefix.RemoveIn != nil && strings.TrimSpace(*aliasPrefix.RemoveIn) != "" {
			note += " (remove_in: " + strings.TrimSpace(*aliasPrefix.RemoveIn) + ")"
		}
		fmt.Fprintln(stdout, note)
	}
	if command.Deprecated {
		note := fmt.Sprintf("note: %q is deprecated", command.Path)
		target := ""
		if command.Role == "alias" && strings.TrimSpace(command.Target) != "" {
			target = command.Target
			note = fmt.Sprintf("note: %q is a deprecated alias of %q", command.Path, target)
		} else if command.ReplacedBy != nil && strings.TrimSpace(*command.ReplacedBy) != "" {
			note = fmt.Sprintf("note: %q is deprecated; use %q", command.Path, strings.TrimSpace(*command.ReplacedBy))
		}
		if command.RemoveIn != nil && strings.TrimSpace(*command.RemoveIn) != "" {
			note += " (remove_in: " + strings.TrimSpace(*command.RemoveIn) + ")"
		}
		fmt.Fprintln(stdout, note)
	}
	canonical := reg.Canonical(command)
	if canonical.Path == "help" {
		printHelpUsage(stdout)
		return 0
	}
	return runCLI(append(strings.Fields(canonical.Path), "--help"), stdout, stderr)
}

func printHelpUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: levier help [command path...]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Show help for a registered command path (supports multi-word paths).")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Examples:")
	fmt.Fprintln(out, "  levier help admin migrate up")
	fmt.Fprintln(out, "  levier help run")
	fmt.Fprintln(out, "  levier admin migrate up --help")
}

func printUsage(out io.Writer) {
	fmt.Fprintln(out, "levier — run your agent, not your infrastructure")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Start:")
	fmt.Fprintln(out, "  levier up                     start the local Levier stack")
	fmt.Fprintln(out, "  levier console                serve the web console on a separate port")
	fmt.Fprintln(out, "  levier runner                 supervise locally approved App/Runtime specs")
	fmt.Fprintln(out, "  levier runner approve REV     approve a revision on this host")
	fmt.Fprintln(out, "  levier runner service ...     install/query the runner as an OS service")
	fmt.Fprintln(out, "  levier init [name]            connect this project (defaults: current directory)")
	fmt.Fprintln(out, "  levier model connect --url URL --key KEY --model MODEL")
	fmt.Fprintln(out, "  levier dev                    serve tools from ./app.py")
	fmt.Fprintln(out, "  levier run \"prompt\"           submit a Run and watch it")
	fmt.Fprintln(out, "  levier runtime init           create ./runtime.py")
	fmt.Fprintln(out, "  levier runtime start          serve ./runtime.py")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Observe:")
	fmt.Fprintln(out, "  levier status                 health, runtimes, apps")
	fmt.Fprintln(out, "  levier run show RUN_ID        inspect one Run")
	fmt.Fprintln(out, "  levier logs [--follow]        stack logs")
	fmt.Fprintln(out, "  levier down                   stop the local stack")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Advanced commands remain available: app (internal), mcp, admin, serve.")
	fmt.Fprintln(out, "Compatibility commands remain available; run `levier help <command>` for details.")
}
