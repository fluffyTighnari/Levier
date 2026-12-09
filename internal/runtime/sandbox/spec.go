// Levier — internal/runtime/sandbox
//
// Container specification for a sandbox runtime: the durable session volume,
// the environment that points the SDK at it, resource limits, and labels.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	// SessionVolume is the named volume that outlives any one sandbox container.
	// A container is disposable; the conversation is not.
	SessionVolume = "levier_sessions"
	// SessionPath is where the volume is mounted inside the container.
	SessionPath = "/sessions"

	// EnvSessionStore and EnvSessionPath let the runtime SDK find the mounted
	// volume through its normal configuration, so the entry point does not have
	// to hard-code a store.
	EnvSessionStore  = "LEVIER_SESSION_STORE"
	EnvSessionPath   = "LEVIER_SESSION_PATH"
	SessionStoreFile = "file"

	// Labels let the control plane find and reap sandbox containers later.
	LabelManaged   = "levier.managed"
	LabelRun       = "levier.run"
	LabelSession   = "levier.session"
	ManagedSandbox = "sandbox"

	// Defaults keep a runaway runtime from taking the host with it.
	DefaultMemoryBytes int64 = 512 << 20
	DefaultNanoCPUs    int64 = 1_000_000_000
	DefaultPIDsLimit   int64 = 256

	// WorkspacePath is the writable scratch dir inside the container. The root
	// filesystem is read-only, so this is where a run may write; it lives on
	// tmpfs and disappears with the container.
	WorkspacePath = "/workspace"
	// TempPath is the tmpfs the runtime uses for ephemeral files.
	TempPath = "/tmp"

	// DefaultUser is the unprivileged uid:gid a sandbox runs as. A sandbox must
	// not run as root, so this is the default and root is rejected outright.
	DefaultUser = "65534:65534"

	// InitUser is the root identity of the one-shot session-volume initializer.
	// It exists only to chown the mounted volume to the sandbox user before the
	// runtime starts; the runtime itself still runs as a non-root user.
	InitUser = "0:0"

	// NetworkNone denies all egress. A sandbox that must call back to the
	// gateway attaches a dedicated, egress-filtered network instead; an
	// allowlist is only meaningful on such a network.
	NetworkNone = "none"

	// DefaultCapDrop drops every Linux capability. A runtime is an ordinary
	// unprivileged process; it needs none of them.
	DefaultCapDrop = "ALL"
	// DefaultSecurityOpt keeps a setuid/fscaps binary from gaining privileges.
	DefaultSecurityOpt = "no-new-privileges"
	// DefaultIpcMode isolates the container from the host and other containers'
	// IPC namespaces.
	DefaultIpcMode = "none"
)

const (
	defaultWorkspaceTmpfs = "rw,noexec,nosuid,nodev,size=256m"
	defaultTempTmpfs      = "rw,noexec,nosuid,nodev,size=64m"
)

// Mount is one volume attached to a container.
type Mount struct {
	Type   string
	Source string
	Target string
}

// Resources are the per-container limits. A zero field means "use the default".
type Resources struct {
	MemoryBytes int64
	NanoCPUs    int64
	PIDsLimit   int64
}

// NetworkPolicy is the sandbox's egress boundary. The Docker engine does not
// filter egress per container, so a non-empty allowlist is only accepted on a
// dedicated user-defined network whose rules enforce it (the container joins
// that network via Mode). The empty policy is deny-all ("none"), the safe
// default for a container that should only ever talk to the gateway.
type NetworkPolicy struct {
	// Mode is the Docker network mode. Empty defaults to NetworkNone.
	Mode string
	// Allowlist is the host[:port] set the network must permit. It is the
	// declarative contract for whoever provisions that network; the container
	// spec cannot widen it on its own.
	Allowlist []string
}

