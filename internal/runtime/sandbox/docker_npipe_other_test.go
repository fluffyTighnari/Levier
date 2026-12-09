// Levier — internal/runtime/sandbox
//
// Non-Windows behaviour: a named-pipe endpoint fails with actionable advice.
//
// Copyright 2026 The Levier Authors.

//go:build !windows

package sandbox

import (
	"strings"
	"testing"
)

func TestDockerProviderRejectsNamedPipeOffWindows(t *testing.T) {
	_, err := NewDockerProvider(DockerConfig{Host: "npipe:////./pipe/dockerDesktopLinuxEngine"})
	if err == nil {
		t.Fatal("NewDockerProvider(npipe) error = nil, want a TCP proxy hint")
	}
	for _, want := range []string{"Windows host", "TCP", "LEVIER_SANDBOX_DOCKER_HOST"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to mention %q", err, want)
		}
	}
}

func TestDefaultDockerHostOffWindowsIsUnixSocket(t *testing.T) {
	if got, want := defaultDockerHost(), "unix://"+DefaultDockerSocket; got != want {
		t.Fatalf("defaultDockerHost() = %q, want %q", got, want)
	}
}
