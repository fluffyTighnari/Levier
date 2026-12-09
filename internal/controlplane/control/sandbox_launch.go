// Levier — internal/controlplane/control
//
// Launch-on-miss: turn a sandbox placement miss into a container launch.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// Container environment keys the runtime SDK reads to reach the gateway and
// present its credential. They are the same names a hand-started runtime uses
// (see execution/runtime_sdk config), so the container needs no special entry
// point. envRuntimeSandbox tells the runtime it is running inside a sandbox so
// its declared capabilities include sandbox without dropping the others.
const (
	envRuntimeInstanceID  = "LEVIER_RUNTIME_INSTANCE_ID"
	envRuntimeCredential  = "LEVIER_RUNTIME_TOKEN"
	envMiddlewareAddress  = "LEVIER_MIDDLEWARE_ADDRESS"
	envRuntimeName        = "LEVIER_RUNTIME_NAME"
	envRuntimeSandbox     = "LEVIER_RUNTIME_SANDBOX"
	envRuntimeSandboxTrue = "true"
)

// DaemonTokenRegistrar registers and revokes short-lived daemon credentials.
//
// It is what a Hub provides (phase 1.2): a launch registers a token in memory,
// hands the same pair to the container, and revokes it if the launch fails.
type DaemonTokenRegistrar interface {
	RegisterDaemonToken(daemonID, token string) error
	RevokeDaemonToken(daemonID string)
}

// SandboxLaunchOptions configures the launch-on-miss ensure hook.
type SandboxLaunchOptions struct {
	// Provider creates and tears down sandbox containers. It is the phase 1.1
	// boundary; a fake in tests, a Docker client in phase 2.1.
	Provider ports.SandboxProvider
	// Tokens registers the per-container daemon credential before the container
	// starts, so its very first Hello is accepted.
	Tokens DaemonTokenRegistrar
	// Image is the runtime image a sandbox container is created from.
	Image string
	// GatewayAddr is the gRPC address the container dials back to.
	GatewayAddr string
	// Env and Labels are extra container settings merged under the launch-time
	// session wiring. The session store env is owned by sandbox.SessionSpec.
	Env       map[string]string
	Labels    map[string]string
	Resources sandbox.Resources
	// Network is the container's egress boundary. A dedicated, user-defined
	// network lets the container reach the gateway; the zero policy keeps the
	// deny-all "none" mode for isolated unit tests.
	Network sandbox.NetworkPolicy
	// Isolation overrides the container hardening defaults. Zero fields fall
	// back to the safe defaults. When Network is set it takes precedence over
	// Isolation.Network so deployment config has one obvious home.
	Isolation sandbox.Isolation
	// NewToken mints one credential. Optional; defaults to a random token.
	NewToken func() (string, error)
}

// SandboxLauncher is the concrete EnsureDispatch hook for sandbox runs.
//
// On a placement miss it launches one container for the run, registers the
// daemon credential that container will use, and returns nil so dispatch stays
// retryable. The next attempt finds the now-connected daemon and succeeds.
//
// A run is launched at most once while its container lives: repeated retries
// while the container is still booting must not create a second container. The
// map is keyed by run id because one submission is exactly one run. A container
// that has since been destroyed (a waiting run resumed after its container was
// reclaimed, or a crashed container) is detected by Inspect and relaunched, so
// the run is not stranded on a dead instance.
type SandboxLauncher struct {
	provider ports.SandboxProvider
	// lister discovers containers the engine already holds. It is optional: a
	// provider that can list managed containers lets a restarted control plane
	// adopt them by label instead of launching a duplicate.
	lister      sandbox.ContainerLister
	tokens      DaemonTokenRegistrar
	image       string
	gatewayAddr string
	env         map[string]string
	labels      map[string]string
	resources   sandbox.Resources
	isolation   sandbox.Isolation
	newToken    func() (string, error)

	mu       sync.Mutex
	launched map[string]string
	// containers maps a run to the container id currently serving it, so a
	// destroyed container can be detected and replaced.
	containers map[string]string
}