// Isolation is the hardening every sandbox container carries: a read-only root
// filesystem, an unprivileged user, no Linux capabilities, no privilege
// escalation, an isolated IPC namespace, writable tmpfs scratch dirs, and an
// egress boundary. Resource limits live in Resources.
type Isolation struct {
	User    string
	Tmpfs   map[string]string
	Network NetworkPolicy
	// CapDrop is the set of Linux capabilities removed from the container. It
	// defaults to ALL; a direct Spec cannot start a fully-capable container.
	CapDrop []string
	// SecurityOpt is the set of engine security options. It defaults to
	// no-new-privileges.
	SecurityOpt []string
	// IpcMode is the container IPC namespace. It defaults to "none".
	IpcMode string
}

// Spec is everything needed to create one sandbox container. It is pure data:
// a Docker client consumes it, but building it does not need a Docker daemon.
type Spec struct {
	Image     string
	Env       map[string]string
	Mounts    []Mount
	Resources Resources
	Isolation Isolation
	Labels    map[string]string
}

// SessionMount returns the mount that carries the durable session volume, if
// the spec has one. It is what the one-shot initializer chowns before the
// runtime starts.
func (s Spec) SessionMount() (Mount, bool) {
	for _, mount := range s.Mounts {
		if mount.Target == SessionPath {
			return mount, true
		}
	}
	return Mount{}, false
}

// Options are the caller-controlled parts of a sandbox container. The session
// wiring is not here because it is not optional for a session sandbox.
type Options struct {
	Image     string
	RunID     string
	SessionID string
	// Env carries the address, credential, and capability parameters the
	// runtime needs. The two session variables are always set by SessionSpec.
	Env       map[string]string
	Labels    map[string]string
	Resources Resources
	// Isolation overrides the hardening defaults. Zero fields fall back to the
	// safe defaults; root users and a writable root filesystem are never
	// allowed.
	Isolation Isolation
}

// SessionSpec builds the spec for a sandbox container that keeps its session
// conversation on the host volume. The store environment is derived from the
// mount rather than trusted from the caller: a container must never be told to
// use a store its volume does not hold.
func SessionSpec(opts Options) (Spec, error) {
	image := strings.TrimSpace(opts.Image)
	if image == "" {
		return Spec{}, fmt.Errorf("sandbox: image is required")
	}

	env := make(map[string]string, len(opts.Env)+2)
	for key, value := range opts.Env {
		env[key] = value
	}
	env[EnvSessionStore] = SessionStoreFile
	env[EnvSessionPath] = SessionPath

	labels := map[string]string{LabelManaged: ManagedSandbox}
	for key, value := range opts.Labels {
		labels[key] = value
	}
	if opts.RunID != "" {
		labels[LabelRun] = opts.RunID
	}
	if opts.SessionID != "" {
		labels[LabelSession] = opts.SessionID
	}

	return Spec{
		Image: image,
		Env:   env,
		Mounts: []Mount{{
			Type:   "volume",
			Source: SessionVolume,
			Target: SessionPath,
		}},
		Resources: withDefaults(opts.Resources),
		Isolation: isolationWithDefaults(opts.Isolation),
		Labels:    labels,
	}, nil
}

// Validate checks the invariants a sandbox container must satisfy before it is
// created. It does not require a daemon, so a caller can reject a bad spec early.
func (s Spec) Validate() error {
	if strings.TrimSpace(s.Image) == "" {
		return fmt.Errorf("sandbox: image is required")
	}
	if s.Resources.MemoryBytes < 0 || s.Resources.NanoCPUs < 0 || s.Resources.PIDsLimit < 0 {
		return fmt.Errorf("sandbox: resource limits must not be negative")
	}
	for _, mount := range s.Mounts {
		if !strings.HasPrefix(mount.Target, "/") {
			return fmt.Errorf("sandbox: mount target %q must be absolute", mount.Target)
		}
		if mount.Source == "" {
			return fmt.Errorf("sandbox: mount target %q has no source", mount.Target)
		}
	}
	if s.Env[EnvSessionStore] == "" || s.Env[EnvSessionPath] == "" {
		return fmt.Errorf("sandbox: session store environment is incomplete")
	}
	if err := s.Isolation.validate(); err != nil {
		return err
	}
	return nil
}

