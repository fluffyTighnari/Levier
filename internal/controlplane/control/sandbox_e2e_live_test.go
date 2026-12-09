// Levier — internal/controlplane/control
//
// Real-stack acceptance: a sandbox container performs Hello, the control plane
// dispatches a task to it, and its run reaches a terminal state.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type e2eDaemon struct {
	DaemonID     string            `json:"daemon_id"`
	RuntimeName  string            `json:"runtime_name"`
	Status       string            `json:"status"`
	Capabilities map[string]string `json:"capabilities"`
}

type e2eDaemonList struct {
	Daemons []e2eDaemon `json:"daemons"`
}

type e2eRunView struct {
	RunID            string `json:"run_id"`
	Runtime          string `json:"runtime"`
	RuntimeName      string `json:"runtime_name"`
	Status           string `json:"status"`
	AssignedDaemonID string `json:"assigned_daemon_id"`
}

type e2eRunList struct {
	Runs []e2eRunView `json:"runs"`
}

// TestSandboxLiveHelloAndTerminal drives the full real-stack loop through the
// control plane's admin surface:
//
//	container starts → Hello registers sandbox-<run_id> → TaskAssign → terminal
//
// It is opt-in and expects `levier serve` to be running with sandbox enabled:
//
//	LEVIER_DOCKER_E2E=1 \
//	LEVIER_DOCKER_E2E_ADMIN_URL=http://127.0.0.1:8080 \
//	LEVIER_DOCKER_E2E_ADMIN_TOKEN=... \
//	LEVIER_DOCKER_E2E_RUN_ID=<run id submitted as a sandbox run> \
//	go test ./internal/controlplane/control -run TestSandboxLiveHelloAndTerminal -v
//
// When LEVIER_DOCKER_E2E_RUN_ID is empty the newest sandbox run is discovered.
// The container/gateway side is provisioned by the deployment under test; the
// test only asserts what an operator can observe.
func TestSandboxLiveHelloAndTerminal(t *testing.T) {
	if strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E")) != "1" {
		t.Skip("set LEVIER_DOCKER_E2E=1 to run the real stack acceptance")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E_ADMIN_URL")), "/")
	if baseURL == "" {
		t.Skip("set LEVIER_DOCKER_E2E_ADMIN_URL to a running levier HTTP endpoint")
	}
	token := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E_ADMIN_TOKEN"))
	client := &http.Client{Timeout: 5 * time.Second}
	ctx := context.Background()

	runID := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E_RUN_ID"))
	if runID == "" {
		var page e2eRunList
		if err := e2eAdminGet(ctx, client, baseURL, token, "/admin/runs", &page); err != nil {
			t.Fatalf("list runs: %v", err)
		}
		for _, run := range page.Runs {
			if run.Runtime == "sandbox" {
				runID = run.RunID
				break
			}
		}
	}
	if runID == "" {
		t.Skip("no sandbox run found; submit one or set LEVIER_DOCKER_E2E_RUN_ID")
	}

	daemonID := sandboxDaemonID(runID)
	deadline := time.Now().Add(90 * time.Second)
	var info *e2eDaemon
	for {
		listed := &e2eDaemonList{}
		if err := e2eAdminGet(ctx, client, baseURL, token, "/admin/daemons", listed); err != nil {
			t.Fatalf("list daemons: %v", err)
		}
		for i := range listed.Daemons {
			if listed.Daemons[i].DaemonID == daemonID {
				info = &listed.Daemons[i]
				break
			}
		}
		if info != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon %q never registered; the container did not complete Hello", daemonID)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if info.Status != "online" {
		t.Fatalf("daemon %q status = %q, want online", daemonID, info.Status)
	}
	if _, ok := info.Capabilities["sandbox"]; !ok {
		t.Fatalf("daemon %q capabilities = %v, want sandbox", daemonID, info.Capabilities)
	}

	for {
		var run e2eRunView
		if err := e2eAdminGet(ctx, client, baseURL, token, "/admin/runs/"+runID, &run); err != nil {
			t.Fatalf("get run %q: %v", runID, err)
		}
		if run.AssignedDaemonID != "" && run.AssignedDaemonID != daemonID {
			t.Fatalf("run assigned to %q, want %q", run.AssignedDaemonID, daemonID)
		}
		if runstore.TerminalStatus(run.Status) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %q stayed %q; want a terminal status", runID, run.Status)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func e2eAdminGet(ctx context.Context, client *http.Client, baseURL, token, path string, out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", path, response.StatusCode)
	}
	return json.NewDecoder(response.Body).Decode(out)
}
