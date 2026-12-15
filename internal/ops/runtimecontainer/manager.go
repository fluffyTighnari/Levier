// Package runtimecontainer manages the long-lived container that runs one
// workspace-backed Runtime.
//
// The container is intentionally separate from the one-shot sandbox executor:
// it keeps the workspace bind-mounted, runs until the operator stops it, and is
// discovered by its canonical Runtime labels.
//
// Copyright 2026 The Levier Authors.
package runtimecontainer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

// RevisionResolver resolves the source hash for one active revision.
type RevisionResolver interface {
	GetRuntimeRevision(ctx context.Context, runtimeName, revisionID string) (register.RuntimeRevision, error)
}

// StateStore persists desired container state for reconciliation.
type StateStore interface {
	SetContainerState(ctx context.Context, state runtimestore.ContainerState) error
	ListContainerStates(ctx context.Context) ([]runtimestore.ContainerState, error)
	TouchContainerState(ctx context.Context, runtimeName, role string) error
	DeleteContainerState(ctx context.Context, runtimeName, role string) error
}

// RuntimeLister is the canonical Runtime read subset used by reconcile.
type RuntimeLister interface {
	GetRuntime(ctx context.Context, name string) (runtimestore.Runtime, error)
	ListRuntimes(ctx context.Context) ([]runtimestore.Runtime, error)
}

const (
	// LabelManaged identifies containers managed by the control plane.
	LabelManaged = "levier.managed"
	// LabelRuntime identifies the canonical Runtime name.
	LabelRuntime = "levier.runtime"
	// LabelRevision identifies the active revision at launch time.
	LabelRevision = "levier.revision"
	// LabelRole identifies the runtime/workspace role.
	LabelRole = "levier.role"
	// ManagedRuntime is the LabelManaged value for long-lived Runtime containers.
	ManagedRuntime = "runtime"
	// WorkspacePath is where the Runtime workspace is mounted.
	WorkspacePath = "/workspace"
	// DefaultUser is the unprivileged uid:gid used by managed runtimes.
	DefaultUser = "65534:65534"
)

var (
	// ErrDisabled reports that container execution is not configured.
	ErrDisabled = errors.New("runtimecontainer: container execution is disabled")
	// ErrNotFound reports an unknown managed container.
	ErrNotFound = errors.New("runtimecontainer: runtime container not found")
)

// Options configures the Runtime container manager.
type Options struct {
	Enabled              bool
	Image                string
	GatewayAddr          string
	Token                string
	Network              string
	HostWorkspaceRoot    string
	HostRevisionRoot     string
	ControlWorkspaceRoot string
	ContainerPrefix      string
	InstancePrefix       string
	User                 string
	WorkspaceUser        string
	MemoryBytes          int64
	NanoCPUs             int64
	PIDsLimit            int64
	WorkspaceMemoryBytes int64
	WorkspaceNanoCPUs    int64
	WorkspacePIDsLimit   int64
	WorkspaceIdleTimeout time.Duration
	Revisions            RevisionResolver
	State                StateStore
	Runtimes             RuntimeLister
	Logger               *slog.Logger
}

// TerminalSession is one interactive shell attached to a workspace container.
type TerminalSession interface {
	io.ReadWriteCloser
	Resize(ctx context.Context, cols, rows int) error
}

// Status is one managed Runtime container's observed state.
type Status struct {
	RuntimeName string `json:"runtime_name"`
	ContainerID string `json:"container_id,omitempty"`
	State       string `json:"state"`
	Running     bool   `json:"running"`
	Revision    string `json:"revision_id,omitempty"`
}

// WorkspaceCommandResult is the bounded output of a command run in the
// writable workspace container.
type WorkspaceCommandResult struct {
	Output   string `json:"output"`
	ExitCode int    `json:"exit_code"`
}

// Manager creates and controls one container per Runtime.
type Manager struct {
	provider *sandbox.DockerProvider
	opts     Options
	// mu serializes container lifecycle operations. A terminal connection and
	// the reconciler can both try to create the workspace container; without
	// this, the second launch races the first and returns a Docker conflict.
	mu sync.Mutex
}

