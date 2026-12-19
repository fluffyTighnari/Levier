package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	statuspkg "github.com/fluffyTighnari/levier/internal/ops/status"

	"github.com/fluffyTighnari/levier/internal/cli/render"
)

type statusReport struct {
	Server           string         `json:"server"`
	Health           string         `json:"health"`
	Ready            string         `json:"ready"`
	Metrics          string         `json:"metrics"`
	Daemons          daemonSummary  `json:"daemons"`
	Apps             appSummary     `json:"apps"`
	Runs             map[string]int `json:"runs"`
	MetricsAvailable bool           `json:"metrics_available"`
}

type daemonSummary struct {
	Count    int `json:"count"`
	Capacity int `json:"capacity"`
	Used     int `json:"used"`
}

type appSummary struct {
	WebSockets int `json:"websockets"`
}

var metricLabelPattern = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="([^"]*)"`)

func runStatus(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	server := flags.String("server", defaultServerValue(), "Levier HTTP address")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 5*time.Second, "per-request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "status", "unexpected argument: "+flags.Arg(0), "")
	}

	ctx := context.Background()
	client := &http.Client{Timeout: *timeout}
	base := serverBase(*server)

	if code, body, err := httpGet(ctx, client, base+"/status", ""); err == nil && code == http.StatusOK {
		var snapshot statuspkg.Snapshot
		if err := json.Unmarshal(body, &snapshot); err != nil {
			return failWith(*asJSON, stdout, stderr,
				clierr.New(clierr.UpstreamError, fmt.Sprintf("status failed: invalid /status JSON: %v", err)))
		}
		if snapshot.StatusVersion != statuspkg.Version {
			return failWith(*asJSON, stdout, stderr,
				clierr.New(clierr.CheckFailed, fmt.Sprintf("status failed: unsupported status_version %d (client supports %d)",
					snapshot.StatusVersion, statuspkg.Version)))
		}
		return printStatusOverview(base, snapshot, *asJSON, stdout, stderr)
	}

	report := statusReport{
		Server:  base,
		Health:  "fail",
		Ready:   "fail",
		Metrics: "fail",
		Runs:    map[string]int{},
	}
	reachable := false
	if code, _, err := httpGet(ctx, client, base+"/healthz", ""); err == nil {
		reachable = true
		if code == http.StatusOK {
			report.Health = "ok"
		}
	}
	if code, _, err := httpGet(ctx, client, base+"/readyz", ""); err == nil {
		reachable = true
		if code == http.StatusOK {
			report.Ready = "ok"
		}
	}
	if code, body, err := httpGet(ctx, client, base+"/metrics", ""); err == nil {
		reachable = true
		if code == http.StatusOK {
			report.Metrics = "ok"
			report.MetricsAvailable = true
			parseStatusMetrics(string(body), &report)
		}
	}
	failing := report.Health != "ok" || report.Ready != "ok" || report.Metrics != "ok"
	if failing && *asJSON {
		if !reachable {
			return failWith(true, stdout, stderr,
				clierr.New(clierr.NetworkError, "status check failed: control plane unreachable").
					WithFix("start levier serve or check --server").WithRetryable(true))
		}
		return failWith(true, stdout, stderr,
			clierr.New(clierr.CheckFailed, "status check failed").
				WithFix("inspect health, readiness, and metrics endpoints"))
	}

	if *asJSON {
		if err := render.JSONSuccess(stdout, report); err != nil {
			fmt.Fprintf(stderr, "encode status: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "server      %s\n", report.Server)
		fmt.Fprintf(stdout, "health      %s\n", report.Health)
		fmt.Fprintf(stdout, "ready       %s\n", report.Ready)
		fmt.Fprintf(stdout, "metrics     %s\n", report.Metrics)
		if report.MetricsAvailable {
			fmt.Fprintf(stdout, "daemons     ok %d (capacity %d, used %d)\n", report.Daemons.Count, report.Daemons.Capacity, report.Daemons.Used)
			fmt.Fprintf(stdout, "apps        ok %d websocket\n", report.Apps.WebSockets)
			fmt.Fprintf(stdout, "runs        %s\n", formatRuns(report.Runs))
		}
	}

	if failing {
		if !reachable {
			return failWith(false, stdout, stderr,
				clierr.New(clierr.NetworkError, "status check failed: control plane unreachable").
					WithFix("start levier serve or check --server"))
		}
		return failWith(false, stdout, stderr,
			clierr.New(clierr.CheckFailed, "status check failed").
				WithFix("inspect health, readiness, and metrics endpoints"))
	}
	return 0
}

func parseStatusMetrics(text string, report *statusReport) {
	for _, line := range strings.Split(text, "\n") {
		name, labels, value, ok := parseMetricLine(line)
		if !ok {
			continue
		}
		switch name {
		case "levier_daemon_capacity":
			switch labels["kind"] {
			case "total":
				report.Daemons.Count++
				report.Daemons.Capacity += int(value)
			case "used":
				report.Daemons.Used += int(value)
			}
		case "levier_ws_connections":
			if value > 0 {
				report.Apps.WebSockets++
			}
		case "levier_runs_total":
			status := labels["status"]
			if status == "" {
				status = "unknown"
			}
			report.Runs[status] += int(value)
		}
	}
}

func parseMetricLine(line string) (string, map[string]string, float64, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil, 0, false
	}
	separator := strings.LastIndexByte(line, ' ')
	if separator < 0 {
		return "", nil, 0, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(line[separator+1:]), 64)
	if err != nil {
		return "", nil, 0, false
	}

	namePart := strings.TrimSpace(line[:separator])
	name := namePart
	labels := map[string]string{}
	if open := strings.IndexByte(namePart, '{'); open >= 0 && strings.HasSuffix(namePart, "}") {
		name = strings.TrimSpace(namePart[:open])
		for _, match := range metricLabelPattern.FindAllStringSubmatch(namePart[open+1:len(namePart)-1], -1) {
			labels[match[1]] = match[2]
		}
	}
	return name, labels, value, name != ""
}

func formatRuns(runs map[string]int) string {
	if len(runs) == 0 {
		return "none"
	}
	keys := make([]string, 0, len(runs))
	for key := range runs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, runs[key]))
	}
	return strings.Join(parts, " ")
}
