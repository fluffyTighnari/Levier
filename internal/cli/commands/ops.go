package commands

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
)

func runOps(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printOpsUsage(stdout)
		return 0
	}
	switch args[0] {
	case "runs":
		return runOpsRuns(args[1:], stdout, stderr)
	case "daemons":
		return runOpsDaemons(args[1:], stdout, stderr)
	case "tasks":
		return runOpsTasks(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printOpsUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown ops command: %s\n\n", args[0])
		printOpsUsage(stderr)
		return 2
	}
}

func printOpsUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier admin ops runs list [--status status] [--app-id id] [--daemon-id id]")
	fmt.Fprintln(out, "  levier admin ops runs show --run-id id")
	fmt.Fprintln(out, "  levier admin ops runs cancel --run-id id --reason text --yes")
	fmt.Fprintln(out, "  levier admin ops daemons")
	fmt.Fprintln(out, "  levier admin ops tasks [--status DEAD] [--type RUN_DISPATCH] [--run-id id]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "All ops commands require an Admin token.")
}

func opsAdminClient(server, token string, timeout time.Duration) (*apiClient, *clierr.Error) {
	resolved := resolveServer(server, nil)
	if token == "" {
		value, tokenErr := resolveAdminToken(resolved)
		if tokenErr != nil {
			return nil, tokenErr
		}
		token = value
	}
	if token == "" {
		return nil, clierr.New(clierr.AuthRequired, "admin token is required").
			WithFix("pass --admin-token, set LEVIER_ADMIN_TOKEN, or configure profile admin_token for this server")
	}
	return newAPIClient(resolved, token, timeout), nil
}

func parseOpsFlagSet(name string, flags *flag.FlagSet, args []string, stdout, stderr io.Writer) (bool, int) {
	ok, code := parseFlagSet(flags, args, stdout, stderr)
	if !ok {
		return false, code
	}
	if flags.NArg() > 0 {
		message := fmt.Sprintf("%s: unexpected argument: %s", name, flags.Arg(0))
		if flags.Lookup("json") != nil && flags.Lookup("json").Value.String() == "true" {
			_ = render.JSONError(stdout, clierr.New(clierr.InvalidArgument, message).
				WithFix("run `levier "+name+" --help` for usage"))
			return false, 2
		}
		fmt.Fprintf(stderr, "%s\n\n", message)
		printOpsUsage(stderr)
		return false, 2
	}
	return true, 0
}
