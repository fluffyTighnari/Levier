package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/ops/appproject"
)

type appInitResult struct {
	AppID             string `json:"app_id"`
	AppName           string `json:"app_name"`
	Server            string `json:"server,omitempty"`
	Credentials       string `json:"credentials"`
	Guide             string `json:"guide,omitempty"`
	TemplateFile      string `json:"template_file,omitempty"`
	CredentialVersion int    `json:"credential_version,omitempty"`
	KeyFingerprint    string `json:"key_fingerprint,omitempty"`
	Created           bool   `json:"created"`
	Rotated           bool   `json:"rotated"`
	Backup            string `json:"backup,omitempty"`
}

type appShowResult struct {
	appView
	Credentials         string `json:"credentials"`
	CredentialVersion   int    `json:"credential_version"`
	Server              string `json:"server"`
	KeyFingerprint      string `json:"key_fingerprint"`
	CredentialCreatedAt string `json:"credential_created_at,omitempty"`
	CredentialUpdatedAt string `json:"credential_updated_at,omitempty"`
}

func runApp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printAppUsage(stdout)
		return 0
	}
	switch args[0] {
	case "init":
		return runAppInit(args[1:], stdout, stderr)
	case "show":
		return runAppShow(args[1:], stdout, stderr)
	case "check":
		return runAppCheck(args[1:], stdout, stderr)
	case "list":
		return runAppList(args[1:], stdout, stderr)
	case "rotate-key":
		return runAppRotateKey(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printAppUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown app command: %s\n\n", args[0])
		printAppUsage(stderr)
		return 2
	}
}

func printAppUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier app init --name <app> [--credentials-out path] [--mcp-ref name,name] [--template fastapi-bridge]")
	fmt.Fprintln(out, "  levier app init --name <app> --credentials-out path --rotate --yes   # recover lost credentials")
	fmt.Fprintln(out, "  levier app show --credentials path")
	fmt.Fprintln(out, "  levier app check --credentials path")
	fmt.Fprintln(out, "  levier app rotate-key --credentials path --yes")
	fmt.Fprintln(out, "  levier app list [--admin-token token]")
}

