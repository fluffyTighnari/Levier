package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/selfdesc"
	"github.com/fluffyTighnari/levier/internal/platform/config"
	"github.com/fluffyTighnari/levier/internal/platform/db"

	"github.com/fluffyTighnari/levier/internal/cli/render"
)

type doctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

type doctorReport struct {
	OK     bool          `json:"ok"`
	Config string        `json:"config"`
	Server string        `json:"server"`
	Checks []doctorCheck `json:"checks"`
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", controlConfigValue(), "path to YAML configuration (optional)")
	server := flags.String("server", defaultServerValue(), "Levier HTTP address")
	credentials := flags.String("credentials", defaultCredentialsValue(), "optional App credentials file")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 5*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	*configPath = expandUserPath(*configPath)
	credentialsExplicit := strings.TrimSpace(envValue("LEVIER_APP_CREDENTIALS")) != "" ||
		strings.TrimSpace(envValue("LEVIER_CREDENTIALS")) != "" ||
		strings.TrimSpace(loadProjectConfig().Credentials) != "" ||
		strings.TrimSpace(loadProfile().Credentials) != ""
	flags.Visit(func(item *flag.Flag) {
		if item.Name == "credentials" {
			credentialsExplicit = true
		}
	})

	report := doctorReport{Config: *configPath, Server: serverBase(*server)}
	client := &http.Client{Timeout: *timeout}
	ctx := context.Background()

	cfg := config.Config{}
	var cfgErr error
	configLoaded := strings.TrimSpace(*configPath) != ""
	if configLoaded {
		cfg, cfgErr = config.Load(*configPath)
	}
	if !configLoaded {
		report.add("config parse", "skip", "no control-plane config; client-only checks", "use --config for database/migration checks")
	} else if cfgErr != nil {
		report.add("config parse", "fail", cfgErr.Error(), "check --config path or LEVIER_CONFIG")
	} else {
		report.add("config parse", "ok", *configPath, "")
	}

	if configLoaded && cfgErr == nil {
		pool, err := db.Open(ctx, db.Config{
			URL:            cfg.Database.URL,
			MaxConns:       cfg.Database.MaxConns,
			MinConns:       cfg.Database.MinConns,
			ConnectTimeout: cfg.Database.ConnectTimeout.Std(),
			HealthTimeout:  cfg.Database.HealthTimeout.Std(),
		})
		if err != nil {
			report.add("database connect", "fail", err.Error(), "check PostgreSQL and LEVIER_DATABASE_URL")
			report.add("migrations", "skip", "database unavailable", "")
		} else {
			report.add("database connect", "ok", "connected", "")
			defer pool.Close()

			queryCtx, cancel := context.WithTimeout(ctx, *timeout)
			state, err := db.Status(queryCtx, pool)
			cancel()
			if err != nil {
				report.add("migrations", "fail", err.Error(), "run levier migrate up")
			} else if len(state.Pending) > 0 {
				report.add("migrations", "fail",
					fmt.Sprintf("current %d, pending %d", state.Current, len(state.Pending)),
					"run levier migrate up")
			} else {
				report.add("migrations", "ok", fmt.Sprintf("version %d (%d applied)", state.Current, len(state.Applied)), "")
			}
		}
	} else {
		report.add("database connect", "skip", "config not loaded", "")
		report.add("migrations", "skip", "config not loaded", "")
	}

	if code, _, err := httpGet(ctx, client, report.Server+"/healthz", ""); err != nil {
		report.add("HTTP /healthz", "fail", err.Error(), "start levier serve or check --server")
	} else if code != http.StatusOK {
		report.add("HTTP /healthz", "fail", fmt.Sprintf("status %d", code), "start levier serve or check --server")
	} else {
		report.add("HTTP /healthz", "ok", "200", "")
	}

	if code, _, err := httpGet(ctx, client, report.Server+"/readyz", ""); err != nil {
		report.add("HTTP /readyz", "fail", err.Error(), "check database and /readyz")
	} else if code != http.StatusOK {
		report.add("HTTP /readyz", "fail", fmt.Sprintf("status %d", code), "check database and /readyz")
	} else {
		report.add("HTTP /readyz", "ok", "200", "")
	}

	metaCheck := checkMeta(ctx, client, report.Server)
	report.add(metaCheck.Name, metaCheck.Status, metaCheck.Message, metaCheck.Fix)

	adminToken, tokenErr := resolveAdminToken(report.Server)
	if tokenErr != nil {
		return failWith(*asJSON, stdout, stderr, tokenErr)
	}
	if adminToken == "" && configLoaded && cfgErr == nil {
		adminToken = cfg.HTTP.AdminToken
	}
	if adminToken == "" {
		report.add("admin auth", "skip", "no admin token; admin checks not run", "set LEVIER_ADMIN_TOKEN to test admin access")
	} else if code, _, err := httpGet(ctx, client, report.Server+"/admin/mcp", adminToken); err != nil {
		report.add("admin auth", "fail", err.Error(), "check --server")
	} else if code != http.StatusOK {
		report.add("admin auth", "fail", fmt.Sprintf("status %d", code), "check LEVIER_ADMIN_TOKEN / http.admin_token")
	} else {
		report.add("admin auth", "ok", "200", "")
	}

	if *credentials == "" {
		report.add("app credentials", "skip", "no --credentials / LEVIER_CREDENTIALS", "")
	} else if app, err := readCredentials(*credentials); err != nil {
		if !credentialsExplicit && os.IsNotExist(err) {
			report.add("app credentials", "skip", "default credentials not created yet", "run levier app init --name <app>")
		} else {
			report.add("app credentials", "fail", err.Error(), "check credentials file")
		}
	} else if code, _, err := httpGet(ctx, client, report.Server+"/api/v1/apps/"+url.PathEscape(app.AppID), app.APIKey); err != nil {
		report.add("app credentials", "fail", err.Error(), "check --server")
	} else if code != http.StatusOK {
		report.add("app credentials", "fail", fmt.Sprintf("status %d", code), "check app key or rotate it")
	} else {
		report.add("app credentials", "ok", app.AppID, "")
	}

	report.OK = true
	for _, check := range report.Checks {
		if check.Status == "fail" {
			report.OK = false
			break
		}
	}
	failureExit := 0
	var failed []string
	for _, check := range report.Checks {
		if check.Status != "fail" {
			continue
		}
		failed = append(failed, check.Name)
		code := classifyCheckMessage(check.Message)
		switch check.Name {
		case "config parse":
			code = 2
		case "database connect":
			code = 4
		case "admin auth", "app credentials":
			if code == 1 {
				code = 3
			}
		}
		failureExit = mergeCheckExit(failureExit, code)
	}

	if *asJSON && report.OK {
		if err := render.JSONObject(stdout, report); err != nil {
			fmt.Fprintf(stderr, "encode doctor: %v\n", err)
			return 1
		}
	} else if !*asJSON {
		total := len(report.Checks)
		for index, check := range report.Checks {
			fmt.Fprintf(stdout, "[%d/%d] %-20s %s", index+1, total, check.Name, check.Status)
			if check.Message != "" {
				fmt.Fprintf(stdout, "  %s", check.Message)
			}
			fmt.Fprintln(stdout)
			if check.Status == "fail" && check.Fix != "" {
				fmt.Fprintf(stdout, "      fix: %s\n", check.Fix)
			}
		}
	}

	if !report.OK {
		cliErr := checkFailureError(failureExit, checkFailureMessage("doctor found failing checks", failed), failed)
		return render.Failure(render.Streams{Out: stdout, Err: stderr}, *asJSON, cliErr)
	}
	return 0
}

