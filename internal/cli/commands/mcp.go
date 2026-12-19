package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

func runMCP(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printMCPUsage(stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runMCPList(args[1:], stdout, stderr)
	case "add", "update":
		return runMCPUpsert(args[1:], stdout, stderr)
	case "remove", "delete":
		return runMCPRemove(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printMCPUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown mcp command: %s\n\n", args[0])
		printMCPUsage(stderr)
		return 2
	}
}

func printMCPUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier mcp list [--json]")
	fmt.Fprintln(out, "  levier mcp add --name <name> --transport stdio|sse|streamable_http --config-file <json> [--allowed-tools a,b]")
	fmt.Fprintln(out, "  levier mcp remove --name <name> --yes [--force]")
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "MCP mutations require an Admin token.")
}

func mcpFlagSet(name string) (*flag.FlagSet, *string, *string, *time.Duration, *bool) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	return flags, server, adminToken, timeout, asJSON
}

func runMCPList(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := mcpFlagSet("mcp list")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "mcp list", "unexpected argument: "+flags.Arg(0), "")
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	servers, err := client.listMCPServers(context.Background())
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, map[string]any{"servers": servers}, stderr)
	}
	if len(servers) == 0 {
		fmt.Fprintln(stdout, "no MCP servers")
		return 0
	}
	fmt.Fprintf(stdout, "%-20s %-18s %s\n", "name", "transport", "secret_refs")
	for _, server := range servers {
		fmt.Fprintf(stdout, "%-20s %-18s %s\n", server.Name, server.Transport, strings.Join(server.SecretRefs, ", "))
	}
	return 0
}

func runMCPUpsert(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := mcpFlagSet("mcp add")
	name := flags.String("name", "", "MCP server name")
	transport := flags.String("transport", "stdio", "stdio, sse, or streamable_http")
	configFile := flags.String("config-file", "", "JSON config file")
	allowed := flags.String("allowed-tools", "", "comma-separated allowed tools")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "mcp add", "unexpected argument: "+flags.Arg(0), "")
	}
	if *name == "" || *configFile == "" {
		return failUsage(*asJSON, stdout, stderr, "mcp add", "mcp name and --config-file are required", "pass --name <server> --config-file <json>")
	}
	data, err := os.ReadFile(*configFile)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("read MCP config: %v", err)).
				WithFix("check --config-file path"))
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("MCP config must be a JSON object: %v", err)).
				WithFix("provide a JSON object in --config-file"))
	}
	payload := map[string]any{
		"name":          *name,
		"transport":     *transport,
		"config":        config,
		"allowed_tools": splitCSV(*allowed),
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	view, err := client.upsertMCPServer(context.Background(), payload)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, view, stderr)
	}
	fmt.Fprintf(stdout, "MCP server saved: %s (%s)\n", view.Name, view.Transport)
	return 0
}

func runMCPRemove(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := mcpFlagSet("mcp remove")
	name := flags.String("name", "", "MCP server name")
	yes := flags.Bool("yes", false, "confirm removal")
	force := flags.Bool("force", false, "also remove App references")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "mcp remove", "unexpected argument: "+flags.Arg(0), "")
	}
	if *name == "" {
		return failUsage(*asJSON, stdout, stderr, "mcp remove", "mcp name is required", "pass --name <server>")
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	if ok, confirmationCode := requireConfirmation(*yes, *asJSON, fmt.Sprintf("Remove MCP server %s?", *name), stdout, stderr); !ok {
		return confirmationCode
	}
	if err := client.deleteMCPServer(context.Background(), *name, *force); err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, map[string]any{"status": "deleted", "name": *name}, stderr)
	}
	fmt.Fprintf(stdout, "MCP server removed: %s\n", *name)
	return 0
}
