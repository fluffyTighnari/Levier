// Levier — OS service management for the host runner.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultServiceName is the service name used when --name is omitted.
const DefaultServiceName = "levier-runner"

// ErrServiceUnsupported reports a platform without runner service support.
var ErrServiceUnsupported = errors.New("runner: OS service management is not supported on this platform")

// ServiceOptions identifies one runner service installation.
type ServiceOptions struct {
	Name       string
	ConfigPath string
	BinaryPath string
	LogFile    string
	UserMode   bool
}

// ServiceStatus is the result of install/uninstall/query.
type ServiceStatus struct {
	Name   string
	State  string
	Detail string
}

// Service state values.
const (
	ServiceNotInstalled = "not-installed"
	ServiceStopped      = "stopped"
	ServiceRunning      = "running"
	ServiceUnknown      = "unknown"
)

// String renders one human-readable status line.
func (s ServiceStatus) String() string {
	if s.Detail == "" {
		return fmt.Sprintf("%s: %s", s.Name, s.State)
	}
	return fmt.Sprintf("%s: %s (%s)", s.Name, s.State, s.Detail)
}

func normalizeServiceOptions(opts ServiceOptions, requireConfig bool) (ServiceOptions, error) {
	opts.Name = strings.TrimSpace(opts.Name)
	if opts.Name == "" {
		opts.Name = DefaultServiceName
	}
	if !validServiceName(opts.Name) {
		return ServiceOptions{}, fmt.Errorf("runner: invalid service name %q", opts.Name)
	}
	if strings.TrimSpace(opts.ConfigPath) != "" {
		absolute, err := filepath.Abs(opts.ConfigPath)
		if err != nil {
			return ServiceOptions{}, fmt.Errorf("runner: resolve config: %w", err)
		}
		opts.ConfigPath = absolute
	}
	if requireConfig {
		if opts.ConfigPath == "" {
			return ServiceOptions{}, fmt.Errorf("runner: --config is required")
		}
		info, err := os.Stat(opts.ConfigPath)
		if err != nil {
			return ServiceOptions{}, fmt.Errorf("runner: read config: %w", err)
		}
		if info.IsDir() {
			return ServiceOptions{}, fmt.Errorf("runner: config %s is a directory", opts.ConfigPath)
		}
	}
	if strings.TrimSpace(opts.LogFile) != "" {
		absolute, err := filepath.Abs(opts.LogFile)
		if err != nil {
			return ServiceOptions{}, fmt.Errorf("runner: resolve log file: %w", err)
		}
		opts.LogFile = absolute
	}
	return opts, nil
}

func serviceBinaryPath(opts ServiceOptions) (string, error) {
	if strings.TrimSpace(opts.BinaryPath) != "" {
		absolute, err := filepath.Abs(opts.BinaryPath)
		if err != nil {
			return "", fmt.Errorf("runner: resolve binary: %w", err)
		}
		opts.BinaryPath = absolute
	} else {
		executable, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("runner: locate current executable: %w", err)
		}
		opts.BinaryPath = executable
	}
	info, err := os.Stat(opts.BinaryPath)
	if err != nil {
		return "", fmt.Errorf("runner: stat binary: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("runner: binary %s is a directory", opts.BinaryPath)
	}
	return opts.BinaryPath, nil
}

func validServiceName(name string) bool {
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

// RunAsService runs run under the OS service manager. It reports false when
// the current process was not started as a service.
func RunAsService(name string, run func(context.Context) error) (bool, error) {
	return runAsService(name, run)
}

// InstallService installs and starts the runner as an OS service.
func InstallService(opts ServiceOptions) (ServiceStatus, error) {
	return installService(opts)
}

// UninstallService stops and removes the runner service.
func UninstallService(opts ServiceOptions) (ServiceStatus, error) {
	return uninstallService(opts)
}

// QueryService reports the current service installation state.
func QueryService(opts ServiceOptions) (ServiceStatus, error) {
	return queryService(opts)
}
