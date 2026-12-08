// Levier — internal/runtime/sandbox
//
// Docker Engine API client that implements the SandboxProvider lifecycle:
// create + start a container from a Spec, force-remove it, and inspect it.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultDockerSocket is the host-unix-socket the engine listens on by
	// default. A docker-socket-proxy also speaks HTTP over a unix socket, so the
	// same transport works for a proxy socket.
	DefaultDockerSocket = "/var/run/docker.sock"
	// defaultDockerAPIVersion is the minimum engine API this client targets.
	defaultDockerAPIVersion = "v1.43"
	// maxDockerBodyBytes bounds response bodies so a misbehaving endpoint cannot
	// exhaust memory. Error bodies are snippets, not payloads.
	maxDockerBodyBytes = 1 << 20
)

// DockerConfig configures a DockerProvider.
type DockerConfig struct {
	// Host is the engine endpoint. Accepted forms: unix:///path/to.sock,
	// tcp://host:port, http(s)://host:port, or a bare unix socket path.
	// Empty falls back to DOCKER_HOST, then DefaultDockerSocket.
	Host string
	// APIVersion overrides the engine API version segment (for example "v1.43").
	APIVersion string
	// HTTPClient overrides the default client. Used by tests and by callers that
	// need a preconfigured proxy or TLS setup. When set, Host still selects the
	// base URL.
	HTTPClient *http.Client
}

// DockerProvider talks to a Docker Engine over its HTTP API. It satisfies the
// SandboxProvider lifecycle structurally, so this package does not import the
// ports package (which imports this one).
type DockerProvider struct {
	baseURL string
	client  *http.Client
}

// NewDockerProvider validates the endpoint and returns a ready client.
func NewDockerProvider(cfg DockerConfig) (*DockerProvider, error) {
	baseURL, transport, err := dockerEndpoint(cfg.Host)
	if err != nil {
		return nil, err
	}

	client := cfg.HTTPClient
	if client == nil {
		if transport != nil {
			client = &http.Client{Transport: transport}
		} else {
			client = &http.Client{}
		}
	}

	apiVersion := normalizeAPIVersion(cfg.APIVersion)
	return &DockerProvider{
		baseURL: strings.TrimRight(baseURL, "/") + "/" + apiVersion,
		client:  client,
	}, nil
}

