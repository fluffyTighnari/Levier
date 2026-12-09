// Levier — internal/runtime/sandbox
//
// Real Docker end-to-end matrix for the sandbox container lifecycle. Every
// subtest is opt-in: they need a Docker engine and a long-running image with
// /bin/sh, which the deterministic matrix cannot provide.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// e2eImage gates the real Docker matrix. LEVIER_DOCKER_E2E=1 turns it on and
// LEVIER_DOCKER_E2E_IMAGE names the long-running image (LEVIER_DOCKER_TEST_IMAGE
// is accepted as a fallback for callers already using the older live tests).
func e2eImage(t *testing.T) string {
	t.Helper()
	if strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E")) != "1" {
		t.Skip("set LEVIER_DOCKER_E2E=1 to run the real Docker E2E matrix")
	}
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_E2E_IMAGE"))
	if image == "" {
		image = strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	}
	if image == "" {
		t.Skip("set LEVIER_DOCKER_E2E_IMAGE to a long-running image that has /bin/sh")
	}
	return image
}

func e2eProvider(t *testing.T) *DockerProvider {
	t.Helper()
	provider, err := NewDockerProvider(DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	return provider
}

// TestSandboxE2EMatrix is the real-engine half of the acceptance matrix. It
// covers the scenarios that are about containers themselves:
//
//	1  container lifecycle: launch → running → terminal reclamation
//	2  two containers of one session share the durable volume (scenario 2/3)
//	6  a restarted control plane reaps orphaned containers by label alone
//	7  cold-start latency for create+start
//
// Scenarios 3–5 (waiting/resume, local tool round trip, session lease) are
// control-plane behaviour and are proven by TestSandboxAcceptance; the
// Hello → TaskAssign → terminal leg of scenario 1 needs a live gateway and is
// covered by TestSandboxLiveHelloAndTerminal.
func TestSandboxE2EMatrix(t *testing.T) {
	image := e2eImage(t)
	ctx := context.Background()
	provider := e2eProvider(t)

	t.Run("scenario1_container_lifecycle_and_reap", func(t *testing.T) {
		spec, err := SessionSpec(Options{Image: image, RunID: "e2e-lifecycle"})
		if err != nil {
			t.Fatalf("SessionSpec() error = %v", err)
		}
		id, err := provider.Launch(ctx, spec)
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		defer func() {
			if t.Failed() {
				dumpContainerLogs(t, provider, id)
			}
			_ = provider.Stop(ctx, id)
		}()

		instance, err := provider.Inspect(ctx, id)
		if err != nil {
			t.Fatalf("Inspect() error = %v", err)
		}
		if !instance.Running() {
			t.Fatalf("Inspect() status = %q, want running", instance.Status)
		}

		reaper, err := NewReaper(ReaperConfig{
			Containers: provider,
			Stopper:    provider,
			RunLookup: func(_ context.Context, runID string) (RunState, error) {
				if runID == "e2e-lifecycle" {
					return RunState{Found: true, Terminal: true}, nil
				}
				return RunState{Found: true}, nil
			},
			OrphanAge: time.Minute,
		})
		if err != nil {
			t.Fatalf("NewReaper() error = %v", err)
		}
		result, err := reaper.Reap(ctx)
		if err != nil {
			t.Fatalf("Reap() error = %v", err)
		}
		if result.Stopped < 1 {
			t.Fatalf("Reap() = %+v, want the terminal container stopped", result)
		}
		if _, err := provider.Inspect(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Inspect() after reaping error = %v, want ErrNotFound", err)
		}
	})

	t.Run("scenario2_session_survives_container_swap", func(t *testing.T) {
		t.Setenv("LEVIER_DOCKER_TEST_IMAGE", image)
		TestDockerProviderLiveSessionVolumeSurvivesContainerSwap(t)
	})

	t.Run("scenario6_restart_reaps_orphans", func(t *testing.T) {
		id, err := provider.createAndStart(ctx, dockerCreateRequest{
			Image:      image,
			User:       DefaultUser,
			WorkingDir: "/",
			Entrypoint: []string{"/bin/sh", "-c", "sleep 120"},
			// No run label: this is exactly what a container whose run row is
			// gone looks like to a restarted control plane.
			Labels: map[string]string{LabelManaged: ManagedSandbox},
			HostConfig: dockerHostConfig{
				ReadonlyRootfs: true,
				NetworkMode:    NetworkNone,
				CapDrop:        []string{DefaultCapDrop},
				SecurityOpt:    []string{DefaultSecurityOpt},
				IpcMode:        DefaultIpcMode,
			},
		})
		if err != nil {
			t.Fatalf("create/start orphan container: %v", err)
		}
		defer func() {
			if t.Failed() {
				dumpContainerLogs(t, provider, id)
			}
			_ = provider.Stop(ctx, id)
		}()

		reaper, err := NewReaper(ReaperConfig{
			Containers: provider,
			Stopper:    provider,
			OrphanAge:  time.Nanosecond,
		})
		if err != nil {
			t.Fatalf("NewReaper() error = %v", err)
		}
		result, err := reaper.Reap(ctx)
		if err != nil {
			t.Fatalf("Reap() error = %v", err)
		}
		if result.Orphans < 1 {
			t.Fatalf("Reap() = %+v, want at least the orphan stopped", result)
		}
		if _, err := provider.Inspect(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Inspect() after orphan sweep error = %v, want ErrNotFound", err)
		}
	})

	t.Run("scenario7_cold_start_latency", func(t *testing.T) {
		spec, err := SessionSpec(Options{Image: image, RunID: "e2e-cold-start"})
		if err != nil {
			t.Fatalf("SessionSpec() error = %v", err)
		}
		start := time.Now()
		id, err := provider.Launch(ctx, spec)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Launch() error = %v", err)
		}
		defer func() { _ = provider.Stop(ctx, id) }()
		if elapsed <= 0 {
			t.Fatalf("cold start latency = %s, want a positive measurement", elapsed)
		}
		// The "to first event" half needs the runtime daemon and the gateway;
		// this records the sandbox-specific part that dominates the cost.
		t.Logf("sandbox cold start (create+start): %s", elapsed)
	})
}

// dumpContainerLogs prints the engine's logs for one container so a failed real
// E2E leaves an actionable trail (the matrix requirement: container logs on
// failure).
func dumpContainerLogs(t *testing.T, provider *DockerProvider, id string) {
	t.Helper()
	if strings.TrimSpace(id) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	query := url.Values{"stdout": []string{"1"}, "stderr": []string{"1"}}
	resp, body, err := provider.do(ctx, http.MethodGet, containerPath(id, "/logs"), query, nil)
	if err != nil {
		t.Logf("container %s logs unavailable: %v", id, err)
		return
	}
	if resp.StatusCode != http.StatusOK {
		t.Logf("container %s logs unavailable: status %d", id, resp.StatusCode)
		return
	}
	t.Logf("container %s logs:\n%s", id, strings.TrimSpace(string(body)))
}
