// Levier — internal/controlplane/control
//
// Launch-on-miss: the dispatch ensure seam launches a sandbox container through
// the SandboxProvider abstraction when no eligible daemon is connected yet.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// A sandbox run that misses every daemon defers retryably, and dispatch launches
// one container through the production SandboxLauncher hook. The launch registers
// the daemon credential and hands it (plus the session wiring) to the container.
// Once that daemon connects, the retried dispatch finds it and succeeds, and the
// booting window never triggers a second launch.
func TestDispatchLaunchesSandboxProviderOnAMiss(t *testing.T) {
	run := newRun()
	run.Runtime = "sandbox"
	run.RequiredCaps = []string{capability.Sandbox}
	run.SessionID = "session-1"
	runs := &fakeRuns{run: run}
	hub := &fakeHub{} // nothing is connected yet
	provider := &fakeSandboxProvider{}
	tokens := newFakeTokenRegistrar()

	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider:    provider,
		Tokens:      tokens,
		Image:       "levier-react:test",
		GatewayAddr: "gateway:9090",
		NewToken:    func() (string, error) { return "token-1", nil },
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}
	ctrl := New(runs, hub, Config{
		AckTimeout:     time.Second,
		EnsureDispatch: launcher.EnsureDispatch,
	})

	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("Handle() error = %v, want a retryable dispatch deferral", err)
	}
	if provider.launchCalls != 1 {
		t.Fatalf("provider Launch calls = %d, want one", provider.launchCalls)
	}

	// The credential was registered before launch and handed to the container.
	if got := tokens.tokenFor(sandboxDaemonID("run-1")); got != "token-1" {
		t.Fatalf("registered token = %q, want token-1", got)
	}
	launched := provider.lastSpec
	if launched.Image != "levier-react:test" {
		t.Fatalf("launched image = %q, want levier-react:test", launched.Image)
	}
	if got := launched.Env[sandbox.EnvSessionStore]; got != sandbox.SessionStoreFile {
		t.Fatalf("%s = %q, want %q", sandbox.EnvSessionStore, got, sandbox.SessionStoreFile)
	}
	if got := launched.Env[envRuntimeInstanceID]; got != sandboxDaemonID("run-1") {
		t.Fatalf("%s = %q, want %q", envRuntimeInstanceID, got, sandboxDaemonID("run-1"))
	}
	if got := launched.Env[envRuntimeCredential]; got != "token-1" {
		t.Fatalf("%s = %q, want token-1", envRuntimeCredential, got)
	}
	if got := launched.Env[envMiddlewareAddress]; got != "gateway:9090" {
		t.Fatalf("%s = %q, want gateway:9090", envMiddlewareAddress, got)
	}
	if got := launched.Env[envRuntimeName]; got != "echo1" {
		t.Fatalf("%s = %q, want echo1", envRuntimeName, got)
	}
	if got := launched.Env[envRuntimeSandbox]; got != "true" {
		t.Fatalf("%s = %q, want true", envRuntimeSandbox, got)
	}
	if got := launched.Labels[sandbox.LabelRun]; got != "run-1" {
		t.Fatalf("%s = %q, want run-1", sandbox.LabelRun, got)
	}
	if got := launched.Labels[sandbox.LabelSession]; got != "session-1" {
		t.Fatalf("%s = %q, want session-1", sandbox.LabelSession, got)
	}
	if err := launched.Validate(); err != nil {
		t.Fatalf("launched spec is invalid: %v", err)
	}

	// The container is still booting: another miss must not launch a second one.
	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("second Handle() error = %v, want a retryable deferral", err)
	}
	if provider.launchCalls != 1 {
		t.Fatalf("provider Launch calls = %d after a second miss, want still one", provider.launchCalls)
	}

	// Inspect reports the launched container as running.
	instance, err := provider.Inspect(context.Background(), provider.lastID)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if !instance.Running() {
		t.Fatalf("Inspect() status = %q, want running", instance.Status)
	}

	// The launched container's daemon connects; the retry dispatches to it.
	daemonID := sandboxDaemonID("run-1")
	hub.mu.Lock()
	hub.daemonID = daemonID
	hub.mu.Unlock()
	hub.onSend = func(env *runtimev1.Envelope) {
		go ctrl.HandleEnvelope(daemonID, &runtimev1.Envelope{
			CorrelationId: env.GetMsgId(),
			Payload: &runtimev1.Envelope_TaskAck{
				TaskAck: &runtimev1.TaskAck{Accepted: true},
			},
		})
	}
	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("third Handle() error = %v", err)
	}
	if runs.assignCalls != 1 || len(hub.sent) != 1 {
		t.Fatalf("assigned=%d sent=%d, want one dispatch once the sandbox is ready", runs.assignCalls, len(hub.sent))
	}
	if runs.assignedTo != daemonID {
		t.Fatalf("assigned to %q, want %q", runs.assignedTo, daemonID)
	}
	if provider.launchCalls != 1 {
		t.Fatalf("provider Launch calls = %d after dispatch, want still one", provider.launchCalls)
	}

	// Stop is idempotent and removes the instance.
	if err := provider.Stop(context.Background(), provider.lastID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, err := provider.Inspect(context.Background(), provider.lastID); err != sandbox.ErrNotFound {
		t.Fatalf("Inspect() after Stop error = %v, want ErrNotFound", err)
	}
}

