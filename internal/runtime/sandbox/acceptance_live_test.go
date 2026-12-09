// Levier — internal/runtime/sandbox
//
// Live acceptance measurement: cold-start cost of a real sandbox container.
//
// Copyright 2026 The Levier Authors.
package sandbox_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

// TestSandboxAcceptanceLiveColdStart measures scenario 7 of the acceptance
// matrix: how long a real container takes from `docker run` to a running
// instance. The full "to first event" path also needs the runtime daemon; this
// test records the sandbox-specific part that dominates the cost.
//
// It is opt-in: set LEVIER_DOCKER_TEST_IMAGE to an image that stays up, and
// optionally LEVIER_DOCKER_TEST_HOST, to run it against a real engine.
func TestSandboxAcceptanceLiveColdStart(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	if image == "" {
		t.Skip("set LEVIER_DOCKER_TEST_IMAGE to measure a real Docker cold start")
	}
	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	spec, err := sandbox.SessionSpec(sandbox.Options{Image: image, RunID: "live-cold-start"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}

	ctx := context.Background()
	start := time.Now()
	id, err := provider.Launch(ctx, spec)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	defer func() { _ = provider.Stop(ctx, id) }()
	launchElapsed := time.Since(start)

	instance, err := provider.Inspect(ctx, id)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if !instance.Running() {
		t.Fatalf("Inspect() status = %q, want running", instance.Status)
	}
	t.Logf("sandbox cold start (create+start): %s", launchElapsed)
	if launchElapsed <= 0 {
		t.Fatalf("cold start latency = %s, want a positive measurement", launchElapsed)
	}
}