// RunArgs renders the spec as `docker run` arguments. The key wiring the path
// document shows by hand (-v levier_sessions:/sessions, -e ...) comes from one
// place here instead of being retyped at every call site.
func (s Spec) RunArgs() []string {
	s = s.withIsolationDefaults()
	args := make([]string, 0, 1+2*len(s.Mounts)+2*len(s.Env)+2*len(s.Labels)+2*len(s.Isolation.Tmpfs)+12)
	args = append(args, "--read-only")
	if user := strings.TrimSpace(s.Isolation.User); user != "" {
		args = append(args, "--user", user)
		args = append(args, "--workdir", WorkspacePath)
	}
	for _, path := range sortedKeys(s.Isolation.Tmpfs) {
		args = append(args, "--tmpfs", path+":"+s.Isolation.Tmpfs[path])
	}
	if mode := strings.TrimSpace(s.Isolation.Network.Mode); mode != "" {
		args = append(args, "--network", mode)
	}
	for _, capability := range s.Isolation.CapDrop {
		args = append(args, "--cap-drop", capability)
	}
	for _, option := range s.Isolation.SecurityOpt {
		args = append(args, "--security-opt", option)
	}
	if ipc := strings.TrimSpace(s.Isolation.IpcMode); ipc != "" {
		args = append(args, "--ipc", ipc)
	}
	for _, mount := range s.Mounts {
		args = append(args, "--volume", mount.Source+":"+mount.Target)
	}
	for _, key := range sortedKeys(s.Env) {
		args = append(args, "--env", key+"="+s.Env[key])
	}
	resources := withDefaults(s.Resources)
	if resources.MemoryBytes > 0 {
		args = append(args, "--memory", strconv.FormatInt(resources.MemoryBytes, 10))
	}
	if resources.NanoCPUs > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(resources.NanoCPUs)/1e9, 'f', -1, 64))
	}
	if resources.PIDsLimit > 0 {
		args = append(args, "--pids-limit", strconv.FormatInt(resources.PIDsLimit, 10))
	}
	for _, key := range sortedKeys(s.Labels) {
		args = append(args, "--label", key+"="+s.Labels[key])
	}
	args = append(args, s.Image)
	return args
}

// withResourceDefaults fills zero limits with the same safe defaults SessionSpec
// uses. Callers that build a Spec directly (not through SessionSpec) must not
// be able to create an unlimited container just by leaving the fields zero.
func (s Spec) withResourceDefaults() Spec {
	s.Resources = withDefaults(s.Resources)
	return s
}

// withIsolationDefaults fills the hardening fields the same way SessionSpec
// does, so a caller that builds a Spec by hand cannot accidentally run an
// unhardened container by leaving them zero.
func (s Spec) withIsolationDefaults() Spec {
	s.Isolation = isolationWithDefaults(s.Isolation)
	return s
}

func isolationWithDefaults(isolation Isolation) Isolation {
	if strings.TrimSpace(isolation.User) == "" {
		isolation.User = DefaultUser
	}
	tmpfs := make(map[string]string, len(isolation.Tmpfs)+2)
	for path, options := range isolation.Tmpfs {
		tmpfs[path] = options
	}
	if _, ok := tmpfs[WorkspacePath]; !ok {
		tmpfs[WorkspacePath] = defaultWorkspaceTmpfs
	}
	if _, ok := tmpfs[TempPath]; !ok {
		tmpfs[TempPath] = defaultTempTmpfs
	}
	isolation.Tmpfs = tmpfs
	if strings.TrimSpace(isolation.Network.Mode) == "" {
		isolation.Network.Mode = NetworkNone
	}
	if len(isolation.CapDrop) == 0 {
		isolation.CapDrop = []string{DefaultCapDrop}
	} else {
		isolation.CapDrop = append([]string(nil), isolation.CapDrop...)
	}
	if len(isolation.SecurityOpt) == 0 {
		isolation.SecurityOpt = []string{DefaultSecurityOpt}
	} else {
		isolation.SecurityOpt = append([]string(nil), isolation.SecurityOpt...)
	}
	if strings.TrimSpace(isolation.IpcMode) == "" {
		isolation.IpcMode = DefaultIpcMode
	}
	return isolation
}

