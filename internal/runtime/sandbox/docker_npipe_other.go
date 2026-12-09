// Levier — internal/runtime/sandbox
//
// Actionable error for a Windows named-pipe Docker endpoint on a non-Windows
// host. Named pipes only exist on Windows; elsewhere an operator must expose the
// engine over TCP.
//
// Copyright 2026 The Levier Authors.

//go:build !windows

package sandbox

import (
	"fmt"
	"net/http"
)

// defaultDockerHost is the engine endpoint used when neither DockerConfig.Host
// nor DOCKER_HOST is set. Unix sockets are the Linux/macOS default.
func defaultDockerHost() string {
	return "unix://" + DefaultDockerSocket
}

// namedPipeDockerEndpoint rejects npipe:// endpoints with the fix an operator
// needs: run the engine (or a socket proxy) on TCP and point the sandbox at it.
func namedPipeDockerEndpoint(host string) (string, *http.Transport, error) {
	return "", nil, fmt.Errorf(
		"docker: npipe endpoint %q requires a Windows host; on Linux/macOS expose the engine over TCP "+
			"(for example `socat TCP-LISTEN:2375,fork UNIX-CONNECT:/var/run/docker.sock`) and set "+
			"LEVIER_SANDBOX_DOCKER_HOST=tcp://127.0.0.1:2375",
		host,
	)
}
