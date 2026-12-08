// Levier — internal/runtime/sandbox
//
// Session volume, environment, limits, and label tests.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"reflect"
	"strings"
	"testing"
)

func TestSessionSpecWiresDurableSessionVolume(t *testing.T) {
	spec, err := SessionSpec(Options{
		Image:     "levier-react:1.4.2",
		RunID:     "run-1",
		SessionID: "session-1",
	})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}

	wantMounts := []Mount{{Type: "volume", Source: SessionVolume, Target: SessionPath}}
	if !reflect.DeepEqual(spec.Mounts, wantMounts) {
		t.Fatalf("Mounts = %#v, want %#v", spec.Mounts, wantMounts)
	}
	if got := spec.Env[EnvSessionStore]; got != SessionStoreFile {
		t.Fatalf("%s = %q, want %q", EnvSessionStore, got, SessionStoreFile)
	}
	if got := spec.Env[EnvSessionPath]; got != SessionPath {
		t.Fatalf("%s = %q, want %q", EnvSessionPath, got, SessionPath)
	}
	if got := spec.Labels[LabelManaged]; got != ManagedSandbox {
		t.Fatalf("%s = %q, want %q", LabelManaged, got, ManagedSandbox)
	}
	if got := spec.Labels[LabelRun]; got != "run-1" {
		t.Fatalf("%s = %q, want %q", LabelRun, got, "run-1")
	}
	if got := spec.Labels[LabelSession]; got != "session-1" {
		t.Fatalf("%s = %q, want %q", LabelSession, got, "session-1")
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestSessionSpecForcesStoreToMatchVolume(t *testing.T) {
	spec, err := SessionSpec(Options{
		Image: "image",
		Env: map[string]string{
			EnvSessionStore:             "none",
			EnvSessionPath:              "/tmp/elsewhere",
			"LEVIER_MIDDLEWARE_ADDRESS": "levier:9090",
		},
	})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	if got := spec.Env[EnvSessionStore]; got != SessionStoreFile {
		t.Fatalf("%s = %q, want %q (caller override must not win)", EnvSessionStore, got, SessionStoreFile)
	}
	if got := spec.Env[EnvSessionPath]; got != SessionPath {
		t.Fatalf("%s = %q, want %q (caller override must not win)", EnvSessionPath, got, SessionPath)
	}
	if got := spec.Env["LEVIER_MIDDLEWARE_ADDRESS"]; got != "levier:9090" {
		t.Fatalf("caller env was dropped: got %q", got)
	}
}

func TestSessionSpecRequiresImage(t *testing.T) {
	for _, image := range []string{"", "   "} {
		if _, err := SessionSpec(Options{Image: image}); err == nil {
			t.Fatalf("SessionSpec(image=%q) error = nil, want error", image)
		}
	}
}

func TestSessionSpecAppliesAndOverridesResourceDefaults(t *testing.T) {
	defaulted, err := SessionSpec(Options{Image: "image"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	wantDefaults := Resources{
		MemoryBytes: DefaultMemoryBytes,
		NanoCPUs:    DefaultNanoCPUs,
		PIDsLimit:   DefaultPIDsLimit,
	}
	if defaulted.Resources != wantDefaults {
		t.Fatalf("default Resources = %#v, want %#v", defaulted.Resources, wantDefaults)
	}

	custom, err := SessionSpec(Options{
		Image: "image",
		Resources: Resources{
			MemoryBytes: 1 << 30,
			NanoCPUs:    2_000_000_000,
			PIDsLimit:   64,
		},
	})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	if custom.Resources.MemoryBytes != 1<<30 || custom.Resources.NanoCPUs != 2_000_000_000 || custom.Resources.PIDsLimit != 64 {
		t.Fatalf("custom Resources = %#v, want overrides preserved", custom.Resources)
	}
}

func TestValidateRejectsBadSpecs(t *testing.T) {
	valid, err := SessionSpec(Options{Image: "image"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}

	cases := map[string]func(*Spec){
		"empty image":       func(s *Spec) { s.Image = " " },
		"relative target":   func(s *Spec) { s.Mounts[0].Target = "sessions" },
		"empty source":      func(s *Spec) { s.Mounts[0].Source = "" },
		"negative memory":   func(s *Spec) { s.Resources.MemoryBytes = -1 },
		"negative cpus":     func(s *Spec) { s.Resources.NanoCPUs = -1 },
		"negative pids":     func(s *Spec) { s.Resources.PIDsLimit = -1 },
		"missing store":     func(s *Spec) { delete(s.Env, EnvSessionStore) },
		"missing store dir": func(s *Spec) { delete(s.Env, EnvSessionPath) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			spec := valid
			spec.Env = cloneMap(valid.Env)
			spec.Labels = cloneMap(valid.Labels)
			spec.Mounts = append([]Mount(nil), valid.Mounts...)
			mutate(&spec)
			if err := spec.Validate(); err == nil {
				t.Fatalf("Validate() error = nil, want error")
			}
		})
	}
}

func TestRunArgsRenderSessionWiring(t *testing.T) {
	spec, err := SessionSpec(Options{Image: "levier-react:1.4.2", RunID: "run-1"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	args := spec.RunArgs()

	for _, want := range [][2]string{
		{"--volume", SessionVolume + ":" + SessionPath},
		{"--env", EnvSessionStore + "=" + SessionStoreFile},
		{"--env", EnvSessionPath + "=" + SessionPath},
		{"--label", LabelManaged + "=" + ManagedSandbox},
		{"--memory", "536870912"},
		{"--cpus", "1"},
		{"--pids-limit", "256"},
	} {
		if !hasPair(args, want[0], want[1]) {
			t.Fatalf("RunArgs() = %v, missing %q %q", args, want[0], want[1])
		}
	}
	if got := args[len(args)-1]; got != "levier-react:1.4.2" {
		t.Fatalf("last arg = %q, want image", got)
	}
	if !reflect.DeepEqual(args, spec.RunArgs()) {
		t.Fatalf("RunArgs() is not deterministic")
	}
	if strings.Join(args, " ") == "" {
		t.Fatal("RunArgs() is empty")
	}
}

func TestRunArgsAppliesDefaultsForDirectSpec(t *testing.T) {
	spec := Spec{
		Image: "image",
		Env: map[string]string{
			EnvSessionStore: SessionStoreFile,
			EnvSessionPath:  SessionPath,
		},
		Mounts: []Mount{{Type: "volume", Source: SessionVolume, Target: SessionPath}},
	}
	args := spec.RunArgs()
	for _, want := range [][2]string{
		{"--memory", "536870912"},
		{"--cpus", "1"},
		{"--pids-limit", "256"},
	} {
		if !hasPair(args, want[0], want[1]) {
			t.Fatalf("RunArgs() = %v, want %q %q from defaults", args, want[0], want[1])
		}
	}
}

func hasPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func cloneMap(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