// A run that does not require a sandbox must not make launch-on-miss create a
// container: only a sandbox's missing runtime is a container's to fix.
func TestSandboxLauncherIgnoresNonSandboxRun(t *testing.T) {
	provider := &fakeSandboxProvider{}
	tokens := newFakeTokenRegistrar()
	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider: provider,
		Tokens:   tokens,
		Image:    "levier-react:test",
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}

	request := PlacementRequest{RequiredCapabilities: []string{capability.Session}}
	if err := launcher.EnsureDispatch(context.Background(), newRun(), request); err != nil {
		t.Fatalf("EnsureDispatch() error = %v", err)
	}
	if provider.launchCalls != 0 {
		t.Fatalf("provider Launch calls = %d for a non-sandbox run, want zero", provider.launchCalls)
	}
	if len(tokens.registered()) != 0 {
		t.Fatalf("registered tokens = %v, want none", tokens.registered())
	}
}

// A failed launch must not leave a usable credential behind, and it must release
// the run's claim so a later retry can try again.
func TestSandboxLauncherRevokesTokenWhenLaunchFails(t *testing.T) {
	provider := &fakeSandboxProvider{launchErr: errors.New("docker unavailable")}
	tokens := newFakeTokenRegistrar()
	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider: provider,
		Tokens:   tokens,
		Image:    "levier-react:test",
		NewToken: func() (string, error) { return "token-1", nil },
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}

	request := PlacementRequest{RequiredCapabilities: []string{capability.Sandbox}}
	if err := launcher.EnsureDispatch(context.Background(), newRun(), request); err == nil {
		t.Fatal("EnsureDispatch() error = nil, want the launch failure")
	}
	daemonID := sandboxDaemonID("run-1")
	if got := tokens.tokenFor(daemonID); got != "" {
		t.Fatalf("token for %q survived a failed launch: %q", daemonID, got)
	}
	if !tokens.wasRevoked(daemonID) {
		t.Fatalf("token for %q was not revoked after a failed launch", daemonID)
	}

	// The claim was released, so a retry attempts the launch again.
	if err := launcher.EnsureDispatch(context.Background(), newRun(), request); err == nil {
		t.Fatal("second EnsureDispatch() error = nil, want the launch failure")
	}
	if provider.launchCalls != 2 {
		t.Fatalf("provider Launch calls = %d after a retry, want two", provider.launchCalls)
	}
}

type fakeSandboxProvider struct {
	launchCalls int
	launchErr   error
	lastSpec    sandbox.Spec
	lastID      string
	seq         int
	instances   map[string]sandbox.Instance
}

func (f *fakeSandboxProvider) Launch(_ context.Context, spec sandbox.Spec) (string, error) {
	f.launchCalls++
	f.lastSpec = spec
	if f.launchErr != nil {
		return "", f.launchErr
	}
	f.seq++
	id := fmt.Sprintf("container-%d", f.seq)
	f.lastID = id
	if f.instances == nil {
		f.instances = make(map[string]sandbox.Instance)
	}
	f.instances[id] = sandbox.Instance{ID: id, Status: sandbox.StatusRunning}
	return id, nil
}

func (f *fakeSandboxProvider) Stop(_ context.Context, id string) error {
	delete(f.instances, id)
	return nil
}

func (f *fakeSandboxProvider) Inspect(_ context.Context, id string) (sandbox.Instance, error) {
	instance, ok := f.instances[id]
	if !ok {
		return sandbox.Instance{}, sandbox.ErrNotFound
	}
	return instance, nil
}

type fakeTokenRegistrar struct {
	mu      sync.Mutex
	tokens  map[string]string
	revoked []string
}

func newFakeTokenRegistrar() *fakeTokenRegistrar {
	return &fakeTokenRegistrar{tokens: make(map[string]string)}
}

func (f *fakeTokenRegistrar) RegisterDaemonToken(daemonID, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[daemonID] = token
	return nil
}

func (f *fakeTokenRegistrar) RevokeDaemonToken(daemonID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tokens, daemonID)
	f.revoked = append(f.revoked, daemonID)
}

func (f *fakeTokenRegistrar) tokenFor(daemonID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokens[daemonID]
}

func (f *fakeTokenRegistrar) registered() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	clone := make(map[string]string, len(f.tokens))
	for key, value := range f.tokens {
		clone[key] = value
	}
	return clone
}

