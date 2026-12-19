// Package runner supervises locally approved App and Runtime processes.
//
// The control plane stores only desired state and spec hashes. Commands,
// working directories, and environment variables stay in the host runner.yaml.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration is a YAML-friendly duration string.
type Duration time.Duration

// Std returns the duration as time.Duration.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// UnmarshalYAML parses values such as "2s" or "10s".
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var raw string
	if err := node.Decode(&raw); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", raw, err)
	}
	*d = Duration(parsed)
	return nil
}

// Spec is one locally approved process launch specification.
type Spec struct {
	Name              string            `yaml:"name" json:"name"`
	Kind              string            `yaml:"kind" json:"kind"`
	RuntimeName       string            `yaml:"runtime_name,omitempty" json:"runtime_name,omitempty"`
	Command           []string          `yaml:"command" json:"command"`
	Cwd               string            `yaml:"cwd" json:"cwd"`
	Env               map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	StopTimeout       Duration          `yaml:"stop_timeout,omitempty" json:"-"`
	Restart           string            `yaml:"restart,omitempty" json:"restart,omitempty"`
	RestartBackoff    Duration          `yaml:"restart_backoff,omitempty" json:"-"`
	RestartMaxBackoff Duration          `yaml:"restart_max_backoff,omitempty" json:"-"`

	// AppID, AppName and AppServer are derived by host-side preflight. They are
	// never read from runner.yaml, so a copied YAML file cannot claim another
	// App without credentials that match it.
	AppID     string `yaml:"-" json:"app_id,omitempty"`
	AppName   string `yaml:"-" json:"app_name,omitempty"`
	AppServer string `yaml:"-" json:"-"`
	// PreflightError keeps an uninitialized or mismatched App visible as a
	// blocked process instead of letting the runner pretend it is healthy.
	PreflightError string `yaml:"-" json:"-"`
	RunnerID       string `yaml:"-" json:"-"`
}

const (
	// RestartNever leaves a crashed process stopped until an operator starts it.
	RestartNever = "never"
	// RestartOnFailure restarts only non-zero exits.
	RestartOnFailure = "on-failure"
	// RestartAlways restarts every exit, including a clean one.
	RestartAlways = "always"

	// KindApp is a Levier App project with a .levier.json locator.
	KindApp = "app"
	// KindRuntime is a host-local Levier Runtime process.
	KindRuntime = "runtime"
	// KindProcess is a generic foreground process with no Levier App identity.
	KindProcess = "process"
)

// StopTimeoutValue returns the configured stop timeout or ten seconds.
func (s Spec) StopTimeoutValue() time.Duration {
	if s.StopTimeout.Std() > 0 {
		return s.StopTimeout.Std()
	}
	return 10 * time.Second
}

// RestartPolicy returns the normalized restart policy.
func (s Spec) RestartPolicy() string {
	switch strings.ToLower(strings.TrimSpace(s.Restart)) {
	case RestartOnFailure, "on_failure", "onfailure":
		return RestartOnFailure
	case RestartAlways:
		return RestartAlways
	default:
		return RestartNever
	}
}

// RestartBackoffValue returns the initial restart delay.
func (s Spec) RestartBackoffValue() time.Duration {
	if s.RestartBackoff.Std() > 0 {
		return s.RestartBackoff.Std()
	}
	return time.Second
}

// RestartMaxBackoffValue returns the maximum restart delay.
func (s Spec) RestartMaxBackoffValue() time.Duration {
	maximum := s.RestartMaxBackoff.Std()
	if maximum <= 0 {
		maximum = 30 * time.Second
	}
	if maximum < s.RestartBackoffValue() {
		return s.RestartBackoffValue()
	}
	return maximum
}

// RestartDelay returns the exponential backoff for a zero-based attempt.
func (s Spec) RestartDelay(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	delay := s.RestartBackoffValue()
	for step := 0; step < attempt; step++ {
		if delay >= s.RestartMaxBackoffValue() {
			return s.RestartMaxBackoffValue()
		}
		delay *= 2
	}
	if delay > s.RestartMaxBackoffValue() {
		return s.RestartMaxBackoffValue()
	}
	return delay
}

// ShouldRestart reports whether this exit matches the policy.
func (s Spec) ShouldRestart(failed bool) bool {
	switch s.RestartPolicy() {
	case RestartAlways:
		return true
	case RestartOnFailure:
		return failed
	default:
		return false
	}
}

