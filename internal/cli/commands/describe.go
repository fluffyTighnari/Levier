// Levier — describe command.
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
	"github.com/fluffyTighnari/levier/internal/cli/render"
	"github.com/fluffyTighnari/levier/internal/ops/selfdesc"
)

func runDescribe(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("describe", flag.ContinueOnError)
	server := flags.String("server", defaultServerValue(), "Levier HTTP address")
	asJSON := flags.Bool("json", false, "print JSON")
	timeout := flags.Duration("timeout", 5*time.Second, "request timeout")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}

	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "describe", "unexpected argument: "+flags.Arg(0), "")
	}

	ctx := context.Background()
	client := &http.Client{Timeout: *timeout}
	code, body, err := httpGet(ctx, client, serverBase(*server)+"/meta", "")
	if err != nil {
		return failWith(*asJSON, stdout, stderr, clierr.FromTransport(err))
	}
	if code != http.StatusOK {
		message := fmt.Sprintf("describe failed: GET /meta returned HTTP %d", code)
		return failWith(*asJSON, stdout, stderr,
			clierr.FromHTTP(code, "", message, "", code == http.StatusTooManyRequests || code >= 500))
	}

	var doc selfdesc.Document
	if err := json.Unmarshal(body, &doc); err != nil {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.UpstreamError, fmt.Sprintf("describe failed: invalid /meta JSON: %v", err)))
	}
	if doc.Service != selfdesc.ServiceName {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.CheckFailed, fmt.Sprintf("describe failed: unexpected service %q", doc.Service)))
	}
	if doc.MetaVersion != selfdesc.MetaVersion {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.CheckFailed,
				fmt.Sprintf("describe failed: unsupported meta_version %d (client supports %d)", doc.MetaVersion, selfdesc.MetaVersion)))
	}

	if *asJSON {
		if err := render.JSONSuccess(stdout, doc); err != nil {
			return failWith(true, stdout, stderr, clierr.New(clierr.Internal, "encode describe: "+err.Error()))
		}
		return 0
	}

	fmt.Fprintf(stdout, "service      %s\n", doc.Service)
	fmt.Fprintf(stdout, "version      %s\n", doc.Build.Version)
	fmt.Fprintf(stdout, "commit       %s\n", doc.Build.Commit)
	fmt.Fprintf(stdout, "api          %s\n", doc.API.HTTPVersion)
	fmt.Fprintf(stdout, "ws protocol  %d\n", doc.API.WSProtocol)
	fmt.Fprintf(stdout, "runtime      %s\n", strings.Join(doc.Capabilities.RuntimeTypes, ", "))
	if len(doc.Capabilities.CapabilityNames) > 0 {
		fmt.Fprintf(stdout, "abilities    %s\n",
			strings.Join(doc.Capabilities.CapabilityNames, ", "))
	}

	fmt.Fprintf(stdout, "limits       body=%d run=%dms tool=%dms ws_token=%ds\n",
		doc.Limits.MaxBodyBytes,
		doc.Limits.DefaultRunTimeoutMS,
		doc.Limits.DefaultToolTimeoutMS,
		doc.Limits.WSTokenTTLSeconds,
	)
	fmt.Fprintf(stdout, "endpoints    health, ready, metrics, runs, apps, websocket\n")
	return 0
}
