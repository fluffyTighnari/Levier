// Levier — internal/runtime/sandbox
//
// Windows named-pipe Docker endpoint (Docker Desktop and Windows containers).
//
// Copyright 2026 The Levier Authors.

//go:build windows

package sandbox

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/Microsoft/go-winio"
)

const (
	npipeDialTimeout = 30 * time.Second
	// defaultDockerDesktopPipe is the Linux-engine pipe Docker Desktop uses by
	// default. Windows-containers engines expose \\.\pipe\docker_engine instead;
	// set DockerConfig.Host to point at one of those.
	defaultDockerDesktopPipe = "npipe:////./pipe/dockerDesktopLinuxEngine"
)

// defaultDockerHost is the engine endpoint used when neither DockerConfig.Host
// nor DOCKER_HOST is set. Docker Desktop publishes its Linux engine over a
// named pipe, so a Windows host needs no extra configuration.
func defaultDockerHost() string {
	return defaultDockerDesktopPipe
}

// namedPipeDockerEndpoint dials the Docker engine over a Windows named pipe.
// Docker Desktop exposes its Linux engine at
// npipe:////./pipe/dockerDesktopLinuxEngine, so the same HTTP client works once
// the transport speaks the pipe.
func namedPipeDockerEndpoint(host string) (string, *http.Transport, error) {
	pipePath, err := namedPipePath(host)
	if err != nil {
		return "", nil, err
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialCtx, cancel := context.WithTimeout(ctx, npipeDialTimeout)
			defer cancel()
			return winio.DialPipeContext(dialCtx, pipePath)
		},
	}
	return "http://docker", transport, nil
}