// New builds a Runtime container manager. An empty Docker host falls back to
// the platform default, matching the sandbox provider.
func New(dockerHost, dockerAPIVersion string, opts Options) (*Manager, error) {
	if !opts.Enabled {
		return &Manager{opts: opts}, nil
	}
	opts.Image = strings.TrimSpace(opts.Image)
	opts.GatewayAddr = strings.TrimSpace(opts.GatewayAddr)
	opts.HostWorkspaceRoot = strings.TrimSpace(opts.HostWorkspaceRoot)
	opts.HostRevisionRoot = strings.TrimSpace(opts.HostRevisionRoot)
	opts.ControlWorkspaceRoot = strings.TrimSpace(opts.ControlWorkspaceRoot)
	if opts.Image == "" {
		return nil, fmt.Errorf("runtimecontainer: image is required")
	}
	if opts.GatewayAddr == "" {
		return nil, fmt.Errorf("runtimecontainer: gateway address is required")
	}
	if strings.TrimSpace(opts.Token) == "" {
		return nil, fmt.Errorf("runtimecontainer: runtime token is required")
	}
	if opts.HostWorkspaceRoot == "" {
		return nil, fmt.Errorf("runtimecontainer: host workspace root is required")
	}
	if opts.HostRevisionRoot == "" {
		return nil, fmt.Errorf("runtimecontainer: host revision root is required")
	}
	if opts.Revisions == nil {
		return nil, fmt.Errorf("runtimecontainer: revision resolver is required")
	}
	opts.ContainerPrefix = defaultString(opts.ContainerPrefix, "levier-runtime-")
	opts.InstancePrefix = defaultString(opts.InstancePrefix, "runtime-")
	opts.User = defaultString(opts.User, DefaultUser)
	opts.WorkspaceUser = defaultString(opts.WorkspaceUser, "0:0")
	if opts.MemoryBytes <= 0 {
		opts.MemoryBytes = 512 << 20
	}
	if opts.NanoCPUs <= 0 {
		opts.NanoCPUs = 1_000_000_000
	}
	if opts.PIDsLimit <= 0 {
		opts.PIDsLimit = 256
	}
	if opts.WorkspaceMemoryBytes <= 0 {
		opts.WorkspaceMemoryBytes = 1 << 30
	}
	if opts.WorkspaceNanoCPUs <= 0 {
		opts.WorkspaceNanoCPUs = 1_000_000_000
	}
	if opts.WorkspacePIDsLimit <= 0 {
		opts.WorkspacePIDsLimit = 256
	}
	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{
		Host:       dockerHost,
		APIVersion: dockerAPIVersion,
	})
	if err != nil {
		return nil, fmt.Errorf("runtimecontainer: create docker provider: %w", err)
	}
	return &Manager{provider: provider, opts: opts}, nil
}

// Enabled reports whether managed Runtime containers are configured.
func (m *Manager) Enabled() bool {
	return m != nil && m.provider != nil && m.opts.Enabled
}

