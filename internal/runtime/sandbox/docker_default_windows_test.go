// Levier — internal/runtime/sandbox
//
// Windows default endpoint: Docker Desktop's Linux-engine named pipe.
//
// Copyright 2026 The Levier Authors.

//go:build windows

package sandbox

import "testing"

func TestDefaultDockerHostUsesDesktopPipe(t *testing.T) {
	if got := defaultDockerHost(); got != defaultDockerDesktopPipe {
		t.Fatalf("defaultDockerHost() = %q, want %q", got, defaultDockerDesktopPipe)
	}
	baseURL, transport, err := dockerEndpoint(defaultDockerHost())
	if err != nil {
		t.Fatalf("dockerEndpoint(defaultDockerHost()) error = %v", err)
	}
	if baseURL != "http://docker" || transport == nil {
		t.Fatalf("dockerEndpoint(defaultDockerHost()) = %q, %v; want an npipe transport", baseURL, transport)
	}
}
