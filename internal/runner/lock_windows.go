// Levier - single-instance guard for a host runner.
//
// Copyright 2026 The Levier Authors.

//go:build windows

package runner

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// acquireRunnerLock holds an exclusive handle for the lifetime of one runner.
// Windows share mode 0 makes a second process fail to open the same path.
func acquireRunnerLock(path string) (func(), error) {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("runner lock path: %w", err)
	}
	handle, err := windows.CreateFile(
		pointer,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("another runner is already running for this runner_id (%s)", path)
	}
	release := func() {
		_ = windows.CloseHandle(handle)
	}
	return release, nil
}
