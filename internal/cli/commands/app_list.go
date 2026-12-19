package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
)

type appListResult struct {
	Apps []appView `json:"apps"`
}

func runAppList(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("app list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "app list", "unexpected argument: "+flags.Arg(0), "levier app list --help")
	}
	admin := *adminToken
	if admin == "" {
		resolved, tokenErr := resolveAdminToken(resolveServer(*server, nil))
		if tokenErr != nil {
			return failWith(*asJSON, stdout, stderr, tokenErr)
		}
		admin = resolved
	}
	if admin == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.AuthRequired, "admin token is required").
				WithFix("pass --admin-token, set LEVIER_ADMIN_TOKEN, or configure profile admin_token for this server"))
	}

	client := newAPIClient(resolveServer(*server, nil), admin, *timeout)
	apps, err := client.listApps(context.Background())
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	result := appListResult{Apps: apps}
	if *asJSON {
		if err := render.JSONSuccess(stdout, result); err != nil {
			fmt.Fprintf(stderr, "encode app list: %v\n", err)
			return 1
		}
		return 0
	}
	if len(apps) == 0 {
		fmt.Fprintln(stdout, "no apps")
		return 0
	}
	fmt.Fprintf(stdout, "%-24s %-24s %-10s %s\n", "app_id", "name", "status", "created_at")
	for _, app := range apps {
		fmt.Fprintf(stdout, "%-24s %-24s %-10s %s\n", app.AppID, app.Name, app.Status, app.CreatedAt)
	}
	return 0
}