// Ensure starts the Runtime container if it is not already running. The
// container mounts the active revision read-only; the writable workspace is
// owned by the separate workspace container.
func (m *Manager) Ensure(ctx context.Context, runtime runtimestore.Runtime) (Status, error) {
	if !m.Enabled() {
		return Status{}, ErrDisabled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(runtime.ActiveRevisionID) == "" {
		return Status{}, fmt.Errorf("runtimecontainer: runtime %s has no active revision", runtime.RuntimeName)
	}
	revision, err := m.opts.Revisions.GetRuntimeRevision(ctx, runtime.RuntimeName, runtime.ActiveRevisionID)
	if err != nil {
		return Status{}, fmt.Errorf("runtimecontainer: resolve active revision: %w", err)
	}
	if strings.TrimSpace(revision.SourceHash) == "" {
		return Status{}, fmt.Errorf("runtimecontainer: revision %s has no source hash", runtime.ActiveRevisionID)
	}
	name := m.containerName(runtime.RuntimeName)
	if status, err := m.statusByName(ctx, runtime.RuntimeName, name); err == nil {
		if status.Running && status.Revision == runtime.ActiveRevisionID {
			m.setState(ctx, runtime.RuntimeName, "runtime", "running", status.ContainerID, runtime.ActiveRevisionID, "running", "")
			return status, nil
		}
		if err := m.provider.Stop(ctx, name); err != nil {
			return Status{}, fmt.Errorf("runtimecontainer: remove stale container: %w", err)
		}
	} else if !errors.Is(err, sandbox.ErrNotFound) && !errors.Is(err, ErrNotFound) {
		return Status{}, err
	}

	hostRevision := filepath.Join(m.opts.HostRevisionRoot, revision.SourceHash)
	mounts := []sandbox.ContainerMount{{
		Type: "bind", Source: hostRevision, Target: WorkspacePath, ReadOnly: true,
	}}
	if m.workspaceVenvExists(runtime.RuntimeName) {
		mounts = append(mounts, sandbox.ContainerMount{
			Type:     "bind",
			Source:   filepath.Join(m.opts.HostWorkspaceRoot, runtime.RuntimeName, "current", ".venv"),
			Target:   "/venv",
			ReadOnly: true,
		})
	}
	env := m.runtimeEnv(runtime)
	labels := map[string]string{
		LabelManaged:  ManagedRuntime,
		LabelRuntime:  runtime.RuntimeName,
		LabelRevision: runtime.ActiveRevisionID,
		LabelRole:     "runtime",
	}
	containerID, err := m.provider.LaunchContainer(ctx, sandbox.ContainerSpec{
		Image:          m.opts.Image,
		Name:           name,
		User:           m.opts.User,
		WorkingDir:     WorkspacePath,
		Entrypoint:     []string{"/bin/sh", "-c", runtimeEntrypoint(runtime.Entrypoint)},
		Env:            env,
		Labels:         labels,
		Mounts:         mounts,
		MemoryBytes:    m.opts.MemoryBytes,
		NanoCPUs:       m.opts.NanoCPUs,
		PIDsLimit:      m.opts.PIDsLimit,
		ReadonlyRootfs: true,
		Tmpfs:          map[string]string{"/tmp": "rw,nosuid,nodev,size=256m"},
		NetworkMode:    m.opts.Network,
		CapDrop:        []string{"ALL"},
		SecurityOpt:    []string{"no-new-privileges"},
		IpcMode:        "none",
	})
	if err != nil {
		return Status{}, fmt.Errorf("runtimecontainer: start %s: %w", runtime.RuntimeName, err)
	}
	m.setState(ctx, runtime.RuntimeName, "runtime", "running", containerID, runtime.ActiveRevisionID, "running", "")
	return Status{
		RuntimeName: runtime.RuntimeName,
		ContainerID: containerID,
		State:       string(sandbox.StatusRunning),
		Running:     true,
		Revision:    runtime.ActiveRevisionID,
	}, nil
}

func (m *Manager) workspaceVenvExists(runtimeName string) bool {
	if strings.TrimSpace(m.opts.ControlWorkspaceRoot) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(m.opts.ControlWorkspaceRoot, runtimeName, "current", ".venv"))
	return err == nil && info.IsDir()
}