// NewSandboxLauncher validates the options and returns a ready hook.
func NewSandboxLauncher(opts SandboxLaunchOptions) (*SandboxLauncher, error) {
	if opts.Provider == nil {
		return nil, errors.New("sandbox launcher: provider is required")
	}
	if opts.Tokens == nil {
		return nil, errors.New("sandbox launcher: daemon token registrar is required")
	}
	if strings.TrimSpace(opts.Image) == "" {
		return nil, errors.New("sandbox launcher: image is required")
	}
	newToken := opts.NewToken
	if newToken == nil {
		newToken = randomDaemonToken
	}
	// Deployment config supplies the egress boundary as a first-class option.
	// Only override the isolation defaults when it is actually set, so a caller
	// that leaves it empty keeps the safe deny-all "none" mode.
	isolation := opts.Isolation
	if strings.TrimSpace(opts.Network.Mode) != "" || len(opts.Network.Allowlist) > 0 {
		isolation.Network = opts.Network
	}
	// A provider that can list managed containers is the engine-backed source
	// of truth after a restart; keeping the optional interface here means the
	// launcher needs no extra wiring to survive a process restart.
	var lister sandbox.ContainerLister
	if candidate, ok := opts.Provider.(sandbox.ContainerLister); ok {
		lister = candidate
	}
	return &SandboxLauncher{
		provider:    opts.Provider,
		lister:      lister,
		tokens:      opts.Tokens,
		image:       opts.Image,
		gatewayAddr: opts.GatewayAddr,
		env:         cloneStringMap(opts.Env),
		labels:      cloneStringMap(opts.Labels),
		resources:   opts.Resources,
		isolation:   isolation,
		newToken:    newToken,
		launched:    make(map[string]string),
		containers:  make(map[string]string),
	}, nil
}

// EnsureDispatch implements the Config.EnsureDispatch hook.
//
// It is a no-op for runs that do not require a sandbox: only a sandbox run's
// missing runtime is something a container launch can fix.
func (l *SandboxLauncher) EnsureDispatch(
	ctx context.Context,
	run runstore.Run,
	request PlacementRequest,
) error {
	if !slices.Contains(request.RequiredCapabilities, capability.Sandbox) {
		return nil
	}
	// A container that has since been destroyed cannot serve the run: drop the
	// record so the claim below launches a fresh one. While the container is
	// alive (or a launch is in flight) the record stands, so a booting container
	// is never duplicated.
	if l.containerGone(ctx, run.RunID) {
		l.forget(run.RunID)
	}
	// A fresh process has no in-memory launch record. Before claiming the run
	// and creating a container, ask the engine whether one already carries this
	// run's label: labels survive a restart, so adopting it keeps the run from
	// being launched twice.
	if !l.known(run.RunID) {
		adopted, err := l.adoptExisting(ctx, run.RunID)
		if err != nil {
			return err
		}
		if adopted {
			return nil
		}
	}
	if !l.claim(run.RunID) {
		// Already launched (or a launch is in flight) for this run. The retry
		// still defers; the container just needs more time to connect.
		return nil
	}

	daemonID := sandboxDaemonID(run.RunID)
	token, err := l.newToken()
	if err != nil {
		l.forget(run.RunID)
		return fmt.Errorf("sandbox: mint daemon token: %w", err)
	}
	// Register before launch so the container's first Hello is accepted; revoke
	// on any later failure so a broken launch leaves no usable credential.
	if err := l.tokens.RegisterDaemonToken(daemonID, token); err != nil {
		l.forget(run.RunID)
		return fmt.Errorf("sandbox: register daemon token: %w", err)
	}

	spec, err := sandbox.SessionSpec(sandbox.Options{
		Image:     l.image,
		RunID:     run.RunID,
		SessionID: run.SessionID,
		Env:       l.containerEnv(run, request, daemonID, token),
		Labels:    l.labels,
		Resources: l.resources,
		Isolation: l.isolation,
	})
	if err != nil {
		l.tokens.RevokeDaemonToken(daemonID)
		l.forget(run.RunID)
		return fmt.Errorf("sandbox: build spec: %w", err)
	}

	containerID, err := l.provider.Launch(ctx, spec)
	if err != nil {
		l.tokens.RevokeDaemonToken(daemonID)
		l.forget(run.RunID)
		return fmt.Errorf("sandbox: launch: %w", err)
	}

	l.mu.Lock()
	l.launched[run.RunID] = daemonID
	l.containers[run.RunID] = containerID
	l.mu.Unlock()
	return nil
}

