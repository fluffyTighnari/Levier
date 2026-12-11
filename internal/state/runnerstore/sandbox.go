// Levier — one-off Runtime revision sandbox tasks.
//
// Tasks are queued by the admin API and claimed by a runner heartbeat. The
// runner owns execution; the control plane only stores bounded results.
//
// Copyright 2026 The Levier Authors.
package runnerstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

const (
	SandboxQueued    = "queued"
	SandboxRunning   = "running"
	SandboxCompleted = "completed"
	SandboxFailed    = "failed"

	sandboxClaimTimeout = 10 * time.Minute
	maxSandboxLogs      = 64 << 10
)

// ErrSandboxTaskNotFound reports an unknown sandbox task.
var ErrSandboxTaskNotFound = errors.New("runnerstore: sandbox task not found")

// SandboxRequest is the runner-facing, path-free test request. The revision
// source hash is the only workspace selector; a caller cannot name a host path.
type SandboxRequest struct {
	Mode        string   `json:"mode,omitempty"`
	Image       string   `json:"image,omitempty"`
	Command     []string `json:"command,omitempty"`
	TimeoutMS   int64    `json:"timeout_ms,omitempty"`
	MemoryBytes int64    `json:"memory_bytes,omitempty"`
	NanoCPUs    int64    `json:"nano_cpus,omitempty"`
	PIDsLimit   int64    `json:"pids_limit,omitempty"`
}

// SandboxTask is one queued or completed revision test.
type SandboxTask struct {
	TaskID      string         `json:"task_id"`
	RuntimeName string         `json:"runtime_name"`
	RevisionID  string         `json:"revision_id"`
	SourceHash  string         `json:"source_hash"`
	RunnerID    string         `json:"runner_id,omitempty"`
	Status      string         `json:"status"`
	Request     SandboxRequest `json:"request"`
	Mode        string         `json:"mode,omitempty"`
	ExitCode    *int           `json:"exit_code,omitempty"`
	Logs        string         `json:"logs,omitempty"`
	DurationMS  int64          `json:"duration_ms"`
	LastError   string         `json:"last_error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	ClaimedAt   *time.Time     `json:"claimed_at,omitempty"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// SandboxResult is the bounded runner output for one task.
type SandboxResult struct {
	Mode       string `json:"mode"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Logs       string `json:"logs,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// SandboxTaskInput is the admin-side task creation payload.
type SandboxTaskInput struct {
	RuntimeName string
	RevisionID  string
	SourceHash  string
	Request     SandboxRequest
}

const sandboxColumns = `
	task_id, runtime_name, revision_id, source_hash, runner_id, status,
	request_json, mode, exit_code, logs, duration_ms, last_error,
	created_at, claimed_at, completed_at, updated_at`

// CreateSandboxTask queues one revision test.
func (s *Store) CreateSandboxTask(ctx context.Context, input SandboxTaskInput) (SandboxTask, error) {
	if s == nil || s.pool == nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	input.RuntimeName = strings.TrimSpace(input.RuntimeName)
	input.RevisionID = strings.TrimSpace(input.RevisionID)
	input.SourceHash = strings.TrimSpace(input.SourceHash)
	if input.RuntimeName == "" || input.RevisionID == "" || input.SourceHash == "" {
		return SandboxTask{}, fmt.Errorf("runnerstore: runtime, revision, and source hash are required")
	}
	request, err := json.Marshal(input.Request)
	if err != nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: encode sandbox request: %w", err)
	}
	task, err := scanSandboxTask(s.pool.QueryRow(ctx, `
		INSERT INTO sandbox_tasks (
			task_id, runtime_name, revision_id, source_hash, status, request_json
		) VALUES ($1, $2, $3, $4, 'queued', $5::jsonb)
		RETURNING `+sandboxColumns,
		"sbx_"+id.New(), input.RuntimeName, input.RevisionID, input.SourceHash, string(request),
	))
	if err != nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: create sandbox task: %w", err)
	}
	return task, nil
}