func (r *doctorReport) add(name, status, message, fix string) {
	r.Checks = append(r.Checks, doctorCheck{Name: name, Status: status, Message: message, Fix: fix})
}

func checkMeta(ctx context.Context, client *http.Client, server string) doctorCheck {
	code, body, err := httpGet(ctx, client, server+"/meta", "")
	if err != nil {
		return doctorCheck{Name: "HTTP /meta", Status: "fail", Message: err.Error(), Fix: "upgrade server or check --server"}
	}
	if code != http.StatusOK {
		return doctorCheck{Name: "HTTP /meta", Status: "fail", Message: fmt.Sprintf("status %d", code), Fix: "upgrade server or check --server"}
	}
	var meta selfdesc.Document
	if err := json.Unmarshal(body, &meta); err != nil {
		return doctorCheck{Name: "HTTP /meta", Status: "fail", Message: "invalid JSON: " + err.Error(), Fix: "upgrade server or check --server"}
	}
	if meta.Service != selfdesc.ServiceName {
		return doctorCheck{Name: "HTTP /meta", Status: "fail", Message: fmt.Sprintf("unexpected service %q", meta.Service), Fix: "upgrade server"}
	}
	if meta.MetaVersion != selfdesc.MetaVersion {
		return doctorCheck{Name: "HTTP /meta", Status: "fail", Message: fmt.Sprintf("unsupported meta_version %d", meta.MetaVersion), Fix: "upgrade server"}
	}
	if meta.API.HTTPVersion != "v1" || meta.API.WSProtocol != 1 {
		return doctorCheck{Name: "HTTP /meta", Status: "fail",
			Message: fmt.Sprintf("unsupported API %s/ws%d", meta.API.HTTPVersion, meta.API.WSProtocol), Fix: "upgrade server"}
	}
	return doctorCheck{Name: "HTTP /meta", Status: "ok", Message: fmt.Sprintf("v%d", meta.MetaVersion)}
}