// Hash returns the stable hash reported to the control plane.
func (s Spec) Hash() string {
	canonical := struct {
		Name              string            `json:"name"`
		Kind              string            `json:"kind"`
		RuntimeName       string            `json:"runtime_name,omitempty"`
		Command           []string          `json:"command"`
		Cwd               string            `json:"cwd"`
		Env               map[string]string `json:"env,omitempty"`
		StopTimeout       string            `json:"stop_timeout"`
		Restart           string            `json:"restart"`
		RestartBackoff    string            `json:"restart_backoff"`
		RestartMaxBackoff string            `json:"restart_max_backoff"`
	}{
		Name:              s.Name,
		Kind:              s.Kind,
		RuntimeName:       s.RuntimeName,
		Command:           s.Command,
		Cwd:               s.Cwd,
		Env:               s.Env,
		StopTimeout:       s.StopTimeoutValue().String(),
		Restart:           s.RestartPolicy(),
		RestartBackoff:    s.RestartBackoffValue().String(),
		RestartMaxBackoff: s.RestartMaxBackoffValue().String(),
	}
	encoded, _ := json.Marshal(canonical)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// Config is the host runner configuration file.
type Config struct {
	RunnerID  string   `yaml:"runner_id"`
	Server    string   `yaml:"server"`
	Token     string   `yaml:"token"`
	TokenFile string   `yaml:"token_file"`
	Interval  Duration `yaml:"interval"`
	// AppRoots is an optional allowlist for host-side App project
	// initialization. When empty, any existing directory may be initialized.
	AppRoots []string `yaml:"app_roots,omitempty"`
	// RuntimeRoots is an optional allowlist for host-side Runtime
	// initialization. Runtime init creates executable environment state, so it
	// should be kept separate from App projects when configured.
	RuntimeRoots []string      `yaml:"runtime_roots,omitempty"`
	Specs        []Spec        `yaml:"specs"`
	Sandbox      SandboxConfig `yaml:"sandbox,omitempty"`
}

// SandboxConfig configures one-off revision checks executed by the runner.
// The runner resolves revision source hashes beneath WorkspaceRoot; a control
// plane request never names an arbitrary host path.
type SandboxConfig struct {
	WorkspaceRoot string   `yaml:"workspace_root"`
	Python        string   `yaml:"python"`
	Network       string   `yaml:"network"`
	MemoryBytes   int64    `yaml:"memory_bytes"`
	NanoCPUs      int64    `yaml:"nano_cpus"`
	PIDsLimit     int64    `yaml:"pids_limit"`
	Timeout       Duration `yaml:"timeout"`
}

// Sandbox defaults keep a one-off check small and offline.
const (
	defaultSandboxMemoryBytes int64 = 256 << 20
	defaultSandboxNanoCPUs    int64 = 500_000_000
	defaultSandboxPIDsLimit   int64 = 128
	defaultSandboxTimeout           = 30 * time.Second
	SandboxNetworkNone              = "none"
)

func normalizeSandboxConfig(cfg SandboxConfig, baseDir string) (SandboxConfig, error) {
	cfg.WorkspaceRoot = strings.TrimSpace(cfg.WorkspaceRoot)
	if cfg.WorkspaceRoot == "" {
		cfg.WorkspaceRoot = "data"
	}
	if !filepath.IsAbs(cfg.WorkspaceRoot) {
		cfg.WorkspaceRoot = filepath.Join(baseDir, cfg.WorkspaceRoot)
	}
	cfg.WorkspaceRoot = filepath.Clean(cfg.WorkspaceRoot)
	cfg.Python = strings.TrimSpace(cfg.Python)
	if cfg.Python == "" {
		cfg.Python = "python"
	}
	cfg.Network = strings.ToLower(strings.TrimSpace(cfg.Network))
	if cfg.Network == "" {
		cfg.Network = SandboxNetworkNone
	}
	if cfg.Network != SandboxNetworkNone {
		return SandboxConfig{}, fmt.Errorf("sandbox.network must be %q in this release", SandboxNetworkNone)
	}
	if cfg.MemoryBytes <= 0 {
		cfg.MemoryBytes = defaultSandboxMemoryBytes
	}
	if cfg.NanoCPUs <= 0 {
		cfg.NanoCPUs = defaultSandboxNanoCPUs
	}
	if cfg.PIDsLimit <= 0 {
		cfg.PIDsLimit = defaultSandboxPIDsLimit
	}
	if cfg.Timeout.Std() <= 0 {
		cfg.Timeout = Duration(defaultSandboxTimeout)
	}
	return cfg, nil
}

// LoadConfig reads and validates runner.yaml.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read runner config: %w", err)
	}
	var cfg Config
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse runner config: %w (check that this levier binary matches runner.yaml)", err)
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve runner config path: %w", err)
	}
	baseDir := filepath.Dir(absolutePath)
	cfg.AppRoots = normalizeRoots(cfg.AppRoots, baseDir)
	cfg.RuntimeRoots = normalizeRoots(cfg.RuntimeRoots, baseDir)
	if strings.TrimSpace(cfg.RunnerID) == "" {
		hostname, _ := os.Hostname()
		cfg.RunnerID = hostname
	}
	if strings.TrimSpace(cfg.Server) == "" {
		cfg.Server = "http://127.0.0.1:3520"
	}
	parsed, err := url.Parse(cfg.Server)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return Config{}, fmt.Errorf("runner server must be an http(s) URL")
	}
	cfg.Server = strings.TrimRight(cfg.Server, "/")
	if strings.TrimSpace(cfg.Token) == "" && strings.TrimSpace(cfg.TokenFile) != "" {
		cfg.TokenFile = expandUserPath(cfg.TokenFile)
		if !filepath.IsAbs(cfg.TokenFile) {
			cfg.TokenFile = filepath.Join(baseDir, cfg.TokenFile)
		}
	}
	if cfg.Interval.Std() <= 0 {
		cfg.Interval = Duration(2 * time.Second)
	}
	if len(cfg.Specs) == 0 {
		return Config{}, fmt.Errorf("runner config must declare at least one spec")
	}
	seen := make(map[string]struct{}, len(cfg.Specs))
	appIDs := make(map[string]string, len(cfg.Specs))
	for index := range cfg.Specs {
		spec := &cfg.Specs[index]
		spec.Name = strings.TrimSpace(spec.Name)
		spec.Kind = strings.TrimSpace(spec.Kind)
		if spec.Name == "" || (spec.Kind != KindApp && spec.Kind != KindRuntime && spec.Kind != KindProcess) {
			return Config{}, fmt.Errorf("spec %d needs a name and kind app|runtime|process", index)
		}
		spec.RunnerID = cfg.RunnerID
		spec.RuntimeName = strings.TrimSpace(spec.RuntimeName)
		if spec.RuntimeName == "" && spec.Kind == KindRuntime {
			spec.RuntimeName = spec.Name
		}
		if spec.RuntimeName != "" && !validRuntimeName(spec.RuntimeName) {
			return Config{}, fmt.Errorf("spec %q has invalid runtime_name %q", spec.Name, spec.RuntimeName)
		}
		if _, exists := seen[spec.Name]; exists {
			return Config{}, fmt.Errorf("duplicate spec %q", spec.Name)
		}
		seen[spec.Name] = struct{}{}
		if len(spec.Command) == 0 || strings.TrimSpace(spec.Command[0]) == "" {
			return Config{}, fmt.Errorf("spec %q needs a command", spec.Name)
		}
		if strings.TrimSpace(spec.Cwd) == "" {
			return Config{}, fmt.Errorf("spec %q needs a cwd", spec.Name)
		}
		if !filepath.IsAbs(spec.Cwd) {
			spec.Cwd = filepath.Join(baseDir, spec.Cwd)
		}
		spec.Cwd = filepath.Clean(spec.Cwd)
		info, err := os.Stat(spec.Cwd)
		if err != nil || !info.IsDir() {
			return Config{}, fmt.Errorf("spec %q cwd %q is not a directory", spec.Name, spec.Cwd)
		}
		if err := prepareAppSpec(spec, cfg.Server); err != nil {
			spec.PreflightError = err.Error()
		}
		if spec.AppID != "" {
			if other, exists := appIDs[spec.AppID]; exists {
				return Config{}, fmt.Errorf("specs %q and %q both reference App %s; one App may have only one managed process per runner",
					other, spec.Name, spec.AppID)
			}
			appIDs[spec.AppID] = spec.Name
		}
		if spec.StopTimeout.Std() <= 0 {
			spec.StopTimeout = Duration(10 * time.Second)
		}
		switch strings.ToLower(strings.TrimSpace(spec.Restart)) {
		case "", RestartNever:
			spec.Restart = RestartNever
		case RestartOnFailure:
			spec.Restart = RestartOnFailure
		case RestartAlways:
			spec.Restart = RestartAlways
		default:
			return Config{}, fmt.Errorf("spec %q restart must be never, on-failure, or always", spec.Name)
		}
		if spec.RestartBackoff.Std() <= 0 {
			spec.RestartBackoff = Duration(time.Second)
		}
		if spec.RestartMaxBackoff.Std() <= 0 {
			spec.RestartMaxBackoff = Duration(30 * time.Second)
		}
		if spec.RestartMaxBackoff.Std() < spec.RestartBackoff.Std() {
			return Config{}, fmt.Errorf("spec %q restart_max_backoff must be at least restart_backoff", spec.Name)
		}
	}
	sandbox, err := normalizeSandboxConfig(cfg.Sandbox, baseDir)
	if err != nil {
		return Config{}, err
	}
	cfg.Sandbox = sandbox
	return cfg, nil
}

func normalizeRoots(roots []string, baseDir string) []string {
	result := make([]string, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if !filepath.IsAbs(root) {
			root = filepath.Join(baseDir, root)
		}
		root = filepath.Clean(root)
		if _, exists := seen[root]; exists {
			continue
		}
		seen[root] = struct{}{}
		result = append(result, root)
	}
	return result
}

func expandUserPath(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return trimmed
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

// ResolveToken loads token_file when no inline token is set.
func (c *Config) ResolveToken() error {
	if strings.TrimSpace(c.Token) != "" || strings.TrimSpace(c.TokenFile) == "" {
		return nil
	}
	info, err := os.Stat(c.TokenFile)
	if err != nil {
		return fmt.Errorf("read runner token file: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("runner token file is a directory: %s", c.TokenFile)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("runner token file permissions are %04o; want 0600: %s", info.Mode().Perm(), c.TokenFile)
	}
	data, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return fmt.Errorf("read runner token file: %w", err)
	}
	c.Token = strings.TrimSpace(string(data))
	if c.Token == "" {
		return fmt.Errorf("runner token file %s is empty", c.TokenFile)
	}
	return nil
}

func validRuntimeName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for index, char := range name {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '-' || char == '_' || char == '.':
			if index == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
