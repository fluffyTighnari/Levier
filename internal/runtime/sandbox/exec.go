// Levier — internal/runtime/sandbox
//
// Interactive exec sessions for a managed container. Docker upgrades the
// /exec/{id}/start request to a raw TCP stream; this file keeps that stream
// behind a small io.ReadWriteCloser so the HTTP layer can bridge it to a
// browser terminal.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"
)

// ExecSession is one attached interactive process.
type ExecSession struct {
	id       string
	conn     net.Conn
	reader   *bufio.Reader
	provider *DockerProvider
}

// StartExec creates and starts an interactive exec session in a container.
func (p *DockerProvider) StartExec(ctx context.Context, containerID string, cmd []string, env map[string]string, workdir string, tty bool, cols, rows int) (*ExecSession, error) {
	if strings.TrimSpace(containerID) == "" {
		return nil, fmt.Errorf("docker: container id is required")
	}
	payload := map[string]any{
		"AttachStdin":  true,
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          tty,
		"Cmd":          cmd,
	}
	if len(env) > 0 {
		values := make([]string, 0, len(env))
		for key, value := range env {
			values = append(values, key+"="+value)
		}
		payload["Env"] = values
	}
	if strings.TrimSpace(workdir) != "" {
		payload["WorkingDir"] = workdir
	}
	resp, body, err := p.do(ctx, http.MethodPost, containerPath(containerID, "/exec"), nil, payload)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, dockerResponseError("create exec", resp, body)
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		return nil, fmt.Errorf("docker: decode exec response: %w", err)
	}
	if strings.TrimSpace(created.ID) == "" {
		return nil, fmt.Errorf("docker: exec response has no id")
	}

	conn, reader, err := p.dialExec(ctx, created.ID, tty)
	if err != nil {
		return nil, err
	}
	session := &ExecSession{id: created.ID, conn: conn, reader: reader, provider: p}
	if cols > 0 && rows > 0 {
		_ = session.Resize(ctx, cols, rows)
	}
	return session, nil
}

// Read reads the raw terminal output.
func (s *ExecSession) Read(p []byte) (int, error) {
	return s.reader.Read(p)
}

// Write sends terminal input.
func (s *ExecSession) Write(p []byte) (int, error) {
	return s.conn.Write(p)
}

// Close closes the upgraded connection.
func (s *ExecSession) Close() error {
	if s == nil || s.conn == nil {
		return nil
	}
	return s.conn.Close()
}

// Resize changes the terminal window size.
func (s *ExecSession) Resize(ctx context.Context, cols, rows int) error {
	if s == nil || s.provider == nil || strings.TrimSpace(s.id) == "" {
		return nil
	}
	query := url.Values{
		"h": []string{fmt.Sprintf("%d", rows)},
		"w": []string{fmt.Sprintf("%d", cols)},
	}
	resp, body, err := s.provider.do(ctx, http.MethodPost, "/exec/"+s.id+"/resize", query, nil)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return dockerResponseError("resize exec", resp, body)
	}
	return nil
}

func (p *DockerProvider) dialExec(ctx context.Context, execID string, tty bool) (net.Conn, *bufio.Reader, error) {
	network, address, err := dockerDialTarget(p.host)
	if err != nil {
		return nil, nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, nil, fmt.Errorf("docker: dial exec stream: %w", err)
	}
	payload, _ := json.Marshal(map[string]any{"Detach": false, "Tty": tty})
	request := strings.Join([]string{
		"POST /" + p.apiVersion + "/exec/" + execID + "/start HTTP/1.1",
		"Host: docker",
		"Content-Type: application/json",
		"Connection: Upgrade",
		"Upgrade: tcp",
		fmt.Sprintf("Content-Length: %d", len(payload)),
		"",
		"",
	}, "\r\n") + string(payload)
	if _, err := conn.Write([]byte(request)); err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("docker: start exec: %w", err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("docker: start exec response: %w", err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols && response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		conn.Close()
		return nil, nil, fmt.Errorf("docker: start exec failed: %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	return conn, reader, nil
}

func dockerDialTarget(host string) (string, string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	}
	if host == "" {
		if runtime.GOOS == "windows" {
			return "", "", fmt.Errorf("docker: terminal exec needs a tcp:// or unix:// endpoint on Windows")
		}
		return "unix", DefaultDockerSocket, nil
	}
	lower := strings.ToLower(host)
	switch {
	case strings.HasPrefix(lower, "tcp://"), strings.HasPrefix(lower, "http://"):
		parsed, err := url.Parse(host)
		if err != nil || parsed.Host == "" {
			return "", "", fmt.Errorf("docker: invalid exec endpoint %q", host)
		}
		return "tcp", parsed.Host, nil
	case strings.HasPrefix(lower, "unix://"):
		path := host[len("unix://"):]
		if path == "" {
			return "", "", fmt.Errorf("docker: unix endpoint has no path")
		}
		return "unix", path, nil
	case strings.HasPrefix(host, "/"):
		return "unix", host, nil
	default:
		return "", "", fmt.Errorf("docker: terminal exec does not support endpoint %q", host)
	}
}

// Ensure net.Conn stays referenced by the session wrapper even when tests use
// a custom transport.
var _ io.ReadWriteCloser = (*ExecSession)(nil)
