// Levier — internal/runtime/sandbox
//
// Observed state of a sandbox container.
//
// Copyright 2026 The Levier Authors.
package sandbox

import "errors"

// ErrNotFound is returned by Inspect when no sandbox has the given id.
var ErrNotFound = errors.New("sandbox: instance not found")

// Status is the lifecycle state of one sandbox container.
type Status string

const (
	// StatusRunning means the container exists and is alive.
	StatusRunning Status = "running"
	// StatusStopped means the container exists but has exited.
	StatusStopped Status = "stopped"
)

// Instance is the observed state of one sandbox container.
//
// It is the value Inspect returns. A provider that cannot find the container
// reports ErrNotFound instead of a zero Instance, so "gone" and "exists but
// stopped" stay distinguishable.
type Instance struct {
	ID     string
	Status Status
	Labels map[string]string
}

// Running reports whether the container is alive.
func (i Instance) Running() bool { return i.Status == StatusRunning }
