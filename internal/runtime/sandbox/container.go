// Levier — internal/runtime/sandbox
//
// Generic long-lived container launch. Sandbox containers remain one-shot and
// hardened by Spec; Runtime containers use this smaller surface so the same
// Docker client can create, inspect, stop, and read logs for a managed process.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ContainerMount is one bind or volume mount for a managed container.
type ContainerMount struct {
	Type     string
	Source   string
	Target   string
	ReadOnly bool
}

// ContainerSpec describes a long-lived managed container. It deliberately does
// not share Sandbox Spec: a Runtime needs a writable workspace bind and an
// outbound-only network, while a sandbox needs a read-only rootfs and tmpfs.
type ContainerSpec struct {
	Image          string
	Name           string
	User           string
	WorkingDir     string
	Entrypoint     []string
	Cmd            []string
	Env            map[string]string
	Labels         map[string]string
	Mounts         []ContainerMount
	MemoryBytes    int64
	NanoCPUs       int64
	PIDsLimit      int64
	ReadonlyRootfs bool
	Tmpfs          map[string]string
	NetworkMode    string
	CapDrop        []string
	CapAdd         []string
	SecurityOpt    []string
	IpcMode        string
}

// LaunchContainer creates and starts one managed container. The returned id is
// the engine container id. A failed start removes the half-created container.
func (p *DockerProvider) LaunchContainer(ctx context.Context, spec ContainerSpec) (string, error) {
	if strings.TrimSpace(spec.Image) == "" {
		return "", errors.New("docker: image is required")
	}
	if spec.MemoryBytes < 0 || spec.NanoCPUs < 0 || spec.PIDsLimit < 0 {
		return "", errors.New("docker: resource limits must not be negative")
	}
	for _, mount := range spec.Mounts {
		if !strings.HasPrefix(mount.Target, "/") {
			return "", fmt.Errorf("docker: mount target %q must be absolute", mount.Target)
		}
		if strings.TrimSpace(mount.Source) == "" {
			return "", fmt.Errorf("docker: mount target %q has no source", mount.Target)
		}
	}

	request := dockerCreateRequest{
		Image:      spec.Image,
		User:       strings.TrimSpace(spec.User),
		WorkingDir: strings.TrimSpace(spec.WorkingDir),
		Entrypoint: append([]string(nil), spec.Entrypoint...),
		Cmd:        append([]string(nil), spec.Cmd...),
		Labels:     spec.Labels,
		HostConfig: dockerHostConfig{
			Memory:         spec.MemoryBytes,
			NanoCpus:       spec.NanoCPUs,
			PidsLimit:      spec.PIDsLimit,
			ReadonlyRootfs: spec.ReadonlyRootfs,
			Tmpfs:          spec.Tmpfs,
			NetworkMode:    strings.TrimSpace(spec.NetworkMode),
			CapDrop:        append([]string(nil), spec.CapDrop...),
			CapAdd:         append([]string(nil), spec.CapAdd...),
			SecurityOpt:    append([]string(nil), spec.SecurityOpt...),
			IpcMode:        strings.TrimSpace(spec.IpcMode),
		},
	}
	for _, mount := range spec.Mounts {
		request.HostConfig.Mounts = append(request.HostConfig.Mounts, dockerMount{
			Type: mount.Type, Source: mount.Source, Target: mount.Target, ReadOnly: mount.ReadOnly,
		})
	}
	if len(spec.Env) > 0 {
		keys := make([]string, 0, len(spec.Env))
		for key := range spec.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		request.Env = make([]string, 0, len(keys))
		for _, key := range keys {
			request.Env = append(request.Env, key+"="+spec.Env[key])
		}
	}
	return p.createAndStartNamed(ctx, request, spec.Name)
}

// WaitContainer blocks until a container exits and returns its exit status.
func (p *DockerProvider) WaitContainer(ctx context.Context, id string) (int64, error) {
	return p.waitContainer(ctx, id)
}

// ContainerLogs reads the tail of a container's stdout/stderr. Docker returns
// a multiplexed stream for non-TTY containers; the header is stripped here.
func (p *DockerProvider) ContainerLogs(ctx context.Context, id string, tail int) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errors.New("docker: container id is required")
	}
	if tail <= 0 {
		tail = 200
	}
	query := url.Values{
		"stdout": []string{"true"},
		"stderr": []string{"true"},
		"tail":   []string{strconv.Itoa(tail)},
	}
	response, body, err := p.do(ctx, http.MethodGet, containerPath(id, "/logs"), query, nil)
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", dockerResponseError("read container logs", response, body)
	}
	return demuxDockerLogs(body), nil
}

func demuxDockerLogs(body []byte) string {
	if len(body) < 8 {
		return string(body)
	}
	var builder strings.Builder
	for len(body) >= 8 {
		size := int(binary.BigEndian.Uint32(body[4:8]))
		body = body[8:]
		if size > len(body) {
			size = len(body)
		}
		builder.Write(body[:size])
		body = body[size:]
	}
	return builder.String()
}