// Stop force-removes the Runtime container.
func (m *Manager) Stop(ctx context.Context, runtimeName string) error {
	if !m.Enabled() {
		return ErrDisabled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.provider.Stop(ctx, m.containerName(runtimeName)); err != nil {
		return fmt.Errorf("runtimecontainer: stop %s: %w", runtimeName, err)
	}
	m.setState(ctx, runtimeName, "runtime", "stopped", "", "", "stopped", "")
	return nil
}

// EnsureWorkspace starts the writable workspace container used by terminals
// and dependency installation.
func (m *Manager) EnsureWorkspace(ctx context.Context, runtime runtimestore.Runtime) (Status, error) {
	if !m.Enabled() {
		return Status{}, ErrDisabled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	name := m.workspaceContainerName(runtime.RuntimeName)
	if status, err := m.statusByName(ctx, runtime.RuntimeName, name); err == nil {
		if status.Running {
			m.setState(ctx, runtime.RuntimeName, "workspace", "running", status.ContainerID, runtime.ActiveRevisionID, "running", "")
			return status, nil
		}
		if err := m.provider.Stop(ctx, name); err != nil {
			return Status{}, fmt.Errorf("runtimecontainer: remove stopped workspace container: %w", err)
		}
	} else if !errors.Is(err, sandbox.ErrNotFound) && !errors.Is(err, ErrNotFound) {
		return Status{}, err
	}
	hostWorkspace := filepath.Join(m.opts.HostWorkspaceRoot, runtime.RuntimeName, "current")
	containerID, err := m.provider.LaunchContainer(ctx, sandbox.ContainerSpec{
		Image:      m.opts.Image,
		Name:       name,
		User:       m.opts.WorkspaceUser,
		WorkingDir: WorkspacePath,
		Entrypoint: []string{"sleep"},
		Cmd:        []string{"infinity"},
		Env: map[string]string{
			"HOME": "/tmp",
			"TERM": "xterm-256color",
		},
		Labels: map[string]string{
			LabelManaged: ManagedRuntime,
			LabelRuntime: runtime.RuntimeName,
			LabelRole:    "workspace",
		},
		Mounts: []sandbox.ContainerMount{{
			Type: "bind", Source: hostWorkspace, Target: WorkspacePath,
		}},
		MemoryBytes:    m.opts.WorkspaceMemoryBytes,
		NanoCPUs:       m.opts.WorkspaceNanoCPUs,
		PIDsLimit:      m.opts.WorkspacePIDsLimit,
		ReadonlyRootfs: true,
		Tmpfs:          map[string]string{"/tmp": "rw,nosuid,nodev,size=512m"},
		NetworkMode:    m.opts.Network,
		CapDrop:        []string{"ALL"},
		SecurityOpt:    []string{"no-new-privileges"},
		IpcMode:        "none",
	})
	if err != nil {
		return Status{}, fmt.Errorf("runtimecontainer: start workspace %s: %w", runtime.RuntimeName, err)
	}
	m.setState(ctx, runtime.RuntimeName, "workspace", "running", containerID, runtime.ActiveRevisionID, "running", "")
	return Status{
		RuntimeName: runtime.RuntimeName,
		ContainerID: containerID,
		State:       string(sandbox.StatusRunning),
		Running:     true,
		Revision:    runtime.ActiveRevisionID,
	}, nil
}

// RunWorkspaceCommand starts the workspace container if needed and runs one
// bounded command in it. It is used for dependency setup such as creating a
// workspace-local virtual environment.
func (m *Manager) RunWorkspaceCommand(ctx context.Context, runtime runtimestore.Runtime, script string, timeout time.Duration) (WorkspaceCommandResult, error) {
	if !m.Enabled() {
		return WorkspaceCommandResult{}, ErrDisabled
	}
	if strings.TrimSpace(script) == "" {
		return WorkspaceCommandResult{}, fmt.Errorf("runtimecontainer: workspace command is required")
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	status, err := m.EnsureWorkspace(ctx, runtime)
	if err != nil {
		return WorkspaceCommandResult{}, err
	}
	if strings.TrimSpace(status.ContainerID) == "" {
		return WorkspaceCommandResult{}, fmt.Errorf("runtimecontainer: workspace container has no id")
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := m.provider.ExecContainer(commandCtx, status.ContainerID,
		[]string{"/bin/sh", "-lc", script}, nil, WorkspacePath)
	if err != nil {
		return WorkspaceCommandResult{}, fmt.Errorf("runtimecontainer: run workspace command: %w", err)
	}
	return WorkspaceCommandResult{Output: result.Output, ExitCode: result.ExitCode}, nil
}

// Terminal attaches an interactive shell to the Runtime workspace container.
func (m *Manager) Terminal(ctx context.Context, runtime runtimestore.Runtime, cols, rows int) (TerminalSession, error) {
	if _, err := m.EnsureWorkspace(ctx, runtime); err != nil {
		return nil, err
	}
	_ = m.TouchWorkspace(ctx, runtime.RuntimeName)
	session, err := m.provider.StartExec(ctx, m.workspaceContainerName(runtime.RuntimeName),
		[]string{"/bin/sh"}, map[string]string{
			"HOME": "/tmp",
			"TERM": "xterm-256color",
		}, WorkspacePath, true, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("runtimecontainer: terminal %s: %w", runtime.RuntimeName, err)
	}
	return session, nil
}

// TouchWorkspace marks workspace activity, delaying idle reaping.
func (m *Manager) TouchWorkspace(ctx context.Context, runtimeName string) error {
	if !m.Enabled() {
		return ErrDisabled
	}
	if m.opts.State == nil {
		return nil
	}
	return m.opts.State.TouchContainerState(ctx, runtimeName, "workspace")
}

// StopWorkspace force-removes the workspace container.
func (m *Manager) StopWorkspace(ctx context.Context, runtimeName string) error {
	if !m.Enabled() {
		return ErrDisabled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.provider.Stop(ctx, m.workspaceContainerName(runtimeName)); err != nil {
		return fmt.Errorf("runtimecontainer: stop workspace %s: %w", runtimeName, err)
	}
	m.setState(ctx, runtimeName, "workspace", "stopped", "", "", "stopped", "")
	return nil
}

func (m *Manager) workspaceContainerName(runtimeName string) string {
	return m.opts.ContainerPrefix + "workspace-" + runtimeName
}

// Reconcile compares persisted desired state, canonical Runtimes, and Docker
// labels. It recreates missing containers, removes orphans, and stops rows
// whose Runtime no longer exists.
func (m *Manager) Reconcile(ctx context.Context) error {
	if !m.Enabled() || m.opts.State == nil || m.opts.Runtimes == nil {
		return nil
	}
	states, err := m.opts.State.ListContainerStates(ctx)
	if err != nil {
		return err
	}
	allRuntimes, err := m.opts.Runtimes.ListRuntimes(ctx)
	if err != nil {
		return err
	}
	runtimeMap := make(map[string]runtimestore.Runtime)
	for _, runtime := range allRuntimes {
		if runtime.ExecutionKind == runtimestore.ExecutionContainer {
			runtimeMap[strings.ToLower(runtime.RuntimeName)] = runtime
		}
	}
	key := func(name, role string) string {
		return strings.ToLower(name) + "|" + role
	}
	stateMap := make(map[string]runtimestore.ContainerState, len(states))
	for _, state := range states {
		stateMap[key(state.RuntimeName, state.Role)] = state
	}

	containers, err := m.provider.ListByLabel(ctx, LabelManaged, ManagedRuntime)
	if err != nil {
		return fmt.Errorf("runtimecontainer: list managed containers: %w", err)
	}
	for _, container := range containers {
		name := strings.ToLower(strings.TrimSpace(container.Labels[LabelRuntime]))
		role := strings.TrimSpace(container.Labels[LabelRole])
		if name == "" || (role != "runtime" && role != "workspace") {
			_ = m.provider.Stop(ctx, container.ID)
			continue
		}
		if _, ok := runtimeMap[name]; !ok {
			_ = m.provider.Stop(ctx, container.ID)
			continue
		}
		if _, ok := stateMap[key(name, role)]; !ok {
			desired := "stopped"
			if container.Status == sandbox.StatusRunning {
				desired = "running"
			}
			state := runtimestore.ContainerState{
				RuntimeName: name, Role: role, DesiredState: desired,
				ContainerID: container.ID, RevisionID: container.Labels[LabelRevision],
				ActualState: string(container.Status),
			}
			if err := m.opts.State.SetContainerState(ctx, state); err == nil {
				stateMap[key(name, role)] = state
			}
		}
	}

	for _, state := range states {
		if _, ok := runtimeMap[strings.ToLower(state.RuntimeName)]; ok {
			continue
		}
		_ = m.provider.Stop(ctx, m.containerName(state.RuntimeName))
		_ = m.provider.Stop(ctx, m.workspaceContainerName(state.RuntimeName))
		_ = m.opts.State.DeleteContainerState(ctx, state.RuntimeName, state.Role)
	}

	var firstErr error
	for name, runtime := range runtimeMap {
		runtimeState, hasRuntime := stateMap[key(name, "runtime")]
		if hasRuntime {
			if runtimeState.DesiredState == "running" {
				if _, err := m.Ensure(ctx, runtime); err != nil && firstErr == nil {
					firstErr = err
				}
			} else {
				_ = m.Stop(ctx, runtime.RuntimeName)
			}
		}
		workspaceState, hasWorkspace := stateMap[key(name, "workspace")]
		if hasWorkspace {
			if workspaceState.DesiredState == "running" {
				if m.opts.WorkspaceIdleTimeout > 0 &&
					!workspaceState.LastUsedAt.IsZero() &&
					time.Since(workspaceState.LastUsedAt) > m.opts.WorkspaceIdleTimeout {
					_ = m.StopWorkspace(ctx, runtime.RuntimeName)
				} else if _, err := m.EnsureWorkspace(ctx, runtime); err != nil && firstErr == nil {
					firstErr = err
				}
			} else {
				_ = m.StopWorkspace(ctx, runtime.RuntimeName)
			}
		}
	}
	return firstErr
}

// RunReconciler runs Reconcile immediately and then on an interval until ctx is
// cancelled.
func (m *Manager) RunReconciler(ctx context.Context, interval time.Duration, logger *slog.Logger) {
	if !m.Enabled() || m.opts.State == nil || m.opts.Runtimes == nil {
		return
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	reconcile := func() {
		if err := m.Reconcile(ctx); err != nil && logger != nil {
			logger.Warn("runtime container reconcile failed", "err", err)
		}
	}
	reconcile()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reconcile()
		}
	}
}

func (m *Manager) setState(ctx context.Context, runtimeName, role, desired, containerID, revisionID, actual, lastError string) {
	if m.opts.State == nil {
		return
	}
	err := m.opts.State.SetContainerState(ctx, runtimestore.ContainerState{
		RuntimeName: runtimeName, Role: role, DesiredState: desired,
		ContainerID: containerID, RevisionID: revisionID,
		ActualState: actual, LastError: lastError,
	})
	if err != nil && m.opts.Logger != nil {
		m.opts.Logger.Warn("persist runtime container state failed",
			"runtime", runtimeName, "role", role, "err", err)
	}
}

func runtimeEntrypoint(entrypoint string) string {
	script := "/venv/bin/python"
	fallback := "python"
	target := WorkspacePath + "/" + filepath.ToSlash(entrypoint)
	return fmt.Sprintf(
		"if [ -x %s ] && %s -c 'import levier_runtime' >/dev/null 2>&1; then exec %s %s; else exec %s %s; fi",
		script, script, script, target, fallback, target,
	)
}

// Restart stops and starts the Runtime container.
func (m *Manager) Restart(ctx context.Context, runtime runtimestore.Runtime) (Status, error) {
	if !m.Enabled() {
		return Status{}, ErrDisabled
	}
	if err := m.Stop(ctx, runtime.RuntimeName); err != nil && !errors.Is(err, sandbox.ErrNotFound) {
		return Status{}, err
	}
	return m.Ensure(ctx, runtime)
}

// Status inspects the Runtime's managed container.
func (m *Manager) Status(ctx context.Context, runtimeName string) (Status, error) {
	if !m.Enabled() {
		return Status{}, ErrDisabled
	}
	return m.statusByName(ctx, runtimeName, m.containerName(runtimeName))
}

// Logs returns the tail of the Runtime container's stdout/stderr.
func (m *Manager) Logs(ctx context.Context, runtimeName string, tail int) (string, error) {
	if !m.Enabled() {
		return "", ErrDisabled
	}
	logs, err := m.provider.ContainerLogs(ctx, m.containerName(runtimeName), tail)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such container") {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("runtimecontainer: logs %s: %w", runtimeName, err)
	}
	return logs, nil
}

func (m *Manager) statusByName(ctx context.Context, runtimeName, name string) (Status, error) {
	instance, err := m.provider.Inspect(ctx, name)
	if errors.Is(err, sandbox.ErrNotFound) {
		return Status{}, ErrNotFound
	}
	if err != nil {
		return Status{}, fmt.Errorf("runtimecontainer: inspect %s: %w", runtimeName, err)
	}
	return Status{
		RuntimeName: runtimeName,
		ContainerID: instance.ID,
		State:       string(instance.Status),
		Running:     instance.Status == sandbox.StatusRunning,
		Revision:    instance.Labels[LabelRevision],
	}, nil
}

func (m *Manager) runtimeEnv(runtime runtimestore.Runtime) map[string]string {
	maxRuns := runtime.MaxConcurrentRuns
	if maxRuns <= 0 {
		maxRuns = 4
	}
	env := map[string]string{
		"LEVIER_MIDDLEWARE_ADDRESS":          m.opts.GatewayAddr,
		"LEVIER_RUNTIME_NAME":                runtime.RuntimeName,
		"LEVIER_RUNTIME_INSTANCE_ID":         m.opts.InstancePrefix + runtime.RuntimeName,
		"LEVIER_RUNTIME_TOKEN":               m.opts.Token,
		"LEVIER_RUNTIME_TYPE":                "normal",
		"LEVIER_RUNTIME_MAX_CONCURRENT_RUNS": fmt.Sprintf("%d", maxRuns),
		"PYTHONUNBUFFERED":                   "1",
		"PYTHONDONTWRITEBYTECODE":            "1",
		"HOME":                               "/tmp",
	}
	if labels := encodeLabels(runtime.Labels); labels != "" {
		env["LEVIER_RUNTIME_LABELS"] = labels
	}
	return env
}

func (m *Manager) containerName(runtimeName string) string {
	return m.opts.ContainerPrefix + runtimeName
}

func encodeLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+labels[key])
	}
	return strings.Join(parts, ",")
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