// ClaimSandboxTasks leases up to limit queued tasks to one runner. Running
// tasks whose runner vanished are returned to the queue after ten minutes.
func (s *Store) ClaimSandboxTasks(ctx context.Context, runnerID string, limit int) ([]SandboxTask, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	if runnerID == "" {
		return nil, fmt.Errorf("runnerstore: runner_id is required")
	}
	if limit <= 0 || limit > 4 {
		limit = 1
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: begin sandbox claim: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `
		UPDATE sandbox_tasks
		SET status = 'queued', runner_id = '', claimed_at = NULL, updated_at = now()
		WHERE status = 'running' AND claimed_at < now() - $1::interval
	`, fmt.Sprintf("%d milliseconds", sandboxClaimTimeout.Milliseconds())); err != nil {
		return nil, fmt.Errorf("runnerstore: reclaim stale sandbox tasks: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT task_id
		FROM sandbox_tasks
		WHERE status = 'queued'
		ORDER BY created_at
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: select sandbox tasks: %w", err)
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			rows.Close()
			return nil, fmt.Errorf("runnerstore: scan sandbox id: %w", err)
		}
		ids = append(ids, taskID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate sandbox ids: %w", err)
	}
	if len(ids) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("runnerstore: commit empty sandbox claim: %w", err)
		}
		return []SandboxTask{}, nil
	}
	claimedRows, err := tx.Query(ctx, `
		UPDATE sandbox_tasks
		SET status = 'running', runner_id = $1, claimed_at = now(), updated_at = now()
		WHERE task_id = ANY($2)
		RETURNING `+sandboxColumns,
		runnerID, ids,
	)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: claim sandbox tasks: %w", err)
	}
	tasks, err := scanSandboxTasks(claimedRows)
	claimedRows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("runnerstore: commit sandbox claim: %w", err)
	}
	return tasks, nil
}

// GetSandboxTask returns one task for the admin poll.
func (s *Store) GetSandboxTask(ctx context.Context, taskID string) (SandboxTask, error) {
	if s == nil || s.pool == nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	task, err := scanSandboxTask(s.pool.QueryRow(ctx, `
		SELECT `+sandboxColumns+` FROM sandbox_tasks WHERE task_id = $1
	`, strings.TrimSpace(taskID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return SandboxTask{}, ErrSandboxTaskNotFound
	}
	if err != nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: get sandbox task: %w", err)
	}
	return task, nil
}

// CompleteSandboxTask stores a runner result. A non-zero exit code is a
// completed test; only an execution error marks the task failed.
func (s *Store) CompleteSandboxTask(ctx context.Context, runnerID, taskID string, result SandboxResult) (SandboxTask, error) {
	if s == nil || s.pool == nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	taskID = strings.TrimSpace(taskID)
	if runnerID == "" || taskID == "" {
		return SandboxTask{}, fmt.Errorf("runnerstore: runner_id and task_id are required")
	}
	result.Mode = strings.TrimSpace(result.Mode)
	if len(result.Logs) > maxSandboxLogs {
		result.Logs = result.Logs[:maxSandboxLogs] + "\n[truncated]"
	}
	result.Error = strings.TrimSpace(result.Error)
	if len(result.Error) > 4<<10 {
		result.Error = result.Error[:4<<10]
	}
	if result.DurationMS < 0 {
		result.DurationMS = 0
	}
	status := SandboxCompleted
	if result.Error != "" {
		status = SandboxFailed
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: encode sandbox result: %w", err)
	}
	task, err := scanSandboxTask(s.pool.QueryRow(ctx, `
		UPDATE sandbox_tasks SET
			status = $3,
			result_json = $4::jsonb,
			mode = $5,
			exit_code = $6,
			logs = $7,
			duration_ms = $8,
			last_error = $9,
			completed_at = now(),
			updated_at = now()
		WHERE task_id = $1 AND runner_id = $2 AND status = 'running'
		RETURNING `+sandboxColumns,
		taskID, runnerID, status, string(encoded), result.Mode,
		result.ExitCode, result.Logs, result.DurationMS, result.Error,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return SandboxTask{}, ErrSandboxTaskNotFound
	}
	if err != nil {
		return SandboxTask{}, fmt.Errorf("runnerstore: complete sandbox task: %w", err)
	}
	return task, nil
}

func scanSandboxTask(row pgx.Row) (SandboxTask, error) {
	var task SandboxTask
	var request []byte
	if err := row.Scan(
		&task.TaskID, &task.RuntimeName, &task.RevisionID, &task.SourceHash,
		&task.RunnerID, &task.Status, &request, &task.Mode, &task.ExitCode,
		&task.Logs, &task.DurationMS, &task.LastError, &task.CreatedAt,
		&task.ClaimedAt, &task.CompletedAt, &task.UpdatedAt,
	); err != nil {
		return SandboxTask{}, err
	}
	if len(request) > 0 {
		_ = json.Unmarshal(request, &task.Request)
	}
	return task, nil
}

func scanSandboxTasks(rows pgx.Rows) ([]SandboxTask, error) {
	tasks := make([]SandboxTask, 0)
	for rows.Next() {
		task, err := scanSandboxTask(rows)
		if err != nil {
			return nil, fmt.Errorf("runnerstore: scan sandbox task: %w", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate sandbox tasks: %w", err)
	}
	return tasks, nil
}