func runAppInit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("app init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	nameFlag := flags.String("name", envValue("LEVIER_APP_NAME"), "App name")
	credentialsFlag := flags.String("credentials-out", "", "credentials output path")
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	rotate := flags.Bool("rotate", false, "recover/rotate the key if the App already exists")
	yes := flags.Bool("yes", false, "confirm rotation")
	force := flags.Bool("force", false, "overwrite an existing credentials file")
	mcpRefs := flags.String("mcp-ref", "", "comma-separated MCP server names")
	template := flags.String("template", "", "optional App scaffold template: fastapi-bridge")
	dryRun := flags.Bool("dry-run", false, "show what would happen")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	dryRunSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "dry-run" {
			dryRunSet = true
		}
	})
	if err := render.ValidateDryRunYes(dryRunSet, *dryRun, *yes); err != nil {
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON, err)
	}
	templateName := strings.ToLower(strings.TrimSpace(*template))
	if templateName != "" && templateName != "fastapi-bridge" {
		return failUsage(*asJSON, stdout, stderr, "app init",
			fmt.Sprintf("unknown app template %q; use fastapi-bridge", *template), "use --template fastapi-bridge")
	}

	name := *nameFlag
	if name == "" {
		return failUsage(*asJSON, stdout, stderr, "app init", "app name is required", "pass --name <app> or set LEVIER_APP_NAME")
	}
	credentialsPath := *credentialsFlag
	if credentialsPath == "" {
		path, err := defaultCredentialsPath(name)
		if err != nil {
			return failUsage(*asJSON, stdout, stderr, "app init", fmt.Sprintf("resolve credentials path: %v", err), "")
		}
		credentialsPath = path
	}
	credentialsPath = expandUserPath(credentialsPath)
	serverURL := resolveServer(*server, nil)
	if *dryRun {
		result := appInitResult{AppName: name, Server: serverURL, Credentials: credentialsPath, Guide: appproject.GuideFilename}
		if templateName != "" {
			result.TemplateFile = appproject.BridgeFilename
		}
		return writeAppInitResult(stdout, result, *asJSON, true)
	}
	admin := *adminToken
	if admin == "" {
		resolved, tokenErr := resolveAdminToken(serverURL)
		if tokenErr != nil {
			return failWith(*asJSON, stdout, stderr, tokenErr)
		}
		admin = resolved
	}
	if admin == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.AuthRequired, "admin token is required").
				WithFix("pass --admin-token or set LEVIER_ADMIN_TOKEN"))
	}

	if _, err := os.Stat(credentialsPath); err == nil && !*force && !*rotate {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("credentials already exist: %s", credentialsPath)).
				WithFix("pass --force --yes to overwrite or --rotate --yes to recover"))
	}
	if (*force || *rotate) && !*dryRun {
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
	client := newAPIClient(serverURL, admin, *timeout)
	app, key, err := client.createApp(ctx, name, false, splitCSV(*mcpRefs))
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}

	created := key != ""
	rotated := false
	if !created {
		if !*rotate {
			guidePath, guideErr := ensureAppGuide(app.Name, credentialsPath)
			if guideErr != nil {
				return failWith(*asJSON, stdout, stderr,
					clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write %s: %v", guidePath, guideErr)).
						WithFix("check project directory permissions"))
			}
			result := appInitResult{AppID: app.AppID, AppName: app.Name, Server: serverURL, Credentials: credentialsPath, Guide: guidePath}
			if err := applyAppTemplate(&result, templateName); err != nil {
				return failWith(*asJSON, stdout, stderr,
					clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write %s: %v", appproject.BridgeFilename, err)).
						WithFix("check project directory permissions"))
			}
			if *asJSON {
				return writeAppInitResult(stdout, result, true, false)
			}
			fmt.Fprintf(stdout, "app exists: %s\n", app.AppID)
			if _, statErr := os.Stat(credentialsPath); statErr != nil {
				fmt.Fprintln(stdout, "credentials file is missing; recover it with:")
			} else {
				fmt.Fprintln(stdout, "key was not returned; keep the existing credentials file or rotate it with:")
			}
			if result.TemplateFile != "" {
				fmt.Fprintf(stdout, "template: %s\n", result.TemplateFile)
			}
			fmt.Fprintf(stdout, "  levier app init --name %s --credentials-out %s --rotate --yes\n", app.Name, credentialsPath)
			return 0
		}
		key, err = client.rotateAppKey(ctx, app.AppID)
		if err != nil {
			return reportAPIError(err, *asJSON, stdout, stderr)
		}
		rotated = true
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
	backup, err := writeCredentials(credentialsPath, credentials, *force || *rotate)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write credentials: %v", err)).
				WithFix("check credentials path permissions"))
	}
	if *credentialsFlag == "" {
		profile := loadProfile()
		profile.Credentials = credentialsPath
		if profile.Server == "" {
			profile.Server = serverURL
		}
		if _, err := saveProfile(profile); err != nil {
			fmt.Fprintf(stderr, "warning: could not save default credentials path: %v\n", err)
		}
	}
	if _, err := verifyAppKey(ctx, serverURL, app.AppID, key, *timeout); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("credentials were written, but the new app key could not be verified: %v", err)).
				WithFix(fmt.Sprintf("keep %s and retry with: levier app check --credentials %s", credentialsPath, credentialsPath)))
	}

	guidePath, err := ensureAppGuide(app.Name, credentialsPath)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write %s: %v", guidePath, err)).
				WithFix("check project directory permissions"))
	}
	result := appInitResult{
		AppID:             app.AppID,
		AppName:           app.Name,
		Server:            serverURL,
		Credentials:       credentialsPath,
		Guide:             guidePath,
		CredentialVersion: credentialVersion,
		KeyFingerprint:    credentialFingerprint(key),
		Created:           created,
		Rotated:           rotated,
		Backup:            backup,
	}
	if err := applyAppTemplate(&result, templateName); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write %s: %v", appproject.BridgeFilename, err)).
				WithFix("check project directory permissions"))
	}
	return writeAppInitResult(stdout, result, *asJSON, false)
}

// applyAppTemplate writes opt-in scaffold files without overwriting existing
// files. The default app init flow stays unchanged when no template is given.
func applyAppTemplate(result *appInitResult, template string) error {
	if template != "fastapi-bridge" {
		return nil
	}
	if _, err := writeGuideIfMissing(appproject.BridgeFilename, appproject.BridgeTemplate); err != nil {
		return err
	}
	result.TemplateFile = appproject.BridgeFilename
	return nil
}

