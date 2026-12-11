//go:build !windows && !linux

// Levier — unsupported runner service platforms.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"context"
	"fmt"
)

func installService(ServiceOptions) (ServiceStatus, error) {
	return ServiceStatus{}, fmt.Errorf("%w: use a process supervisor for now", ErrServiceUnsupported)
}

func uninstallService(ServiceOptions) (ServiceStatus, error) {
	return ServiceStatus{}, fmt.Errorf("%w: use a process supervisor for now", ErrServiceUnsupported)
}

func queryService(ServiceOptions) (ServiceStatus, error) {
	return ServiceStatus{}, fmt.Errorf("%w", ErrServiceUnsupported)
}

func runAsService(string, func(context.Context) error) (bool, error) {
	return false, nil
}
