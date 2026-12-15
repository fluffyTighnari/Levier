// Levier - host runner single-instance guard tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"path/filepath"
	"testing"
)

func TestRunnerLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner.lock")
	release, err := acquireRunnerLock(path)
	if err != nil {
		t.Fatalf("first acquireRunnerLock() error = %v", err)
	}
	if second, err := acquireRunnerLock(path); err == nil {
		second()
		release()
		t.Fatal("second runner acquired the same lock")
	}
	release()

	again, err := acquireRunnerLock(path)
	if err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	again()
}
