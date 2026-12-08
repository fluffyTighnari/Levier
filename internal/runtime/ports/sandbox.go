// Levier — internal/runtime/ports
//
// Sandbox lifecycle boundary.
//
// Copyright 2026 The Levier Authors.
package ports

import (
	"context"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

// SandboxProvider is the external lifecycle boundary for sandbox runtimes.
//
// Control only needs three operations: create a container from a spec, stop a
// container, and read its current state. Everything host-specific (a docker
// unix socket, a proxy socket, a scheduler elsewhere) stays behind the
// interface; the control plane only sees Launch/Stop/Inspect.
//
// A Docker-backed implementation lives in sandbox.DockerProvider; tests and the
// dispatch seam use a fake, which is what makes launch-on-miss callable without
// a daemon.
type SandboxProvider interface {
	// Launch creates a sandbox from spec and returns its new container id.
	Launch(ctx context.Context, spec sandbox.Spec) (id string, err error)
	// Stop tears down the sandbox with the given id. Stopping a container that
	// is already gone is not an error: cleanup must be idempotent.
	Stop(ctx context.Context, id string) error
	// Inspect returns the current state of the sandbox with the given id. It
	// returns sandbox.ErrNotFound when the container does not exist.
	Inspect(ctx context.Context, id string) (sandbox.Instance, error)
}
