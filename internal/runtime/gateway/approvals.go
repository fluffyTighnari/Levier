// Levier — internal/runtime/gateway
//
// Tool approval decisions.
//
// Copyright 2026 The Levier Authors.
package gateway

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Approval decisions a person can give.
const (
	DecisionApproved = "approved"
	DecisionDenied   = "denied"
)

// ErrApprovalPending reports that a call is still waiting for a person.
var ErrApprovalPending = errors.New("tool approval is pending")

// ErrNoPendingApproval reports a decision with no call to apply it to.
var ErrNoPendingApproval = errors.New("no tool approval is pending")

// ApprovalStore records which tool call is waiting for a person, and what that
// person decided. It is keyed by run because a run calls tools one at a time.
type ApprovalStore interface {
	// RequestApproval records the waiting call. It returns the current decision,
	// or an empty string while nobody has answered.
	RequestApproval(ctx context.Context, runID, invocationID, toolName string) (string, error)
	// DecideApproval stamps the answer onto the pending call for one run.
	DecideApproval(ctx context.Context, runID string, approved bool) (string, error)
}

// PostgresApprovalStore implements ApprovalStore on tool_approvals.
type PostgresApprovalStore struct {
	pool *pgxpool.Pool
}

// NewPostgresApprovalStore returns a PostgreSQL approval store.
func NewPostgresApprovalStore(pool *pgxpool.Pool) *PostgresApprovalStore {
	return &PostgresApprovalStore{pool: pool}
}

// RequestApproval records the waiting call and reports the current decision.
func (s *PostgresApprovalStore) RequestApproval(
	ctx context.Context,
	runID, invocationID, toolName string,
) (string, error) {
	if s == nil || s.pool == nil {
		return "", fmt.Errorf("gateway: postgres pool is nil")
	}
	if runID == "" || invocationID == "" || toolName == "" {
		return "", fmt.Errorf("gateway: run_id, invocation_id, and tool_name are required")
	}
	// Only an undecided row may be re-pointed at a newer call: overwriting a
	// decided row would silently reuse an answer that belonged to another call.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO tool_approvals (run_id, invocation_id, tool_name)
		VALUES ($1, $2, $3)
		ON CONFLICT (run_id) DO UPDATE SET
			invocation_id = EXCLUDED.invocation_id,
			tool_name = EXCLUDED.tool_name
		WHERE tool_approvals.decision IS NULL
	`, runID, invocationID, toolName); err != nil {
		return "", fmt.Errorf("gateway: request approval: %w", err)
	}

	var decision *string
	var storedInvocation string
	err := s.pool.QueryRow(ctx, `
		SELECT invocation_id, decision FROM tool_approvals WHERE run_id = $1
	`, runID).Scan(&storedInvocation, &decision)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("gateway: read approval: %w", err)
	}
	if storedInvocation != invocationID || decision == nil {
		// The pending row belongs to another call, so this one is still waiting.
		return "", nil
	}
	return *decision, nil
}

// DecideApproval answers the pending call for one run.
func (s *PostgresApprovalStore) DecideApproval(
	ctx context.Context,
	runID string,
	approved bool,
) (string, error) {
	if s == nil || s.pool == nil {
		return "", fmt.Errorf("gateway: postgres pool is nil")
	}
	decision := DecisionDenied
	if approved {
		decision = DecisionApproved
	}
	var invocationID string
	err := s.pool.QueryRow(ctx, `
		UPDATE tool_approvals
		SET decision = $2, decided_at = now()
		WHERE run_id = $1 AND decision IS NULL
		RETURNING invocation_id
	`, runID, decision).Scan(&invocationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoPendingApproval
	}
	if err != nil {
		return "", fmt.Errorf("gateway: decide approval: %w", err)
	}
	return invocationID, nil
}
