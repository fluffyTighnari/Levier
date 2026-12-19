package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/runtime/daemoncheck"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
)

func runDaemon(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printDaemonUsage(stdout)
		return 0
	}
	switch args[0] {
	case "check":
		return runDaemonCheck(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printDaemonUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown daemon command: %s\n\n", args[0])
		printDaemonUsage(stderr)
		return 2
	}
}

func printDaemonUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier admin daemon check [flags]")
	fmt.Fprintln(out)
	printDaemonCheckUsage(out)
}

func printDaemonCheckUsage(out io.Writer) {
	fmt.Fprintln(out, "usage: levier admin daemon check [flags]")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "flags:")
	fmt.Fprintln(out, "  --grpc addr        Levier gRPC address (default 127.0.0.1:3522)")
	fmt.Fprintln(out, "  --server url       Levier HTTP address (default http://127.0.0.1:3520)")
	fmt.Fprintln(out, "  --daemon-id id     pre-provisioned daemon id (default daemon-local-1)")
	fmt.Fprintln(out, "  --token token      daemon auth token (alias --daemon-token)")
	fmt.Fprintln(out, "  --daemon-token tok daemon auth token (or LEVIER_DAEMON_TOKEN)")
	fmt.Fprintln(out, "  --daemon-token-file path  file containing the daemon token")
	fmt.Fprintln(out, "  --admin-token tok  admin token for app bootstrap")
	fmt.Fprintln(out, "  --config path      control-plane YAML for token fallback")
	fmt.Fprintln(out, "  --runtime name     runtime name to advertise (default echo1)")
	fmt.Fprintln(out, "  --timeout duration overall step timeout budget (default 30s)")
	fmt.Fprintln(out, "  --json             print JSON")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Protocol conformance check: creates a temporary App and Run.")
	fmt.Fprintln(out, "Use a pre-provisioned daemon id and token, not a live harness id.")
}

func runDaemonCheck(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("daemon check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	cfg := daemoncheck.Config{}
	flags.StringVar(&cfg.GRPCAddr, "grpc", envOr("LEVIER_GRPC", "127.0.0.1:3522"), "Levier gRPC address")
	flags.StringVar(&cfg.HTTPURL, "server", defaultServerValue(), "Levier HTTP address")
	flags.StringVar(&cfg.DaemonID, "daemon-id", envOr("LEVIER_DAEMON_ID", "daemon-local-1"), "pre-provisioned daemon id")
	flags.StringVar(&cfg.Token, "token", "", "daemon auth token (or LEVIER_DAEMON_TOKEN)")
	daemonToken := flags.String("daemon-token", "", "alias for --token")
	daemonTokenFile := flags.String("daemon-token-file", "", "file containing the daemon token")
	flags.StringVar(&cfg.AdminToken, "admin-token", "", "admin token for app bootstrap (or LEVIER_ADMIN_TOKEN / profile)")
	flags.StringVar(&cfg.RuntimeName, "runtime", "echo1", "runtime name to advertise")
	configPath := flags.String("config", "", "control-plane YAML for daemon token/admin token fallback")
	flags.DurationVar(&cfg.Timeout, "timeout", 30*time.Second, "per-step timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "admin daemon check", "unexpected argument: "+flags.Arg(0), "")
	}
	if strings.TrimSpace(cfg.Token) == "" && strings.TrimSpace(*daemonToken) != "" {
		cfg.Token = strings.TrimSpace(*daemonToken)
	}
	if strings.TrimSpace(*daemonTokenFile) != "" {
		if strings.TrimSpace(cfg.Token) != "" {
			return failWith(*asJSON, stdout, stderr,
				clierr.New(clierr.InvalidArgument, "daemon check: --token and --daemon-token-file are mutually exclusive").
					WithFix("pass either --daemon-token or --daemon-token-file"))
		}
		value, err := readTokenFile(*daemonTokenFile)
		if err != nil {
			return failWith(*asJSON, stdout, stderr,
				clierr.New(clierr.ConfigError, fmt.Sprintf("daemon check: %v", err)).
					WithFix("check --daemon-token-file path and permissions (0600 on POSIX)"))
		}
		cfg.Token = value
	}
	if strings.TrimSpace(cfg.Token) == "" {
		cfg.Token = strings.TrimSpace(envValue("LEVIER_DAEMON_TOKEN"))
	}
	if strings.TrimSpace(cfg.GRPCAddr) == "" {
		cfg.GRPCAddr = envOr("LEVIER_GRPC", "127.0.0.1:3522")
	}
	if strings.TrimSpace(cfg.HTTPURL) == "" {
		cfg.HTTPURL = defaultServerValue()
	}
	if strings.TrimSpace(cfg.AdminToken) == "" {
		token, tokenErr := resolveAdminToken(cfg.HTTPURL)
		if tokenErr != nil {
			return failWith(*asJSON, stdout, stderr, tokenErr)
		}
		cfg.AdminToken = token
	}
	if strings.TrimSpace(cfg.DaemonID) == "" {
		cfg.DaemonID = envOr("LEVIER_DAEMON_ID", "daemon-local-1")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		token, tokenErr := daemonTokenFromConfig(*configPath, cfg.DaemonID)
		if tokenErr != nil {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON, tokenErr)
		}
		cfg.Token = token
	}
	if strings.TrimSpace(cfg.AdminToken) == "" {
		token, tokenErr := adminTokenFromConfig(*configPath)
		if tokenErr != nil {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON, tokenErr)
		}
		cfg.AdminToken = token
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON,
			clierr.New(clierr.AuthRequired, "daemon token is required").
				WithFix("pass --daemon-token/--daemon-token-file, set LEVIER_DAEMON_TOKEN, or declare grpc.daemon_tokens in --config"))
	}
	if strings.TrimSpace(cfg.AdminToken) == "" {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON,
			clierr.New(clierr.AuthRequired, "admin token is required").
				WithFix("pass --admin-token, set LEVIER_ADMIN_TOKEN, or declare http.admin_token in --config"))
	}

	checks, err := daemoncheck.Run(cfg)
	result := struct {
		OK     bool              `json:"ok"`
		Checks map[string]string `json:"checks"`
	}{OK: err == nil, Checks: checks}
	if err != nil {
		code := daemonCheckExitCode(err)
		if *asJSON {
			return render.Failure(render.Streams{Out: stdout, Err: stderr}, true, daemonCheckFailure(err, code))
		}
	} else if *asJSON {
		if err := render.JSONSuccess(stdout, result); err != nil {
			fmt.Fprintf(stderr, "encode daemon check: %v\n", err)
			return 1
		}
	} else {
		keys := make([]string, 0, len(checks))
		for key := range checks {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for index, key := range keys {
			fmt.Fprintf(stdout, "[%d/%d] %-16s %s\n", index+1, len(keys), key, checks[key])
		}
		if err != nil {
			fmt.Fprintf(stderr, "daemon check: FAIL: %v\n", err)
		} else {
			fmt.Fprintln(stdout, "daemon check: PASS")
		}
	}
	if err != nil {
		return daemonCheckExitCode(err)
	}
	return 0
}