// containerGone reports whether the container recorded for a run no longer
// exists or has stopped. A run whose container is gone needs a fresh container;
// one whose container is still booting or running does not. An inspect error
// other than "not found" is treated as "still there" so a transient engine
// problem does not spawn a duplicate.
func (l *SandboxLauncher) containerGone(ctx context.Context, runID string) bool {
	l.mu.Lock()
	containerID := l.containers[runID]
	l.mu.Unlock()
	if containerID == "" {
		return false
	}
	instance, err := l.provider.Inspect(ctx, containerID)
	if errors.Is(err, sandbox.ErrNotFound) {
		return true
	}
	if err != nil {
		return false
	}
	if instance.Running() {
		return false
	}
	// A stopped container can never serve the run again; remove it before the
	// relaunch so a fresh container replaces it instead of piling up.
	_ = l.provider.Stop(ctx, containerID)
	return true
}

// known reports whether this process already has a launch record for the run,
// either a completed launch or one still in flight.
func (l *SandboxLauncher) known(runID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.launched[runID]
	return ok
}

// adoptExisting looks for a container the engine already runs for this run and
// records it, so a restarted control plane does not launch a duplicate. It is
// the label-based recovery half of the launch bookkeeping: the engine, not
// process memory, decides what still exists. A stopped leftover cannot serve
// the run, so it is removed and the caller launches a fresh container instead.
//
// It reports whether a running container was adopted. A listing failure is
// returned because absence cannot be proven without it; the caller defers the
// retry rather than risk a duplicate.
func (l *SandboxLauncher) adoptExisting(ctx context.Context, runID string) (bool, error) {
	if l.lister == nil {
		return false, nil
	}
	containers, err := l.lister.ListManaged(ctx)
	if err != nil {
		return false, fmt.Errorf("sandbox: list managed containers: %w", err)
	}
	for _, container := range containers {
		if container.Labels[sandbox.LabelManaged] != sandbox.ManagedSandbox {
			continue
		}
		if container.RunID != runID {
			continue
		}
		if !container.Running() {
			// A stopped leftover is dead weight; drop it so the launch below
			// creates exactly one replacement.
			_ = l.provider.Stop(ctx, container.ID)
			continue
		}
		l.mu.Lock()
		l.launched[runID] = sandboxDaemonID(runID)
		l.containers[runID] = container.ID
		l.mu.Unlock()
		return true, nil
	}
	return false, nil
}

// claim reserves the run so a concurrent or repeated miss does not launch twice.
// It returns false when the run was already claimed.
func (l *SandboxLauncher) claim(runID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.launched[runID]; ok {
		return false
	}
	// Empty value means "launch in flight"; the daemon id is filled on success.
	l.launched[runID] = ""
	return true
}

// forget releases a claim so a later retry may try again.
func (l *SandboxLauncher) forget(runID string) {
	l.mu.Lock()
	delete(l.launched, runID)
	delete(l.containers, runID)
	l.mu.Unlock()
}

// containerEnv merges the caller's env with the launch-time runtime wiring. The
// launch-time keys win: they are what makes the container reachable and keeps
// its identity in agreement with the registered daemon credential. The runtime
// name comes from the run (falling back to the placement request) so the
// container announces the same name the scheduler looked for.
func (l *SandboxLauncher) containerEnv(
	run runstore.Run,
	request PlacementRequest,
	daemonID, token string,
) map[string]string {
	env := cloneStringMap(l.env)
	env[envRuntimeInstanceID] = daemonID
	env[envRuntimeCredential] = token
	if l.gatewayAddr != "" {
		env[envMiddlewareAddress] = l.gatewayAddr
	}
	if name := strings.TrimSpace(run.RuntimeName); name != "" {
		env[envRuntimeName] = name
	} else if name := strings.TrimSpace(request.RuntimeName); name != "" {
		env[envRuntimeName] = name
	}
	// Declare the sandbox capability in the runtime itself; the SDK merges it
	// with the capabilities its driver derives, so checkpoint/waiting/session
	// are not lost.
	env[envRuntimeSandbox] = envRuntimeSandboxTrue
	return env
}

// sandboxDaemonID is the stable daemon id for one run's container. It is derived
// from the run id so the credential can be registered before launch.
func sandboxDaemonID(runID string) string { return "sandbox-" + runID }

// randomDaemonToken returns a fresh 256-bit hex credential.
func randomDaemonToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func cloneStringMap(values map[string]string) map[string]string {
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}
