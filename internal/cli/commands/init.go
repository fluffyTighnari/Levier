package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
)

type initResult struct {
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	Server      string `json:"server"`
	Runtime     string `json:"runtime"`
	Credentials string `json:"credentials,omitempty"`
	Guide       string `json:"guide,omitempty"`
	Created     bool   `json:"created"`
	Reused      bool   `json:"reused"`
}

// runInit is the golden-path App bootstrap. It hides credentials paths, admin
// tokens, and MCP flags behind project defaults.
func runInit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	nameFlag := flags.String("name", "", "App name (default: current directory)")
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	runtimeName := flags.String("runtime", defaultRuntimeValue(), "default runtime name")
	mcpRefs := flags.String("mcp-ref", "", "comma-separated MCP server names")
	rotate := flags.Bool("rotate", false, "replace a lost App key")
	force := flags.Bool("force", false, "overwrite an existing credentials file")
	yes := flags.Bool("yes", false, "confirm overwriting/rotating credentials")
	credentialsOut := flags.String("credentials-out", "", "credentials file path (use .levier/credentials.json for a portable project)")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	flagArgs, positionals := splitArgs(args, map[string]bool{
		"name": true, "server": true, "admin-token": true,
		"runtime": true, "mcp-ref": true, "timeout": true, "credentials-out": true,
	})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	name := strings.TrimSpace(*nameFlag)
	if len(positionals) > 0 {
		if name == "" {
			name = strings.TrimSpace(positionals[0])
		}
		if len(positionals) > 1 {
			return failUsage(*asJSON, stdout, stderr, "init", "unexpected argument: "+positionals[1], "")
		}
	}
	if name == "" {
		name = defaultAppNameValue()
	}
	if name == "" {
		workingDir, err := os.Getwd()
		if err == nil {
			name = filepath.Base(workingDir)
		}
	}
	name = safeAppName(name)
	if name == "" || name == "." {
		name = "my-app"
	}

	credentialsPath := strings.TrimSpace(*credentialsOut)
	if credentialsPath == "" {
		path, err := defaultCredentialsPath(name)
		if err != nil {
			return failUsage(*asJSON, stdout, stderr, "init", fmt.Sprintf("resolve credentials path: %v", err), "")
		}
		credentialsPath = path
	}
	credentialsPath = expandUserPath(credentialsPath)

	var existingCredentials *appCredentials
	if credentials, err := readCredentials(credentialsPath); err == nil {
		existingCredentials = &credentials
	} else if !os.IsNotExist(err) {
		return failWith(*asJSON, stdout, stderr, credentialsReadError(credentialsPath, err))
	}
	serverURL := resolveServer(strings.TrimSpace(*server), existingCredentials)

	if existingCredentials != nil {
		credentials := *existingCredentials
		if credentials.AppName != "" && credentials.AppName != name {
			return failUsage(*asJSON, stdout, stderr, "init",
				fmt.Sprintf("credentials already belong to %q: %s", credentials.AppName, credentialsPath),
				fmt.Sprintf("use --name %s or point LEVIER_CREDENTIALS at another file", credentials.AppName))
		}
		if !*force && !*rotate {
			if _, err := verifyAppKey(context.Background(), serverURL, credentials.AppID, credentials.APIKey, *timeout); err == nil {
				return saveInitResult(stdout, stderr, initResult{
					AppID:       credentials.AppID,
					AppName:     name,
					Server:      serverURL,
					Runtime:     *runtimeName,
					Credentials: credentialsPath,
					Reused:      true,
				}, *asJSON, *runtimeName, *mcpRefs)
			}
		}
	}

	if *adminToken == "" {
		resolved, tokenErr := resolveAdminToken(serverURL)
		if tokenErr != nil {
			return failWith(*asJSON, stdout, stderr, tokenErr)
		}
		*adminToken = resolved
	}
	if *adminToken == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.AuthRequired, "admin token is required to create the App").
				WithFix("set LEVIER_ADMIN_TOKEN, run `levier up` once, or pass --admin-token"))
	}
	if _, err := os.Stat(credentialsPath); err == nil && !*force && !*rotate {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("credentials already exist: %s", credentialsPath)).
				WithFix("recover the existing App key with: levier init --rotate --yes"))
	}
	if *force || *rotate {
		if ok, code := requireConfirmation(*yes, *asJSON, fmt.Sprintf("Overwrite or rotate credentials for %s?", name), stdout, stderr); !ok {
			return code
		}
	}
	if err := preflightCredentialsPath(credentialsPath); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("credentials path is not writable: %v", err)).
				WithFix("check directory permissions for "+filepath.Dir(credentialsPath)))
	}

	ctx := context.Background()
	client := newAPIClient(serverURL, *adminToken, *timeout)
	app, key, err := client.createApp(ctx, name, false, splitCSV(*mcpRefs))
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	created := key != ""
	if !created {
		if !*rotate {
			return failWith(*asJSON, stdout, stderr,
				clierr.New(clierr.ConfigError, fmt.Sprintf("app %q already exists (%s), but its key is not available", name, app.AppID)).
					WithFix("recover it with: levier init --rotate --yes"))
		}
		key, err = client.rotateAppKey(ctx, app.AppID)
		if err != nil {
			return reportAPIError(err, *asJSON, stdout, stderr)
		}
	}
	if key == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "server returned an empty app key"))
	}
	credentials := appCredentials{
		AppID:     app.AppID,
		AppName:   app.Name,
		APIKey:    key,
		Server:    serverURL,
		CreatedAt: app.CreatedAt,
	}
	if _, err := writeCredentials(credentialsPath, credentials, *force || *rotate); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write credentials: %v", err)).
				WithFix("check credentials path permissions"))
	}
	if _, err := verifyAppKey(ctx, serverURL, app.AppID, key, *timeout); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("credentials were written, but the app key could not be verified: %v", err)).
				WithFix("retry with: levier app check"))
	}
	return saveInitResult(stdout, stderr, initResult{
		AppID:       app.AppID,
		AppName:     app.Name,
		Server:      serverURL,
		Runtime:     *runtimeName,
		Credentials: credentialsPath,
		Created:     created,
	}, *asJSON, *runtimeName, *mcpRefs)
}