func daemonCheckFailure(err error, exitCode int) *clierr.Error {
	var cliErr *clierr.Error
	switch exitCode {
	case 2:
		cliErr = clierr.New(clierr.InvalidArgument, "daemon check rejected the arguments")
	case 3:
		cliErr = clierr.New(clierr.AuthRequired, "daemon check authentication failed")
	case 4:
		cliErr = clierr.New(clierr.UpstreamError, "daemon check could not reach the control plane").WithRetryable(true)
	case 5:
		cliErr = clierr.New(clierr.Conflict, "daemon check precondition or id conflict")
	default:
		cliErr = clierr.New(clierr.CheckFailed, "daemon check failed")
	}
	var httpErr *daemoncheck.HTTPError
	if errors.As(err, &httpErr) && httpErr.Status != 0 {
		cliErr.WithDetail("http_status", httpErr.Status)
	}
	switch grpcstatus.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied:
		cliErr.WithDetail("grpc_code", grpcstatus.Code(err).String())
	case codes.Unavailable, codes.DeadlineExceeded:
		cliErr.WithDetail("grpc_code", grpcstatus.Code(err).String())
	case codes.AlreadyExists, codes.FailedPrecondition:
		cliErr.WithDetail("grpc_code", grpcstatus.Code(err).String())
	}
	return cliErr.WithFix("check --server, --grpc, daemon id/token, and control-plane logs")
}

func daemonCheckExitCode(err error) int {
	var httpErr *daemoncheck.HTTPError
	if errors.As(err, &httpErr) {
		if httpErr.Status == 0 {
			return 4
		}
		return exitCodeForStatus(httpErr.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return 4
	}
	switch grpcstatus.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied:
		return 3
	case codes.Unavailable, codes.DeadlineExceeded:
		return 4
	case codes.AlreadyExists, codes.FailedPrecondition:
		return 5
	default:
		return 1
	}
}
