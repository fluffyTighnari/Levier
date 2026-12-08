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

// Spec is everything needed to create one sandbox container. It is pure data:
// a Docker client consumes it, but building it does not need a Docker daemon.
type Spec struct {
	Image     string
	Env       map[string]string
	Mounts    []Mount
	Resources Resources
	Labels    map[string]string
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
	return nil
}

// RunArgs renders the spec as `docker run` arguments. The key wiring the path
// document shows by hand (-v levier_sessions:/sessions, -e ...) comes from one
// place here instead of being retyped at every call site.
func (s Spec) RunArgs() []string {
	args := make([]string, 0, 1+2*len(s.Mounts)+2*len(s.Env)+2*len(s.Labels)+6)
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
