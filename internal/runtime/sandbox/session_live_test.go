// Levier — internal/runtime/sandbox
//
// Live acceptance: a session written by one container is readable by another
// container of the same session after a swap.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestDockerProviderLiveSessionVolumeSurvivesContainerSwap exercises the
// durable-volume part of acceptance scenarios 2 and 3 against a real engine:
// one unprivileged container writes a session, a second unprivileged container
// on a freshly launched sandbox reads it back.
//
// It is opt-in: set LEVIER_DOCKER_TEST_IMAGE to a long-running runtime image
// that contains /bin/sh, and optionally LEVIER_DOCKER_TEST_HOST.
func TestDockerProviderLiveSessionVolumeSurvivesContainerSwap(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	if image == "" {
		t.Skip("set LEVIER_DOCKER_TEST_IMAGE to run against a real Docker engine")
	}
	provider, err := NewDockerProvider(DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	ctx := context.Background()

	spec, err := SessionSpec(Options{Image: image, RunID: "live-session-volume", SessionID: "live-session"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	// Launching the runtime performs the session-volume init; stop the runtime
	// so the probes are the only containers touching the volume.
	mainID, err := provider.Launch(ctx, spec)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if err := provider.Stop(ctx, mainID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	const sessionDir = SessionPath + "/live-session"
	const statePath = sessionDir + "/state"
	writeStatus := provider.runProbe(ctx, t, image, DefaultUser,
		`mkdir -p "$0" && printf %s "$1" > "$2"`, sessionDir, "round-one", statePath)
	if writeStatus != 0 {
		t.Fatalf("write container exit status = %d, want 0 (the session dir must be writable by %s)", writeStatus, DefaultUser)
	}
	readStatus := provider.runProbe(ctx, t, image, DefaultUser,
		`test "$(cat "$0")" = "$1"`, statePath, "round-one")
	if readStatus != 0 {
		t.Fatalf("read container exit status = %d, want 0 (a new container must read the previous session)", readStatus)
	}
}

// runProbe creates and starts one short-lived container with the given script
// and returns its exit status. It mounts the same durable session volume as a
// real sandbox, so it can only write if the volume was chowned to the user.
func (p *DockerProvider) runProbe(ctx context.Context, t *testing.T, image, user, script string, args ...string) int64 {
	t.Helper()
	entrypoint := append([]string{"/bin/sh", "-c", script}, args...)
	id, err := p.createAndStart(ctx, dockerCreateRequest{
		Image:      image,
		User:       user,
		WorkingDir: "/",
		Entrypoint: entrypoint,
		HostConfig: dockerHostConfig{
			Mounts: []dockerMount{{
				Type:   "volume",
				Source: SessionVolume,
				Target: SessionPath,
			}},
			ReadonlyRootfs: true,
			NetworkMode:    NetworkNone,
		},
	})
	if err != nil {
		t.Fatalf("probe create/start: %v", err)
	}
	defer p.removeBestEffort(id)
	status, err := p.waitContainer(ctx, id)
	if err != nil {
		t.Fatalf("probe wait: %v", err)
	}
	return status
}
