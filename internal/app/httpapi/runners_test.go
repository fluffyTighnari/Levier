package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeRunnerStore struct {
	runner    runnerstore.Runner
	processes []runnerstore.ManagedProcess
	logs      []runnerstore.LogEntry
}

func (f *fakeRunnerStore) Register(_ context.Context, registration runnerstore.Registration, _ time.Duration) (runnerstore.Runner, []runnerstore.ManagedProcess, error) {
	f.runner = runnerstore.Runner{RunnerID: registration.RunnerID, Status: runnerstore.StatusOnline, Online: true}
	for _, spec := range registration.Specs {
		f.processes = append(f.processes, runnerstore.ManagedProcess{
			ProcessID: "proc-" + spec.Name, RunnerID: registration.RunnerID,
			Kind: spec.Kind, Name: spec.Name, SpecHash: spec.SpecHash,
			DesiredState: runnerstore.DesiredStopped, ActualState: runnerstore.StateUnknown,
		})
	}
	return f.runner, f.processes, nil
}

func (f *fakeRunnerStore) Heartbeat(_ context.Context, heartbeat runnerstore.Heartbeat, _ time.Duration) (runnerstore.Runner, []runnerstore.ManagedProcess, error) {
	f.runner.LastSeenAt = time.Now().UTC()
	return f.runner, f.processes, nil
}

func (f *fakeRunnerStore) ListRunners(context.Context) ([]runnerstore.Runner, error) {
	return []runnerstore.Runner{f.runner}, nil
}

func (f *fakeRunnerStore) ListProcesses(context.Context, runnerstore.ProcessFilter) ([]runnerstore.ManagedProcess, error) {
	return f.processes, nil
}

func (f *fakeRunnerStore) GetProcess(_ context.Context, _, name string) (runnerstore.ManagedProcess, error) {
	for _, process := range f.processes {
		if process.Name == name {
			return process, nil
		}
	}
	return runnerstore.ManagedProcess{}, runnerstore.ErrProcessNotFound
}

func (f *fakeRunnerStore) SetDesiredState(_ context.Context, _, name, desired string) (runnerstore.ManagedProcess, error) {
	for index := range f.processes {
		if f.processes[index].Name == name {
			f.processes[index].DesiredState = desired
			return f.processes[index], nil
		}
	}
	return runnerstore.ManagedProcess{}, runnerstore.ErrProcessNotFound
}

func (f *fakeRunnerStore) SetRestartRequest(_ context.Context, _, name, revisionID, sourceHash string) (runnerstore.ManagedProcess, error) {
	for index := range f.processes {
		if f.processes[index].Name == name {
			now := time.Now().UTC()
			f.processes[index].DesiredState = runnerstore.DesiredRunning
			f.processes[index].RestartRequestedAt = &now
			f.processes[index].RestartRevisionID = revisionID
			f.processes[index].RestartSourceHash = sourceHash
			return f.processes[index], nil
		}
	}
	return runnerstore.ManagedProcess{}, runnerstore.ErrProcessNotFound
}

func (f *fakeRunnerStore) AppendLogs(_ context.Context, runnerID string, entries []runnerstore.LogInput) error {
	for _, entry := range entries {
		f.logs = append(f.logs, runnerstore.LogEntry{
			RunnerID: runnerID, Name: entry.Name, Stream: entry.Stream,
			Line: entry.Line, TS: entry.TS,
		})
	}
	return nil
}

func (f *fakeRunnerStore) ListLogs(context.Context, runnerstore.LogFilter) ([]runnerstore.LogEntry, error) {
	return f.logs, nil
}

func newRunnerTestServer(t *testing.T) (*httptest.Server, *fakeRunnerStore) {
	t.Helper()
	store := &fakeRunnerStore{}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:     "admin-token",
		RunnerToken:    "runner-token",
		RuntimeToken:   "runtime-token",
		RunnerLeaseTTL: time.Minute,
		Runners:        store,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, store
}

