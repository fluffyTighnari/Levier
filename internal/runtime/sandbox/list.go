// Levier — internal/runtime/sandbox
//
// Docker Engine listing of managed sandbox containers, keyed by label.
//
// Copyright 2026 The Levier Authors.
package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ListManaged lists every container carrying the levier.managed=sandbox label.
//
// It is the discovery half of the reaper: labels survive a control-plane
// restart, so the engine, not process memory, is the source of truth for what
// still exists.
func (p *DockerProvider) ListManaged(ctx context.Context) ([]ManagedContainer, error) {
	return p.ListByLabel(ctx, LabelManaged, ManagedSandbox)
}

// ListByLabel lists every container carrying one exact label value.
func (p *DockerProvider) ListByLabel(ctx context.Context, key, value string) ([]ManagedContainer, error) {
	filter, err := json.Marshal(map[string][]string{
		"label": {key + "=" + value},
	})
	if err != nil {
		return nil, fmt.Errorf("docker: encode container filter: %w", err)
	}
	query := url.Values{
		"all":     []string{"true"},
		"filters": []string{string(filter)},
	}

	resp, body, err := p.do(ctx, http.MethodGet, "/containers/json", query, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, dockerResponseError("list containers", resp, body)
	}

	var listed []struct {
		ID      string            `json:"Id"`
		Labels  map[string]string `json:"Labels"`
		State   string            `json:"State"`
		Created int64             `json:"Created"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		return nil, fmt.Errorf("docker: decode list response: %w", err)
	}

	containers := make([]ManagedContainer, 0, len(listed))
	for _, item := range listed {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		status := StatusStopped
		if item.State == string(StatusRunning) {
			status = StatusRunning
		}
		createdAt := time.Time{}
		if item.Created > 0 {
			createdAt = time.Unix(item.Created, 0).UTC()
		}
		containers = append(containers, ManagedContainer{
			ID:        id,
			RunID:     item.Labels[LabelRun],
			Labels:    item.Labels,
			Status:    status,
			CreatedAt: createdAt,
		})
	}
	return containers, nil
}