func (f *fakeTokenRegistrar) wasRevoked(daemonID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.revoked {
		if id == daemonID {
			return true
		}
	}
	return false
}

var _ ports.SandboxProvider = (*fakeSandboxProvider)(nil)
var _ DaemonTokenRegistrar = (*fakeTokenRegistrar)(nil)

// TestSandboxContainerEnvContract pins the container environment to the names
// the Python runtime actually reads. The old LEVIER_DAEMON_* / LEVIER_GRPC keys
// were silently ignored, so the container fell back to the image defaults and
// connected with the wrong identity and token.
func TestSandboxContainerEnvContract(t *testing.T) {
	run := newRun()
	run.Runtime = "sandbox"
	run.RuntimeName = "react-sandbox"
	run.RequiredCaps = []string{capability.Sandbox}
	run.SessionID = "session-1"
	provider := &fakeSandboxProvider{}
	tokens := newFakeTokenRegistrar()
	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider:    provider,
		Tokens:      tokens,
		Image:       "levier-react:test",
		GatewayAddr: "levier:9090",
		NewToken:    func() (string, error) { return "token-1", nil },
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}

	request := PlacementRequest{
		RuntimeName:          "react-sandbox",
		RequiredCapabilities: []string{capability.Sandbox},
	}
	if err := launcher.EnsureDispatch(context.Background(), run, request); err != nil {
		t.Fatalf("EnsureDispatch() error = %v", err)
	}

	env := provider.lastSpec.Env
	want := map[string]string{
		envRuntimeInstanceID:    sandboxDaemonID("run-1"),
		envRuntimeCredential:    "token-1",
		envMiddlewareAddress:    "levier:9090",
		envRuntimeName:          "react-sandbox",
		envRuntimeSandbox:       "true",
		sandbox.EnvSessionStore: sandbox.SessionStoreFile,
		sandbox.EnvSessionPath:  sandbox.SessionPath,
	}
	for key, value := range want {
		if got := env[key]; got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	for _, retired := range []string{"LEVIER_DAEMON_ID", "LEVIER_DAEMON_TOKEN", "LEVIER_GRPC"} {
		if value, ok := env[retired]; ok {
			t.Errorf("retired env %s = %q is still set", retired, value)
		}
	}
}

// TestSandboxLauncherAppliesNetworkPolicy pins the container's egress boundary
// to the deployment's dedicated network. A container that must call the gateway
// cannot use network=none, and the launch options are the single place the
// deployment declares the reachable network.
func TestSandboxLauncherAppliesNetworkPolicy(t *testing.T) {
	t.Run("dedicated network", func(t *testing.T) {
		provider := &fakeSandboxProvider{}
		tokens := newFakeTokenRegistrar()
		launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
			Provider: provider,
			Tokens:   tokens,
			Image:    "levier-react:test",
			Network: sandbox.NetworkPolicy{
				Mode:      "levier_sandbox",
				Allowlist: []string{"levier:9090"},
			},
			NewToken: func() (string, error) { return "token-1", nil },
		})
		if err != nil {
			t.Fatalf("NewSandboxLauncher() error = %v", err)
		}
		run := newRun()
		run.RequiredCaps = []string{capability.Sandbox}
		if err := launcher.EnsureDispatch(context.Background(), run, sandboxPlacementRequest()); err != nil {
			t.Fatalf("EnsureDispatch() error = %v", err)
		}
		got := provider.lastSpec.Isolation.Network
		if got.Mode != "levier_sandbox" {
			t.Fatalf("launched network mode = %q, want levier_sandbox", got.Mode)
		}
		if len(got.Allowlist) != 1 || got.Allowlist[0] != "levier:9090" {
			t.Fatalf("launched allowlist = %v, want [levier:9090]", got.Allowlist)
		}
	})

	t.Run("zero policy stays isolated", func(t *testing.T) {
		provider := &fakeSandboxProvider{}
		tokens := newFakeTokenRegistrar()
		launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
			Provider: provider,
			Tokens:   tokens,
			Image:    "levier-react:test",
			NewToken: func() (string, error) { return "token-1", nil },
		})
		if err != nil {
			t.Fatalf("NewSandboxLauncher() error = %v", err)
		}
		run := newRun()
		run.RequiredCaps = []string{capability.Sandbox}
		if err := launcher.EnsureDispatch(context.Background(), run, sandboxPlacementRequest()); err != nil {
			t.Fatalf("EnsureDispatch() error = %v", err)
		}
		if got := provider.lastSpec.Isolation.Network.Mode; got != sandbox.NetworkNone {
			t.Fatalf("zero-policy network mode = %q, want %q", got, sandbox.NetworkNone)
		}
	})
}

func sandboxPlacementRequest() PlacementRequest {
	return PlacementRequest{RequiredCapabilities: []string{capability.Sandbox}}
}