func TestAdminRunnerSetupReturnsBootstrapTokens(t *testing.T) {
	httpServer, _ := newRunnerTestServer(t)

	resp := requestWithHeaders(t, http.MethodGet, httpServer.URL+"/admin/runner/setup", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	resp = requestWithHeaders(t, http.MethodGet, httpServer.URL+"/admin/runner/setup",
		map[string]string{"Authorization": "Bearer admin-token"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup status = %d", resp.StatusCode)
	}
	var setup AdminRunnerSetupResponse
	if err := json.NewDecoder(resp.Body).Decode(&setup); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	resp.Body.Close()
	if setup.RunnerToken != "runner-token" || setup.RuntimeToken != "runtime-token" {
		t.Fatalf("setup = %+v", setup)
	}
}

func TestRunnerRegisterHeartbeatAndLogs(t *testing.T) {
	httpServer, _ := newRunnerTestServer(t)

	resp := requestWithHeaders(t, http.MethodPost, httpServer.URL+"/runner/register",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"runner_id":"host-1","version":"1.0.0","specs":[{"name":"counter","kind":"app","spec_hash":"aaa"}]}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register status = %d", resp.StatusCode)
	}
	var registered RunnerRegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&registered); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	resp.Body.Close()
	if registered.Runner.RunnerID != "host-1" || len(registered.Processes) != 1 {
		t.Fatalf("registered = %+v", registered)
	}

	resp = requestWithHeaders(t, http.MethodPost, httpServer.URL+"/runner/host-1/heartbeat",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"processes":[{"name":"counter","actual_state":"running","pid":123}]}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat status = %d", resp.StatusCode)
	}
	var heartbeat RunnerHeartbeatResponse
	if err := json.NewDecoder(resp.Body).Decode(&heartbeat); err != nil {
		t.Fatalf("decode heartbeat: %v", err)
	}
	resp.Body.Close()
	if heartbeat.Runner.RunnerID != "host-1" {
		t.Fatalf("heartbeat = %+v", heartbeat)
	}

	resp = requestWithHeaders(t, http.MethodPost, httpServer.URL+"/runner/host-1/logs",
		map[string]string{"Authorization": "Bearer runner-token"},
		[]byte(`{"entries":[{"name":"counter","stream":"stdout","line":"hello"}]}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logs status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = requestWithHeaders(t, http.MethodPost, httpServer.URL+"/runner/register",
		map[string]string{"Authorization": "Bearer wrong"}, []byte(`{"runner_id":"x"}`))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong runner token status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAdminManagedProcessStartRejectsDuplicateAppBinding(t *testing.T) {
	httpServer, store := newRunnerTestServer(t)
	store.runner = runnerstore.Runner{RunnerID: "host-1", Status: runnerstore.StatusOnline, Online: true}
	store.processes = []runnerstore.ManagedProcess{
		{
			ProcessID: "proc-first", RunnerID: "host-1", Kind: "app", Name: "first",
			AppID: "app_1", AppName: "counter", DesiredState: runnerstore.DesiredRunning,
			ActualState: runnerstore.StateRunning,
		},
		{
			ProcessID: "proc-second", RunnerID: "host-1", Kind: "app", Name: "second",
			AppID: "app_1", AppName: "counter", DesiredState: runnerstore.DesiredStopped,
			ActualState: runnerstore.StateStopped,
		},
	}

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/managed-processes/second/start", "admin-token",
		[]byte(`{"runner_id":"host-1"}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate start status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if store.processes[1].DesiredState != runnerstore.DesiredStopped {
		t.Fatalf("duplicate process was started: %+v", store.processes[1])
	}
}

func TestAdminRunnerAndManagedProcessSurface(t *testing.T) {
	httpServer, store := newRunnerTestServer(t)
	store.runner = runnerstore.Runner{RunnerID: "host-1", Status: runnerstore.StatusOnline, Online: true}
	store.processes = []runnerstore.ManagedProcess{{
		ProcessID: "proc-counter", RunnerID: "host-1", Kind: "app", Name: "counter",
		DesiredState: runnerstore.DesiredStopped, ActualState: runnerstore.StateStopped,
	}}

	resp := request(t, http.MethodGet, httpServer.URL+"/admin/runners", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("runners status = %d", resp.StatusCode)
	}
	var runners AdminRunnerListResponse
	if err := json.NewDecoder(resp.Body).Decode(&runners); err != nil {
		t.Fatalf("decode runners: %v", err)
	}
	resp.Body.Close()
	if len(runners.Runners) != 1 || runners.Runners[0].RunnerID != "host-1" {
		t.Fatalf("runners = %+v", runners)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/managed-processes?runner_id=host-1", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("processes status = %d", resp.StatusCode)
	}
	var processes AdminManagedProcessListResponse
	if err := json.NewDecoder(resp.Body).Decode(&processes); err != nil {
		t.Fatalf("decode processes: %v", err)
	}
	resp.Body.Close()
	if len(processes.Processes) != 1 || processes.Processes[0].Name != "counter" {
		t.Fatalf("processes = %+v", processes)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/managed-processes/counter/start", "admin-token",
		[]byte(`{"runner_id":"host-1"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("start status = %d", resp.StatusCode)
	}
	var action AdminManagedProcessActionResponse
	if err := json.NewDecoder(resp.Body).Decode(&action); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	resp.Body.Close()
	if action.Process.DesiredState != runnerstore.DesiredRunning || action.Warning != "" {
		t.Fatalf("action = %+v", action)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/managed-processes/counter/logs?runner_id=host-1", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logs status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/managed-processes/missing/start", "admin-token",
		[]byte(`{"runner_id":"host-1"}`))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing process status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}