// Launch creates the container described by spec and starts it. The returned id
// is the engine's container id. If the container is created but cannot start,
// it is force-removed so a failed launch leaves nothing behind.
func (p *DockerProvider) Launch(ctx context.Context, spec Spec) (string, error) {
	spec = spec.withIsolationDefaults()
	if err := spec.Validate(); err != nil {
		return "", err
	}
	spec = spec.withResourceDefaults()

	resp, body, err := p.do(ctx, http.MethodPost, "/containers/create", nil, newCreateRequest(spec))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", dockerResponseError("create container", resp, body)
	}

	var created struct {
		ID       string   `json:"Id"`
		Warnings []string `json:"Warnings"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("docker: decode create response: %w", err)
	}
	if strings.TrimSpace(created.ID) == "" {
		return "", errors.New("docker: create response has no container id")
	}

	startResp, startBody, err := p.do(ctx, http.MethodPost, containerPath(created.ID, "/start"), nil, nil)
	if err != nil {
		p.removeBestEffort(created.ID)
		return "", err
	}
	switch startResp.StatusCode {
	case http.StatusNoContent, http.StatusNotModified, http.StatusOK:
		return created.ID, nil
	default:
		p.removeBestEffort(created.ID)
		return "", dockerResponseError("start container", startResp, startBody)
	}
}

// Stop force-removes the container. A container that is already gone is not an
// error, so repeated cleanup is safe.
func (p *DockerProvider) Stop(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("docker: container id is required")
	}
	query := url.Values{"force": []string{"true"}}
	resp, body, err := p.do(ctx, http.MethodDelete, containerPath(id, ""), query, nil)
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		return dockerResponseError("remove container", resp, body)
	}
}

// Inspect reports the container's state. A missing container maps to
// ErrNotFound so callers can tell "gone" from "exists but stopped".
func (p *DockerProvider) Inspect(ctx context.Context, id string) (Instance, error) {
	if strings.TrimSpace(id) == "" {
		return Instance{}, errors.New("docker: container id is required")
	}
	resp, body, err := p.do(ctx, http.MethodGet, containerPath(id, "/json"), nil, nil)
	if err != nil {
		return Instance{}, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return Instance{}, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return Instance{}, dockerResponseError("inspect container", resp, body)
	}

	var inspected struct {
		ID    string `json:"Id"`
		State struct {
			Status  string `json:"Status"`
			Running bool   `json:"Running"`
		} `json:"State"`
	}
	if err := json.Unmarshal(body, &inspected); err != nil {
		return Instance{}, fmt.Errorf("docker: decode inspect response: %w", err)
	}
	instanceID := inspected.ID
	if instanceID == "" {
		instanceID = id
	}
	status := StatusStopped
	if inspected.State.Running || inspected.State.Status == string(StatusRunning) {
		status = StatusRunning
	}
	return Instance{ID: instanceID, Status: status}, nil
}

// removeBestEffort is cleanup on a failed launch. It uses a short detached
// timeout so a cancelled launch context does not leak the half-created
// container.
func (p *DockerProvider) removeBestEffort(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = p.Stop(ctx, id)
}

func (p *DockerProvider) do(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body any,
) (*http.Response, []byte, error) {
	endpoint := p.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("docker: encode %s request: %w", path, err)
		}
		reader = bytes.NewReader(encoded)
	}

	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, nil, fmt.Errorf("docker: build %s request: %w", path, err)
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := p.client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("docker: %s %s: %w", method, path, err)
	}
	defer response.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(response.Body, maxDockerBodyBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("docker: read %s %s response: %w", method, path, err)
	}
	return response, payload, nil
}

type dockerCreateRequest struct {
	Image      string            `json:"Image"`
	User       string            `json:"User,omitempty"`
	WorkingDir string            `json:"WorkingDir,omitempty"`
	Env        []string          `json:"Env,omitempty"`
	Labels     map[string]string `json:"Labels,omitempty"`
	Mounts     []dockerMount     `json:"Mounts,omitempty"`
	HostConfig dockerHostConfig  `json:"HostConfig"`
}

type dockerMount struct {
	Type   string `json:"Type"`
	Source string `json:"Source"`
	Target string `json:"Target"`
}

type dockerHostConfig struct {
	Memory         int64             `json:"Memory,omitempty"`
	NanoCpus       int64             `json:"NanoCpus,omitempty"`
	PidsLimit      int64             `json:"PidsLimit,omitempty"`
	ReadonlyRootfs bool              `json:"ReadonlyRootfs,omitempty"`
	Tmpfs          map[string]string `json:"Tmpfs,omitempty"`
	NetworkMode    string            `json:"NetworkMode,omitempty"`
}

func newCreateRequest(spec Spec) dockerCreateRequest {
	request := dockerCreateRequest{
		Image:      spec.Image,
		User:       strings.TrimSpace(spec.Isolation.User),
		WorkingDir: WorkspacePath,
		Labels:     spec.Labels,
		HostConfig: dockerHostConfig{
			Memory:         spec.Resources.MemoryBytes,
			NanoCpus:       spec.Resources.NanoCPUs,
			PidsLimit:      spec.Resources.PIDsLimit,
			ReadonlyRootfs: true,
			Tmpfs:          spec.Isolation.Tmpfs,
			NetworkMode:    strings.TrimSpace(spec.Isolation.Network.Mode),
		},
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

	for _, mount := range spec.Mounts {
		request.Mounts = append(request.Mounts, dockerMount{
			Type:   mount.Type,
			Source: mount.Source,
			Target: mount.Target,
		})
	}
	return request
}

// containerPath builds a path under one container, escaping the id and
// dropping empty suffixes. Docker ids are hex, but escaping keeps a caller
// error from turning into path traversal.
func containerPath(id, suffix string) string {
	return "/containers/" + url.PathEscape(id) + suffix
}

func dockerResponseError(operation string, response *http.Response, body []byte) error {
	message := strings.TrimSpace(string(body))
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Message != "" {
		message = payload.Message
	}
	if len(message) > 512 {
		message = message[:512]
	}
	if message == "" {
		return fmt.Errorf("docker: %s failed with status %d", operation, response.StatusCode)
	}
	return fmt.Errorf("docker: %s failed with status %d: %s", operation, response.StatusCode, message)
}

// dockerEndpoint resolves a host setting to a base URL and, for unix sockets, a
// transport that dials the socket.
func dockerEndpoint(host string) (string, *http.Transport, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	}
	if host == "" {
		host = "unix://" + DefaultDockerSocket
	}

	switch {
	case strings.HasPrefix(host, "unix://"):
		return unixDockerEndpoint(strings.TrimPrefix(host, "unix://"))
	case strings.HasPrefix(host, "tcp://"):
		address := strings.TrimPrefix(host, "tcp://")
		if address == "" {
			return "", nil, fmt.Errorf("docker: tcp host has no address")
		}
		return "http://" + address, nil, nil
	case strings.HasPrefix(host, "http://"), strings.HasPrefix(host, "https://"):
		return strings.TrimRight(host, "/"), nil, nil
	case strings.HasPrefix(host, "/"):
		return unixDockerEndpoint(host)
	default:
		return "", nil, fmt.Errorf("docker: unsupported host %q", host)
	}
}

func unixDockerEndpoint(socketPath string) (string, *http.Transport, error) {
	socketPath = strings.TrimSpace(socketPath)
	if socketPath == "" {
		return "", nil, fmt.Errorf("docker: unix host has no socket path")
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return "http://docker", transport, nil
}

func normalizeAPIVersion(version string) string {
	version = strings.Trim(strings.TrimSpace(version), "/")
	if version == "" {
		return defaultDockerAPIVersion
	}
	if !strings.HasPrefix(version, "v") {
		return "v" + version
	}
	return version
}
