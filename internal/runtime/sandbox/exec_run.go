// Levier — internal/runtime/sandbox
//
// Non-interactive exec for managed containers. Interactive terminals use
// StartExec; this small surface runs a bounded command and returns its output.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ExecResult is the bounded output and exit status of one container command.
type ExecResult struct {
	Output   string `json:"output"`
	ExitCode int    `json:"exit_code"`
}

// ExecContainer runs one command in a running container and waits for it to
// finish. The command's stdout and stderr are combined. A non-zero exit status
// is returned in ExecResult, not as an error.
func (p *DockerProvider) ExecContainer(ctx context.Context, containerID string, cmd []string, env map[string]string, workdir string) (ExecResult, error) {
	if strings.TrimSpace(containerID) == "" {
		return ExecResult{}, fmt.Errorf("docker: container id is required")
	}
	if len(cmd) == 0 {
		return ExecResult{}, fmt.Errorf("docker: exec command is required")
	}
	payload := map[string]any{
		"AttachStdin":  false,
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          false,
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
		return ExecResult{}, err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return ExecResult{}, dockerResponseError("create exec", resp, body)
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		return ExecResult{}, fmt.Errorf("docker: decode exec response: %w", err)
	}
	if strings.TrimSpace(created.ID) == "" {
		return ExecResult{}, fmt.Errorf("docker: exec response has no id")
	}

	startResp, startBody, err := p.do(ctx, http.MethodPost, "/exec/"+created.ID+"/start", nil,
		map[string]any{"Detach": false, "Tty": false})
	if err != nil {
		return ExecResult{}, err
	}
	if startResp.StatusCode != http.StatusOK && startResp.StatusCode != http.StatusCreated {
		return ExecResult{}, dockerResponseError("start exec", startResp, startBody)
	}

	inspectResp, inspectBody, err := p.do(ctx, http.MethodGet, "/exec/"+created.ID+"/json", nil, nil)
	if err != nil {
		return ExecResult{}, err
	}
	if inspectResp.StatusCode != http.StatusOK {
		return ExecResult{}, dockerResponseError("inspect exec", inspectResp, inspectBody)
	}
	var inspect struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if err := json.Unmarshal(inspectBody, &inspect); err != nil {
		return ExecResult{}, fmt.Errorf("docker: decode exec inspect: %w", err)
	}
	if inspect.Running {
		return ExecResult{}, fmt.Errorf("docker: exec %s is still running", created.ID)
	}
	return ExecResult{Output: demuxDockerLogs(startBody), ExitCode: inspect.ExitCode}, nil
}
