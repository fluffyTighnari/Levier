// Levier — Runtime container desired state.
//
// Copyright 2026 The Levier Authors.
package runtimestore

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ContainerState is the persisted desired state for one managed container.
type ContainerState struct {
	RuntimeName  string    `json:"runtime_name"`
	Role         string    `json:"role"`
	DesiredState string    `json:"desired_state"`
	ContainerID  string    `json:"container_id,omitempty"`
	RevisionID   string    `json:"revision_id,omitempty"`
	ActualState  string    `json:"actual_state"`
	LastError    string    `json:"last_error,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	LastUsedAt   time.Time `json:"last_used_at"`
}

// SetContainerState upserts one managed container's desired state.
func (s *Store) SetContainerState(ctx context.Context, state ContainerState) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runtimestore: postgres pool is nil")
	}
	role := strings.TrimSpace(state.Role)
	if role != "runtime" && role != "workspace" {
		return fmt.Errorf("runtimestore: invalid container role %q", role)
	}
	desired := strings.TrimSpace(state.DesiredState)
	if desired != "running" && desired != "stopped" {
		return fmt.Errorf("runtimestore: invalid desired state %q", desired)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO runtime_containers
			(runtime_name, role, desired_state, container_id, revision_id,
			 actual_state, last_error, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (runtime_name, role) DO UPDATE SET
			desired_state = EXCLUDED.desired_state,
			container_id = EXCLUDED.container_id,
			revision_id = EXCLUDED.revision_id,
			actual_state = EXCLUDED.actual_state,
			last_error = EXCLUDED.last_error,
			updated_at = now()
	`, strings.TrimSpace(state.RuntimeName), role, desired,
		strings.TrimSpace(state.ContainerID), strings.TrimSpace(state.RevisionID),
		strings.TrimSpace(state.ActualState), strings.TrimSpace(state.LastError))
	if err != nil {
		return fmt.Errorf("runtimestore: set container state: %w", err)
	}
	return nil
}

// ListContainerStates returns every persisted managed container state.
func (s *Store) ListContainerStates(ctx context.Context) ([]ContainerState, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runtimestore: postgres pool is nil")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT runtime_name, role, desired_state, container_id, revision_id,
		       actual_state, last_error, updated_at, last_used_at
		FROM runtime_containers
		ORDER BY runtime_name, role
	`)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: list container states: %w", err)
	}
	defer rows.Close()
	states := make([]ContainerState, 0)
	for rows.Next() {
		var state ContainerState
		if err := rows.Scan(
			&state.RuntimeName, &state.Role, &state.DesiredState,
			&state.ContainerID, &state.RevisionID, &state.ActualState,
			&state.LastError, &state.UpdatedAt, &state.LastUsedAt,
		); err != nil {
			return nil, fmt.Errorf("runtimestore: scan container state: %w", err)
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtimestore: iterate container states: %w", err)
	}
	return states, nil
}

// TouchContainerState records activity for one managed container.
func (s *Store) TouchContainerState(ctx context.Context, runtimeName, role string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runtimestore: postgres pool is nil")
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE runtime_containers
		SET last_used_at = now(), updated_at = now()
		WHERE lower(runtime_name) = lower($1) AND role = $2
	`, strings.TrimSpace(runtimeName), strings.TrimSpace(role))
	if err != nil {
		return fmt.Errorf("runtimestore: touch container state: %w", err)
	}
	return nil
}

// DeleteContainerState removes one managed container's state.
func (s *Store) DeleteContainerState(ctx context.Context, runtimeName, role string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runtimestore: postgres pool is nil")
	}
	_, err := s.pool.Exec(ctx, `
		DELETE FROM runtime_containers
		WHERE lower(runtime_name) = lower($1) AND role = $2
	`, strings.TrimSpace(runtimeName), strings.TrimSpace(role))
	if err != nil {
		return fmt.Errorf("runtimestore: delete container state: %w", err)
	}
	return nil
}
