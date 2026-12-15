// Levier — host-side local Runtime initialization tasks.
//
// A runner creates a runtime.py scaffold and optionally a host virtual
// environment from the project's requirements file. The control plane never
// edits runner.yaml; the operator approves the generated spec locally.
//
// Copyright 2026 The Levier Authors.
package runnerstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

const (
	RuntimeInitQueued    = "queued"
	RuntimeInitRunning   = "running"
	RuntimeInitCompleted = "completed"
	RuntimeInitFailed    = "failed"

	runtimeInitClaimTimeout = 10 * time.Minute
	maxRuntimeInitError     = 4 << 10
	maxRuntimeInitOutput    = 64 << 10
)

// ErrRuntimeInitTaskNotFound reports an unknown host Runtime init task.
var ErrRuntimeInitTaskNotFound = errors.New("runnerstore: runtime init task not found")

// RuntimeInitTask is one host-side local Runtime initialization request.
type RuntimeInitTask struct {
	TaskID           string     `json:"task_id"`
	RunnerID         string     `json:"runner_id"`
	RuntimeName      string     `json:"runtime_name"`
	ProjectDir       string     `json:"project_dir"`
	Entrypoint       string     `json:"entrypoint"`
	RequirementsPath string     `json:"requirements_path"`
	CreateVenv       bool       `json:"create_venv"`
	RecreateVenv     bool       `json:"recreate_venv"`
	Status           string     `json:"status"`
	EntrypointPath   string     `json:"entrypoint_path,omitempty"`
	VenvPath         string     `json:"venv_path,omitempty"`
	PythonPath       string     `json:"python_path,omitempty"`
	Output           string     `json:"output,omitempty"`
	Error            string     `json:"error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ClaimedAt        *time.Time `json:"claimed_at,omitempty"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// RuntimeInitTaskInput is the admin-side creation payload.
type RuntimeInitTaskInput struct {
	RunnerID         string
	RuntimeName      string
	ProjectDir       string
	Entrypoint       string
	RequirementsPath string
	CreateVenv       bool
	RecreateVenv     bool
}

// RuntimeInitResult is the runner-side completion payload.
type RuntimeInitResult struct {
	EntrypointPath string `json:"entrypoint_path,omitempty"`
	VenvPath       string `json:"venv_path,omitempty"`
	PythonPath     string `json:"python_path,omitempty"`
	Output         string `json:"output,omitempty"`
	Error          string `json:"error,omitempty"`
}

const runtimeInitColumns = `
	task_id, runner_id, runtime_name, project_dir, entrypoint, requirements_path,
	create_venv, recreate_venv, status, entrypoint_path, venv_path, python_path, output, error,
	created_at, claimed_at, completed_at, updated_at`

// CreateRuntimeInitTask queues one host-side local Runtime init request.
func (s *Store) CreateRuntimeInitTask(ctx context.Context, input RuntimeInitTaskInput) (RuntimeInitTask, error) {
	if s == nil || s.pool == nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	input.RunnerID = strings.TrimSpace(input.RunnerID)
	input.RuntimeName = strings.TrimSpace(input.RuntimeName)
	input.ProjectDir = strings.TrimSpace(input.ProjectDir)
	input.Entrypoint = strings.TrimSpace(input.Entrypoint)
	input.RequirementsPath = strings.TrimSpace(input.RequirementsPath)
	if input.Entrypoint == "" {
		input.Entrypoint = "runtime.py"
	}
	if input.RequirementsPath == "" {
		input.RequirementsPath = "requirements.txt"
	}
	if input.RunnerID == "" || input.RuntimeName == "" || input.ProjectDir == "" {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: runner_id, runtime_name, and project_dir are required")
	}
	task, err := scanRuntimeInitTask(s.pool.QueryRow(ctx, `
		INSERT INTO runtime_init_tasks
			(task_id, runner_id, runtime_name, project_dir, entrypoint, requirements_path, create_venv, recreate_venv, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'queued')
		RETURNING `+runtimeInitColumns,
		"runtimeinit_"+id.New(), input.RunnerID, input.RuntimeName, input.ProjectDir,
		input.Entrypoint, input.RequirementsPath, input.CreateVenv, input.RecreateVenv,
	))
	if err != nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: create runtime init task: %w", err)
	}
	return task, nil
}

