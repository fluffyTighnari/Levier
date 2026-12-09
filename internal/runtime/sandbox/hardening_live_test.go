// Levier — internal/runtime/sandbox
//
// Live acceptance for P1-2: a real container carries cap-drop ALL,
// no-new-privileges, and ipc none, and still starts.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// TestDockerProviderLiveHardening reads the engine's own view of a launched
// sandbox and asserts the hardening the acceptance command
// `docker inspect --format '{{.HostConfig.CapDrop}} ...'` would show. It is
// opt-in: set LEVIER_DOCKER_TEST_IMAGE to a long-running runtime image.
func TestDockerProviderLiveHardening(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	if image == "" {
		t.Skip("set LEVIER_DOCKER_TEST_IMAGE to run against a real Docker engine")
	}
	provider, err := NewDockerProvider(DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	ctx := context.Background()

	spec, err := SessionSpec(Options{Image: image, RunID: "live-hardening"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	id, err := provider.Launch(ctx, spec)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	defer func() { _ = provider.Stop(ctx, id) }()

	resp, body, err := provider.do(ctx, http.MethodGet, containerPath(id, "/json"), nil, nil)
	if err != nil {
		t.Fatalf("inspect container: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("inspect status = %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var inspected struct {
		HostConfig struct {
			CapDrop     []string `json:"CapDrop"`
			SecurityOpt []string `json:"SecurityOpt"`
			IpcMode     string   `json:"IpcMode"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(body, &inspected); err != nil {
		t.Fatalf("decode inspect: %v", err)
	}
	if !containsString(inspected.HostConfig.CapDrop, DefaultCapDrop) {
		t.Errorf("CapDrop = %v, want %s", inspected.HostConfig.CapDrop, DefaultCapDrop)
	}
	if !containsString(inspected.HostConfig.SecurityOpt, DefaultSecurityOpt) {
		t.Errorf("SecurityOpt = %v, want %s", inspected.HostConfig.SecurityOpt, DefaultSecurityOpt)
	}
	if inspected.HostConfig.IpcMode != DefaultIpcMode {
		t.Errorf("IpcMode = %q, want %q", inspected.HostConfig.IpcMode, DefaultIpcMode)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
