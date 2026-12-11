//go:build linux

// Levier — systemd service management.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func installService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, true)
	if err != nil {
		return ServiceStatus{}, err
	}
	if !opts.UserMode && os.Geteuid() != 0 {
		return ServiceStatus{}, fmt.Errorf("runner: installing a system service requires root; retry with --user")
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return ServiceStatus{}, fmt.Errorf("%w: systemctl is required", ErrServiceUnsupported)
	}
	if !opts.UserMode {
		if _, err := os.Stat("/run/systemd/system"); err != nil {
			return ServiceStatus{}, fmt.Errorf("%w: systemd is not running", ErrServiceUnsupported)
		}
	}
	binary, err := serviceBinaryPath(opts)
	if err != nil {
		return ServiceStatus{}, err
	}
	unitPath, err := systemdUnitPath(opts)
	if err != nil {
		return ServiceStatus{}, err
	}
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: create systemd directory: %w", err)
	}
	content := systemdUnit(opts, binary)
	temp := unitPath + ".tmp"
	if err := os.WriteFile(temp, []byte(content), 0o644); err != nil {
		return ServiceStatus{}, fmt.Errorf("runner: write unit: %w", err)
	}
	if err := os.Rename(temp, unitPath); err != nil {
		_ = os.Remove(temp)
		return ServiceStatus{}, fmt.Errorf("runner: install unit: %w", err)
	}
	for _, args := range [][]string{
		{"daemon-reload"},
		{"enable", opts.Name},
		{"restart", opts.Name},
	} {
		if err := runSystemctl(opts.UserMode, args...); err != nil {
			return ServiceStatus{}, err
		}
	}
	status, err := queryService(opts)
	if err != nil {
		status = ServiceStatus{Name: opts.Name, State: ServiceUnknown, Detail: unitPath}
	}
	status.Detail = unitPath
	if opts.UserMode {
		status.Detail += "; enable boot start with: loginctl enable-linger " + os.Getenv("USER")
	}
	return status, nil
}

func uninstallService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, false)
	if err != nil {
		return ServiceStatus{}, err
	}
	unitPath, err := systemdUnitPath(opts)
	if err != nil {
		return ServiceStatus{}, err
	}
	if _, err := os.Stat(unitPath); err != nil {
		if os.IsNotExist(err) {
			return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled, Detail: unitPath}, nil
		}
		return ServiceStatus{}, fmt.Errorf("runner: stat unit: %w", err)
	}
	_ = runSystemctl(opts.UserMode, "disable", "--now", opts.Name)
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return ServiceStatus{}, fmt.Errorf("runner: remove unit: %w", err)
	}
	_ = runSystemctl(opts.UserMode, "daemon-reload")
	return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled, Detail: unitPath}, nil
}

func queryService(opts ServiceOptions) (ServiceStatus, error) {
	opts, err := normalizeServiceOptions(opts, false)
	if err != nil {
		return ServiceStatus{}, err
	}
	unitPath, err := systemdUnitPath(opts)
	if err != nil {
		return ServiceStatus{}, err
	}
	if _, err := os.Stat(unitPath); err != nil {
		if os.IsNotExist(err) {
			return ServiceStatus{Name: opts.Name, State: ServiceNotInstalled, Detail: unitPath}, nil
		}
		return ServiceStatus{}, fmt.Errorf("runner: stat unit: %w", err)
	}
	active := systemctlOutput(opts.UserMode, "is-active", opts.Name)
	enabled := systemctlOutput(opts.UserMode, "is-enabled", opts.Name)
	state := ServiceUnknown
	switch active {
	case "active", "activating", "reloading":
		state = ServiceRunning
	case "inactive", "failed", "deactivating":
		state = ServiceStopped
	}
	return ServiceStatus{
		Name:   opts.Name,
		State:  state,
		Detail: fmt.Sprintf("%s; enabled=%s", unitPath, enabled),
	}, nil
}

func runAsService(string, func(context.Context) error) (bool, error) {
	return false, nil
}

func systemdUnitPath(opts ServiceOptions) (string, error) {
	if opts.UserMode {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("runner: resolve user config dir: %w", err)
		}
		return filepath.Join(configDir, "systemd", "user", opts.Name+".service"), nil
	}
	return filepath.Join("/etc/systemd/system", opts.Name+".service"), nil
}

func runSystemctl(userMode bool, args ...string) error {
	if userMode {
		args = append([]string{"--user"}, args...)
	}
	output, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("runner: systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func systemctlOutput(userMode bool, args ...string) string {
	if userMode {
		args = append([]string{"--user"}, args...)
	}
	output, _ := exec.Command("systemctl", args...).CombinedOutput()
	return strings.TrimSpace(string(output))
}
