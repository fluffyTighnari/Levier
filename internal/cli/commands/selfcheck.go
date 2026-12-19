// Levier — hop-by-hop self-check command.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/ops/selfcheck"
)

func runSelfcheck(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("selfcheck", flag.ContinueOnError)
	configPath := flags.String("config", controlConfigValue(), "path to YAML configuration")
	server := flags.String("server", defaultServerValue(), "Levier HTTP address")
	grpcAddr := flags.String("grpc", envOr("LEVIER_GRPC", "127.0.0.1:3522"), "Levier gRPC address")
	adminToken := flags.String("admin-token", "", "admin token (or LEVIER_ADMIN_TOKEN)")
	adminTokenFile := flags.String("admin-token-file", "", "file containing the admin token")
	credentials := flags.String("credentials", defaultCredentialsValue(), "optional App credentials file")
	daemonID := flags.String("daemon-id", "", "daemon id for --deep (default LEVIER_DAEMON_ID or daemon-local-1)")
	daemonToken := flags.String("daemon-token", "", "daemon token for --deep (or LEVIER_DAEMON_TOKEN)")
	daemonTokenFile := flags.String("daemon-token-file", "", "file containing the daemon token for --deep")
	mcpSocket := flags.String("mcp-socket", defaultMCPSocketValue(), "MCP runtime socket for --deep")
	runtimeName := flags.String("runtime", "echo1", "runtime name for --deep")
	timeout := flags.Duration("timeout", 5*time.Second, "per-hop timeout")
	deep := flags.Bool("deep", false, "run active daemon protocol checks")
	asJSON := flags.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "selfcheck", "unexpected argument: "+flags.Arg(0), "")
	}
	fail := func(err *clierr.Error) int {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON, err)
	}
	if strings.TrimSpace(*adminToken) != "" && strings.TrimSpace(*adminTokenFile) != "" {
		return fail(clierr.New(clierr.InvalidArgument, "--admin-token and --admin-token-file are mutually exclusive").
			WithFix("pass either --admin-token or --admin-token-file"))
	}
	if strings.TrimSpace(*daemonToken) != "" && strings.TrimSpace(*daemonTokenFile) != "" {
		return fail(clierr.New(clierr.InvalidArgument, "--daemon-token and --daemon-token-file are mutually exclusive").
			WithFix("pass either --daemon-token or --daemon-token-file"))
	}
	if filePath := strings.TrimSpace(*adminTokenFile); filePath != "" {
		value, err := readTokenFile(filePath)
		if err != nil {
			return fail(clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check --admin-token-file path and permissions (0600 on POSIX)"))
		}
		*adminToken = value
	}
	if filePath := strings.TrimSpace(*daemonTokenFile); filePath != "" {
		value, err := readTokenFile(filePath)
		if err != nil {
			return fail(clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check --daemon-token-file path and permissions (0600 on POSIX)"))
		}
		*daemonToken = value
	}
	*configPath = expandUserPath(*configPath)
	*daemonID = strings.TrimSpace(*daemonID)
	if *daemonID == "" {
		*daemonID = envOr("LEVIER_DAEMON_ID", "daemon-local-1")
	}
	if *adminToken == "" {
		resolved, tokenErr := resolveAdminToken(*server)
		if tokenErr != nil {
			return fail(tokenErr)
		}
		*adminToken = resolved
	}
	if *adminToken == "" {
		token, tokenErr := adminTokenFromConfig(*configPath)
		if tokenErr != nil {
			return fail(tokenErr)
		}
		*adminToken = token
	}
	if *daemonToken == "" {
		*daemonToken = strings.TrimSpace(envValue("LEVIER_DAEMON_TOKEN"))
	}
	if *daemonToken == "" {
		token, tokenErr := daemonTokenFromConfig(*configPath, *daemonID)
		if tokenErr != nil {
			return fail(tokenErr)
		}
		*daemonToken = token
	}
	if *deep && strings.TrimSpace(*daemonToken) == "" {
		return fail(clierr.New(clierr.AuthRequired, "daemon token is required for --deep").
			WithFix("pass --daemon-token/--daemon-token-file, set LEVIER_DAEMON_TOKEN, or declare grpc.daemon_tokens in --config"))
	}
	if *deep && strings.TrimSpace(*adminToken) == "" {
		return fail(clierr.New(clierr.AuthRequired, "admin token is required for --deep").
			WithFix("pass --admin-token/--admin-token-file, set LEVIER_ADMIN_TOKEN, or declare http.admin_token in --config"))
	}

	report := selfcheck.Run(selfcheck.Options{
		ConfigPath:  *configPath,
		Server:      *server,
		GRPCAddr:    *grpcAddr,
		AdminToken:  *adminToken,
		Credentials: *credentials,
		DaemonID:    *daemonID,
		DaemonToken: *daemonToken,
		RuntimeName: *runtimeName,
		MCPSocket:   *mcpSocket,
		Timeout:     *timeout,
		Deep:        *deep,
	})

	failureExit := 0
	var failed []string
	for _, hop := range report.Hops {
		if hop.Status != selfcheck.StatusFail {
			continue
		}
		failed = append(failed, hop.Name)
		code := classifyCheckMessage(hop.Message)
		switch hop.Name {
		case "config":
			code = 2
		case "database":
			code = 4
		case "app credentials", "admin auth":
			if code == 1 {
				code = 3
			}
		}
		failureExit = mergeCheckExit(failureExit, code)
	}
	if !report.OK {
		cliErr := checkFailureError(failureExit, checkFailureMessage("selfcheck failed", failed), failed)
		if *asJSON {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, true, cliErr)
		}
	}
	if *asJSON {
		if err := render.JSONSuccess(stdout, report); err != nil {
			fmt.Fprintf(stderr, "encode selfcheck: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "selfcheck: %s\n", report.Server)
		for index, hop := range report.Hops {
			fmt.Fprintf(stdout, "[%d/%d] %-22s %s", index+1, len(report.Hops), hop.Name, hop.Status)
			if hop.Message != "" {
				fmt.Fprintf(stdout, "  %s", hop.Message)
			}
			fmt.Fprintln(stdout)
			if hop.Status == selfcheck.StatusFail && hop.Fix != "" {
				fmt.Fprintf(stdout, "      fix: %s\n", hop.Fix)
			}
		}
		if report.OK {
			fmt.Fprintln(stdout, "selfcheck: PASS")
		} else {
			fmt.Fprintln(stdout, "selfcheck: FAIL")
		}
	}
	if !report.OK {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, false,
			checkFailureError(failureExit, checkFailureMessage("selfcheck failed", failed), failed))
	}
	return 0
}

func printSelfcheckUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: levier admin selfcheck [flags]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "flags:")
	fmt.Fprintln(out, "  --config path       YAML control-plane config")
	fmt.Fprintln(out, "  --server url        Levier HTTP address (default http://127.0.0.1:3520)")
	fmt.Fprintln(out, "  --grpc addr         Levier gRPC address (default 127.0.0.1:3522)")
	fmt.Fprintln(out, "  --admin-token tok   admin token for admin check")
	fmt.Fprintln(out, "  --admin-token-file path  file containing the admin token")
	fmt.Fprintln(out, "  --credentials path  optional App credentials for App check")
	fmt.Fprintln(out, "  --daemon-id id      daemon id for --deep")
	fmt.Fprintln(out, "  --daemon-token tok  daemon token for --deep")
	fmt.Fprintln(out, "  --daemon-token-file path  file containing the daemon token for --deep")
	fmt.Fprintln(out, "  --mcp-socket path   MCP runtime socket for --deep")
	fmt.Fprintln(out, "  --runtime name      runtime name for --deep (default echo1)")
	fmt.Fprintln(out, "  --timeout duration  per-hop timeout (default 5s)")
	fmt.Fprintln(out, "  --deep              enable active daemon protocol checks")
	fmt.Fprintln(out, "  --json              print JSON")
}
