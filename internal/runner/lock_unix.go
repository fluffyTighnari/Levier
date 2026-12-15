// Levier - single-instance guard for a host runner.
//
// Copyright 2026 The Levier Authors.

//go:build !windows

package runner

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// acquireRunnerLock holds an exclusive flock for the lifetime of one runner.
func acquireRunnerLock(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open runner lock: %w", err)
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("another runner is already running for this runner_id (%s)", path)
	}
	release := func() {
		_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
		_ = file.Close()
	}
	return release, nil
}
