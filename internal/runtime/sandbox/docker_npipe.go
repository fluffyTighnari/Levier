// Levier — internal/runtime/sandbox
//
// Parse a Windows named-pipe Docker endpoint into the path winio dials.
//
// Copyright 2026 The Levier Authors.

package sandbox

import (
	"fmt"
	"strings"
)

const npipeScheme = "npipe://"

// namedPipePath turns a Docker npipe URL such as
// "npipe:////./pipe/dockerDesktopLinuxEngine" into the Windows device path
// `\\.\pipe\dockerDesktopLinuxEngine` that winio expects. Both the URL form
// Docker emits and a backslash form are accepted.
func namedPipePath(host string) (string, error) {
	trimmed := strings.TrimSpace(host)
	if len(trimmed) < len(npipeScheme) || !strings.EqualFold(trimmed[:len(npipeScheme)], npipeScheme) {
		return "", fmt.Errorf("docker: %q is not an npipe endpoint", host)
	}
	rest := strings.TrimLeft(trimmed[len(npipeScheme):], `/\`)
	rest = strings.ReplaceAll(rest, "/", `\`)
	rest = strings.TrimPrefix(rest, `.\`)
	rest = strings.TrimPrefix(rest, `\`)
	if rest == "" || !strings.HasPrefix(strings.ToLower(rest), `pipe\`) {
		return "", fmt.Errorf(
			"docker: npipe endpoint %q must name a pipe like npipe:////./pipe/docker_engine",
			host,
		)
	}
	return `\\.\` + rest, nil
}
