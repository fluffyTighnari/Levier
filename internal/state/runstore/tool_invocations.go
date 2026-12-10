// Levier — internal/state/runstore
//
// Tool invocation reads for the operator timeline.
//
// Copyright 2026 The Levier Authors.
package runstore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	defaultToolInvocationLimit = 200
	maxToolInvocationLimit     = 1000
)

// ToolInvocation is one persisted tool execution for a run.
type ToolInvocation struct {
	InvocationID string          `json:"invocation_id"`
	RunID        string          `json:"run_id"`
	ToolName     string          `json:"tool_name"`
	Status       string          `json:"status"`
	ResultJSON   json.RawMessage `json:"result,omitempty"`
	ErrorJSON    json.RawMessage `json:"error,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	CompletedAt  *time.Time      `json:"completed_at,omitempty"`
}

// ListToolInvocations returns tool invocations for one run in execution order.
func (s *Store) ListToolInvocations(ctx context.Context, runID string, limit int) ([]ToolInvocation, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runstore: postgres pool is nil")
	}
	if runID == "" {
		return nil, fmt.Errorf("%w: run_id is required", ErrInvalidRun)
	}
	if limit <= 0 {
		limit = defaultToolInvocationLimit
	}
	if limit > maxToolInvocationLimit {
		limit = maxToolInvocationLimit
	}
	rows, err := s.pool.Query(ctx, `
		SELECT invocation_id, run_id, tool_name, status, result_json, error_json, created_at, completed_at
		FROM tool_invocations
		WHERE run_id = $1
		ORDER BY created_at, invocation_id
		LIMIT $2
	`, runID, limit)
	if err != nil {
		return nil, fmt.Errorf("list tool invocations: %w", err)
	}
	defer rows.Close()

	invocations := make([]ToolInvocation, 0, limit)
	for rows.Next() {
		var (
			invocation ToolInvocation
			result     *string
			errorJSON  *string
		)
		if err := rows.Scan(
			&invocation.InvocationID,
			&invocation.RunID,
			&invocation.ToolName,
			&invocation.Status,
			&result,
			&errorJSON,
			&invocation.CreatedAt,
			&invocation.CompletedAt,
		); err != nil {
			return nil, fmt.Errorf("list tool invocations: scan: %w", err)
		}
		if result != nil {
			invocation.ResultJSON = json.RawMessage(*result)
		}
		if errorJSON != nil {
			invocation.ErrorJSON = json.RawMessage(*errorJSON)
		}
		invocations = append(invocations, invocation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tool invocations: rows: %w", err)
	}
	return invocations, nil
}