// ClaimRuntimeInitTasks leases queued tasks to one runner. Running tasks whose
// runner vanished are returned to the queue after ten minutes.
func (s *Store) ClaimRuntimeInitTasks(ctx context.Context, runnerID string, limit int) ([]RuntimeInitTask, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	if runnerID == "" {
		return nil, fmt.Errorf("runnerstore: runner_id is required")
	}
	if limit <= 0 || limit > 2 {
		limit = 1
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: begin runtime init claim: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `
		UPDATE runtime_init_tasks
		SET status = 'queued', claimed_at = NULL, updated_at = now()
		WHERE status = 'running' AND claimed_at < now() - $1::interval
	`, fmt.Sprintf("%d milliseconds", runtimeInitClaimTimeout.Milliseconds())); err != nil {
		return nil, fmt.Errorf("runnerstore: reclaim stale runtime init tasks: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT task_id
		FROM runtime_init_tasks
		WHERE status = 'queued' AND runner_id = $1
		ORDER BY created_at
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, runnerID, limit)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: select runtime init tasks: %w", err)
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			rows.Close()
			return nil, fmt.Errorf("runnerstore: scan runtime init id: %w", err)
		}
		ids = append(ids, taskID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate runtime init ids: %w", err)
	}
	if len(ids) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("runnerstore: commit empty runtime init claim: %w", err)
		}
		return []RuntimeInitTask{}, nil
	}
	claimedRows, err := tx.Query(ctx, `
		UPDATE runtime_init_tasks
		SET status = 'running', claimed_at = now(), updated_at = now()
		WHERE task_id = ANY($1)
		RETURNING `+runtimeInitColumns,
		ids,
	)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: claim runtime init tasks: %w", err)
	}
	tasks, err := scanRuntimeInitTasks(claimedRows)
	claimedRows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("runnerstore: commit runtime init claim: %w", err)
	}
	return tasks, nil
}

// GetRuntimeInitTask returns one task for the admin poll.
func (s *Store) GetRuntimeInitTask(ctx context.Context, taskID string) (RuntimeInitTask, error) {
	if s == nil || s.pool == nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	task, err := scanRuntimeInitTask(s.pool.QueryRow(ctx, `
		SELECT `+runtimeInitColumns+` FROM runtime_init_tasks WHERE task_id = $1
	`, strings.TrimSpace(taskID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeInitTask{}, ErrRuntimeInitTaskNotFound
	}
	if err != nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: get runtime init task: %w", err)
	}
	return task, nil
}

// CompleteRuntimeInitTask stores the host-side result.
func (s *Store) CompleteRuntimeInitTask(ctx context.Context, runnerID, taskID string, result RuntimeInitResult) (RuntimeInitTask, error) {
	if s == nil || s.pool == nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	taskID = strings.TrimSpace(taskID)
	if runnerID == "" || taskID == "" {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: runner_id and task_id are required")
	}
	result.EntrypointPath = strings.TrimSpace(result.EntrypointPath)
	result.VenvPath = strings.TrimSpace(result.VenvPath)
	result.PythonPath = strings.TrimSpace(result.PythonPath)
	result.Output = strings.TrimSpace(result.Output)
	result.Error = strings.TrimSpace(result.Error)
	if len(result.Output) > maxRuntimeInitOutput {
		result.Output = result.Output[:maxRuntimeInitOutput]
	}
	if len(result.Error) > maxRuntimeInitError {
		result.Error = result.Error[:maxRuntimeInitError]
	}
	status := RuntimeInitCompleted
	if result.Error != "" {
		status = RuntimeInitFailed
	}
	task, err := scanRuntimeInitTask(s.pool.QueryRow(ctx, `
		UPDATE runtime_init_tasks SET
			status = $3,
			entrypoint_path = $4,
			venv_path = $5,
			python_path = $6,
			output = $7,
			error = $8,
			completed_at = now(),
			updated_at = now()
		WHERE task_id = $1 AND runner_id = $2 AND status = 'running'
		RETURNING `+runtimeInitColumns,
		taskID, runnerID, status, result.EntrypointPath, result.VenvPath,
		result.PythonPath, result.Output, result.Error,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeInitTask{}, ErrRuntimeInitTaskNotFound
	}
	if err != nil {
		return RuntimeInitTask{}, fmt.Errorf("runnerstore: complete runtime init task: %w", err)
	}
	return task, nil
}

func scanRuntimeInitTask(row pgx.Row) (RuntimeInitTask, error) {
	var task RuntimeInitTask
	if err := row.Scan(
		&task.TaskID, &task.RunnerID, &task.RuntimeName, &task.ProjectDir,
		&task.Entrypoint, &task.RequirementsPath, &task.CreateVenv, &task.RecreateVenv, &task.Status,
		&task.EntrypointPath, &task.VenvPath, &task.PythonPath, &task.Output, &task.Error,
		&task.CreatedAt, &task.ClaimedAt, &task.CompletedAt, &task.UpdatedAt,
	); err != nil {
		return RuntimeInitTask{}, err
	}
	return task, nil
}

func scanRuntimeInitTasks(rows pgx.Rows) ([]RuntimeInitTask, error) {
	tasks := make([]RuntimeInitTask, 0)
	for rows.Next() {
		task, err := scanRuntimeInitTask(rows)
		if err != nil {
			return nil, fmt.Errorf("runnerstore: scan runtime init task: %w", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate runtime init tasks: %w", err)
	}
	return tasks, nil
}