func verifyAppKey(ctx context.Context, server, appID, key string, timeout time.Duration) (appView, error) {
	client := newAPIClient(server, key, timeout)
	app, err := client.getApp(ctx, appID)
	if err != nil {
		return appView{}, err
	}
	if app.Status != "active" {
		return appView{}, fmt.Errorf("app status is %q, want active", app.Status)
	}
	return app, nil
}

func writeAppInitResult(stdout io.Writer, result appInitResult, asJSON, dryRun bool) int {
	if asJSON {
		if err := render.JSONSuccess(stdout, result); err != nil {
			return 1
		}
		return 0
	}
	if dryRun {
		fmt.Fprintf(stdout, "would create app %q\n", result.AppName)
		fmt.Fprintf(stdout, "server: %s\n", result.Server)
		fmt.Fprintf(stdout, "credentials: %s\n", result.Credentials)
		if result.Guide != "" {
			fmt.Fprintf(stdout, "guide: %s\n", result.Guide)
		}
		if result.TemplateFile != "" {
			fmt.Fprintf(stdout, "template: %s\n", result.TemplateFile)
		}
		return 0
	}
	switch {
	case result.Rotated:
		fmt.Fprintf(stdout, "app key rotated: %s\n", result.AppID)
	case result.Created:
		fmt.Fprintf(stdout, "app created: %s\n", result.AppID)
	default:
		fmt.Fprintf(stdout, "app exists: %s\n", result.AppID)
	}
	if result.AppName != "" {
		fmt.Fprintf(stdout, "name: %s\n", result.AppName)
	}
	if result.Server != "" {
		fmt.Fprintf(stdout, "server: %s\n", result.Server)
	}
	if result.Credentials != "" {
		fmt.Fprintf(stdout, "credentials: %s (0600)\n", result.Credentials)
	}
	if result.Guide != "" {
		fmt.Fprintf(stdout, "guide: %s\n", result.Guide)
	}
	if result.TemplateFile != "" {
		fmt.Fprintf(stdout, "template: %s\n", result.TemplateFile)
	}
	if result.KeyFingerprint != "" {
		fmt.Fprintf(stdout, "key fingerprint: %s\n", result.KeyFingerprint)
	}
	if result.Backup != "" {
		fmt.Fprintf(stdout, "backup: %s\n", result.Backup)
	}
	return 0
}

func runAppShow(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("app show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if *credentialsPath == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.CredentialsError, "credentials path is required").
				WithFix("pass --credentials, set LEVIER_CREDENTIALS, or run levier setup --credentials <path>"))
	}
	*credentialsPath = expandUserPath(*credentialsPath)
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		return failWith(*asJSON, stdout, stderr, credentialsReadError(*credentialsPath, err))
	}
	serverURL := resolveServer(*server, &credentials)

	client := newAPIClient(serverURL, credentials.APIKey, *timeout)
	app, err := client.getApp(context.Background(), credentials.AppID)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}

	result := appShowResult{
		appView:             app,
		Credentials:         *credentialsPath,
		CredentialVersion:   credentials.CredentialVersion,
		Server:              serverURL,
		KeyFingerprint:      credentialFingerprint(credentials.APIKey),
		CredentialCreatedAt: credentials.CreatedAt,
		CredentialUpdatedAt: credentials.UpdatedAt,
	}
	if *asJSON {
		if err := render.JSONSuccess(stdout, result); err != nil {
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "app_id              %s\n", app.AppID)
	fmt.Fprintf(stdout, "name                %s\n", app.Name)
	fmt.Fprintf(stdout, "status              %s\n", app.Status)
	fmt.Fprintf(stdout, "multiagent          %t\n", app.Multiagent)
	if app.CreatedAt != "" {
		fmt.Fprintf(stdout, "created             %s\n", app.CreatedAt)
	}
	if app.UpdatedAt != "" {
		fmt.Fprintf(stdout, "updated             %s\n", app.UpdatedAt)
	}
	fmt.Fprintf(stdout, "credentials         %s\n", *credentialsPath)
	fmt.Fprintf(stdout, "credential_version  %d\n", credentials.CredentialVersion)
	fmt.Fprintf(stdout, "server              %s\n", serverURL)
	fmt.Fprintf(stdout, "key_fingerprint     %s\n", result.KeyFingerprint)
	if credentials.UpdatedAt != "" {
		fmt.Fprintf(stdout, "credential_updated  %s\n", credentials.UpdatedAt)
	}
	return 0
}