func saveInitResult(stdout, stderr io.Writer, result initResult, asJSON bool, runtimeName, mcpRefs string) int {
	profile := loadProfile()
	previous := profile
	profile.Server = result.Server
	profile.Credentials = result.Credentials
	if strings.TrimSpace(result.Credentials) != "" {
		if absolute, err := filepath.Abs(result.Credentials); err == nil {
			profile.Credentials = absolute
		}
	}
	profile.AppName = result.AppName
	profile.Runtime = runtimeName
	if value := strings.TrimSpace(mcpRefs); value != "" {
		profile.MCPRefs = value
	} else if value := strings.TrimSpace(envValue("LEVIER_APP_MCP_REFS")); value != "" {
		profile.MCPRefs = value
	}
	if profile.MiddlewareAddress == "" ||
		(!sameServerOrigin(profile.Server, previous.Server) &&
			profile.MiddlewareAddress == middlewareAddressFor(previous.Server)) {
		profile.MiddlewareAddress = middlewareAddressFor(result.Server)
	}
	profile = reconcileProfileTokens(previous, profile, false, false)
	if _, err := saveProfile(profile); err != nil {
		return failWith(asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("save profile: %v", err)).
				WithFix("check profile directory permissions"))
	}
	project := loadProjectConfig()
	project.AppID = result.AppID
	project.AppName = result.AppName
	project.Credentials = projectRelativePath(result.Credentials)
	project.Server = result.Server
	project.Runtime = runtimeName
	if value := strings.TrimSpace(mcpRefs); value != "" {
		project.MCPRefs = value
	}
	if err := saveProjectConfig(project); err != nil {
		fmt.Fprintf(stderr, "warning: could not write .levier.json: %v\n", err)
	}
	guidePath, err := ensureAppGuide(result.AppName, result.Credentials)
	if err != nil {
		return failWith(asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write %s: %v", guidePath, err)).
				WithFix("check project directory permissions"))
	}
	result.Guide = guidePath
	if asJSON {
		if err := render.JSONSuccess(stdout, result); err != nil {
			return 1
		}
		return 0
	}
	if result.Reused {
		fmt.Fprintf(stdout, "ready: %s (app already initialized)\n", result.AppName)
	} else {
		fmt.Fprintf(stdout, "ready: %s\n", result.AppName)
	}
	fmt.Fprintf(stdout, "app:     %s\n", result.AppID)
	fmt.Fprintf(stdout, "server:  %s\n", result.Server)
	if result.Guide != "" {
		fmt.Fprintf(stdout, "guide:   %s\n", result.Guide)
	}
	if strings.TrimSpace(result.Runtime) == "" {
		fmt.Fprintln(stdout, "runtime: (server default binding)")
	} else {
		fmt.Fprintf(stdout, "runtime: %s\n", result.Runtime)
	}
	fmt.Fprintln(stdout, "next:")
	fmt.Fprintln(stdout, "  levier dev            # serve this project's tools")
	if strings.TrimSpace(result.Runtime) != "" {
		fmt.Fprintln(stdout, `  levier run "hello"    # submit a run without flags`)
	} else {
		fmt.Fprintln(stdout, `  levier run "hello" --runtime echo1   # or set a default Runtime in the console`)
	}
	return 0
}

func isLoopbackServer(server string) bool {
	parsed, err := url.Parse(server)
	if err != nil {
		return false
	}
	return isLoopbackHost(parsed.Hostname())
}
