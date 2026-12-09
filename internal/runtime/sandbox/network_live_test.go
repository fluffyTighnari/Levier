// Levier — internal/runtime/sandbox
//
// Live acceptance for the sandbox egress boundary: a container on network=none
// cannot reach the gateway, while one on the dedicated sandbox network can.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
)

// connectProbeScript opens one TCP connection and exits non-zero on failure.
// It relies on the runtime image shipping python3, which the Levier runtime
// images do.
const connectProbeScript = `python3 -c 'import socket,sys; socket.create_connection((sys.argv[1], int(sys.argv[2])), 3).close()' "$0" "$1"`

// TestDockerProviderLiveNetworkNoneCannotReachGateway proves the negative half
// of the P0-5 acceptance: "network=none 时 Hello 必须失败". It first confirms the
// gateway is reachable from the dedicated sandbox network (otherwise the
// environment is not configured and the check would be vacuous), then asserts a
// network=none probe cannot connect to the same address.
//
// It is opt-in: set LEVIER_DOCKER_TEST_IMAGE to a runtime image with python3,
// LEVIER_DOCKER_TEST_GATEWAY to a reachable host:port, and
// LEVIER_DOCKER_TEST_NETWORK to the dedicated network it is reachable on. The
// positive Hello → TaskAssign → terminal path is covered by the P1-3 real E2E
// (TestSandboxLiveHelloAndTerminal).
func TestDockerProviderLiveNetworkNoneCannotReachGateway(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	if image == "" {
		t.Skip("set LEVIER_DOCKER_TEST_IMAGE to run against a real Docker engine")
	}
	gateway := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_GATEWAY"))
	network := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_NETWORK"))
	if gateway == "" || network == "" {
		t.Skip("set LEVIER_DOCKER_TEST_GATEWAY and LEVIER_DOCKER_TEST_NETWORK to check the boundary")
	}
	host, port, err := net.SplitHostPort(gateway)
	if err != nil {
		t.Fatalf("LEVIER_DOCKER_TEST_GATEWAY %q is not host:port: %v", gateway, err)
	}

	provider, err := NewDockerProvider(DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	ctx := context.Background()

	// The gateway must be reachable from the dedicated network; otherwise the
	// negative assertion below would pass for the wrong reason.
	if status := provider.runConnectProbe(ctx, t, image, network, host, port); status != 0 {
		t.Skipf("gateway %q is not reachable from network %q; cannot prove isolation", gateway, network)
	}
	if status := provider.runConnectProbe(ctx, t, image, NetworkNone, host, port); status == 0 {
		t.Fatalf("network=none probe reached %q; a sandbox without a network must not call the gateway", gateway)
	}
}

// runConnectProbe creates and starts one short-lived container on the given
// network and returns its exit status.
func (p *DockerProvider) runConnectProbe(
	ctx context.Context,
	t *testing.T,
	image, networkMode, host, port string,
) int64 {
	t.Helper()
	id, err := p.createAndStart(ctx, dockerCreateRequest{
		Image:      image,
		User:       DefaultUser,
		WorkingDir: "/",
		Entrypoint: []string{"/bin/sh", "-c", connectProbeScript, host, port},
		HostConfig: dockerHostConfig{
			ReadonlyRootfs: true,
			NetworkMode:    networkMode,
		},
	})
	if err != nil {
		t.Fatalf("probe create/start on %q: %v", networkMode, err)
	}
	defer p.removeBestEffort(id)
	status, err := p.waitContainer(ctx, id)
	if err != nil {
		t.Fatalf("probe wait on %q: %v", networkMode, err)
	}
	return status
}