func runAppRotateKey(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("app rotate-key", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	yes := flags.Bool("yes", false, "confirm rotation")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if *credentialsPath == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.CredentialsError, "credentials path is required").
				WithFix("pass --credentials, set LEVIER_CREDENTIALS, or run levier setup --credentials <path>"))
	}
	*credentialsPath = expandUserPath(*credentialsPath)
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		return failWith(*asJSON, stdout, stderr, credentialsReadError(*credentialsPath, err))
	}
	serverURL := resolveServer(*server, &credentials)
	admin := *adminToken
	if admin == "" {
		resolved, tokenErr := resolveAdminToken(serverURL)
		if tokenErr != nil {
			return failWith(*asJSON, stdout, stderr, tokenErr)
		}
		admin = resolved
	}
	if admin == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.AuthRequired, "admin token is required").
				WithFix("pass --admin-token or set LEVIER_ADMIN_TOKEN"))
	}
	if ok, code := requireConfirmation(*yes, *asJSON, fmt.Sprintf("Rotate key for %s? The old key stops working immediately.", credentials.AppID), stdout, stderr); !ok {
		return code
	}
	if err := preflightCredentialsPath(*credentialsPath); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ConfigError, fmt.Sprintf("credentials path is not writable: %v", err)).
				WithFix("check directory permissions for "+filepath.Dir(*credentialsPath)))
	}

	ctx := context.Background()
	client := newAPIClient(serverURL, admin, *timeout)
	key, err := client.rotateAppKey(ctx, credentials.AppID)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if key == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, "server returned an empty app key"))
	}
	credentials.APIKey = key
	credentials.Server = serverURL
	backup, err := writeCredentials(*credentialsPath, credentials, true)
	if err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("write credentials: %v", err)).
				WithFix("check credentials path permissions"))
	}
	if _, err := verifyAppKey(ctx, serverURL, credentials.AppID, key, *timeout); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.ExecutionFailed, fmt.Sprintf("credentials were written, but the new key could not be verified: %v", err)).
				WithFix(fmt.Sprintf("keep %s and retry with: levier app check --credentials %s", *credentialsPath, *credentialsPath)))
	}
	result := appInitResult{
		AppID:             credentials.AppID,
		AppName:           credentials.AppName,
		Server:            serverURL,
		Credentials:       *credentialsPath,
		CredentialVersion: credentialVersion,
		KeyFingerprint:    credentialFingerprint(key),
		Rotated:           true,
		Backup:            backup,
	}
	return writeAppInitResult(stdout, result, *asJSON, false)
}

func credentialsReadError(path string, err error) *clierr.Error {
	return clierr.New(clierr.CredentialsError, fmt.Sprintf("read credentials: %v", err)).
		WithFix(fmt.Sprintf("recover with: levier app init --name <app-name> --credentials-out %s --rotate --yes", path))
}

func requireConfirmation(yes, jsonMode bool, prompt string, stdout, stderr io.Writer) (bool, int) {
	err := render.Confirm(render.ConfirmOptions{
		Yes:    yes,
		JSON:   jsonMode,
		IsTTY:  stdinIsTerminal(),
		In:     stdinReader(),
		Err:    stderr,
		Prompt: prompt,
	})
	if err == nil {
		return true, 0
	}
	streams := render.Streams{Out: stdout, Err: stderr}
	cliErr, _ := clierr.As(err)
	return false, render.Failure(streams, jsonMode, cliErr)
}

func reportAPIError(err error, jsonMode bool, stdout, stderr io.Writer) int {
	var cliErr *clierr.Error
	if structured, ok := clierr.As(err); ok {
		cliErr = structured
	} else {
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			cliErr = apiErr.CLIError()
		} else {
			cliErr = clierr.FromTransport(err)
		}
	}
	return render.Failure(render.Streams{Out: stdout, Err: stderr}, jsonMode, cliErr)
}

func exitCodeForStatus(status int) int {
	return clierr.HTTPStatusExit(status)
}