// validate enforces that a sandbox can never be started without its hardening:
// non-root, a tmpfs workspace on top of a read-only root, and an egress policy
// whose allowlist only claims what its network can actually enforce.
func (i Isolation) validate() error {
	user := strings.TrimSpace(i.User)
	if user == "" {
		return fmt.Errorf("sandbox: non-root user is required")
	}
	if isRootUser(user) {
		return fmt.Errorf("sandbox: sandbox must not run as root (user %q)", user)
	}
	if _, ok := i.Tmpfs[WorkspacePath]; !ok {
		return fmt.Errorf("sandbox: workspace %q must be a tmpfs mount", WorkspacePath)
	}
	for path := range i.Tmpfs {
		if !strings.HasPrefix(path, "/") || path == "/" {
			return fmt.Errorf("sandbox: tmpfs path %q must be a non-root absolute path", path)
		}
	}
	mode := strings.TrimSpace(i.Network.Mode)
	if mode == "" {
		return fmt.Errorf("sandbox: network mode is required")
	}
	for _, host := range i.Network.Allowlist {
		if err := validateEgressHost(host); err != nil {
			return err
		}
	}
	if len(i.Network.Allowlist) > 0 && !networkEnforcesEgress(mode) {
		return fmt.Errorf("sandbox: egress allowlist needs an egress-filtered network, got mode %q", mode)
	}
	if len(i.CapDrop) == 0 {
		return fmt.Errorf("sandbox: capability drop list is required")
	}
	for _, capability := range i.CapDrop {
		if strings.TrimSpace(capability) == "" {
			return fmt.Errorf("sandbox: capability drop entry is empty")
		}
	}
	for _, option := range i.SecurityOpt {
		if strings.TrimSpace(option) == "" {
			return fmt.Errorf("sandbox: security option entry is empty")
		}
	}
	if strings.TrimSpace(i.IpcMode) == "" {
		return fmt.Errorf("sandbox: ipc mode is required")
	}
	return nil
}

func isRootUser(user string) bool {
	uid := user
	if index := strings.IndexByte(uid, ':'); index >= 0 {
		uid = uid[:index]
	}
	uid = strings.TrimSpace(uid)
	return uid == "" || uid == "0" || strings.EqualFold(uid, "root")
}

// networkEnforcesEgress reports whether a network mode is one whose operator can
// apply an egress allowlist. The built-in modes cannot; only a dedicated
// user-defined network can be provisioned with per-destination rules.
func networkEnforcesEgress(mode string) bool {
	switch mode {
	case "", NetworkNone, "host", "bridge", "default", "nat":
		return false
	}
	return true
}

func validateEgressHost(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("sandbox: egress allowlist entry is empty")
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, " \t/") {
		return fmt.Errorf("sandbox: egress allowlist entry %q must be host[:port]", host)
	}
	return nil
}

func withDefaults(resources Resources) Resources {
	if resources.MemoryBytes <= 0 {
		resources.MemoryBytes = DefaultMemoryBytes
	}
	if resources.NanoCPUs <= 0 {
		resources.NanoCPUs = DefaultNanoCPUs
	}
	if resources.PIDsLimit <= 0 {
		resources.PIDsLimit = DefaultPIDsLimit
	}
	return resources
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
