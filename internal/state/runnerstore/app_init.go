// Levier — host-side App project initialization tasks.
//
// The runner claims a task, requests a one-time App key from the control plane,
// and writes only .levier.json plus project credentials. App source code and
// Python environments remain the operator's responsibility.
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
	AppInitQueued    = "queued"
	AppInitRunning   = "running"
	AppInitCompleted = "completed"
	AppInitFailed    = "failed"

	appInitClaimTimeout = 10 * time.Minute
	maxAppInitError     = 4 << 10
)

// ErrAppInitTaskNotFound reports an unknown App init task.
var ErrAppInitTaskNotFound = errors.New("runnerstore: app init task not found")

// ErrAppInitTaskNotReady reports a task that is not claimable or not owned by
// the runner performing the request.
var ErrAppInitTaskNotReady = errors.New("runnerstore: app init task is not ready")

// AppInitTask is one host-side project initialization request.
type AppInitTask struct {
	TaskID            string     `json:"task_id"`
	RunnerID          string     `json:"runner_id"`
	AppName           string     `json:"app_name"`
	ProjectDir        string     `json:"project_dir"`
	RuntimeName       string     `json:"runtime_name,omitempty"`
	MCPRefs           string     `json:"mcp_refs,omitempty"`
	Status            string     `json:"status"`
	AppID             string     `json:"app_id,omitempty"`
	CredentialsPath   string     `json:"credentials_path,omitempty"`
	ProjectConfigPath string     `json:"project_config_path,omitempty"`
	Error             string     `json:"error,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	ClaimedAt         *time.Time `json:"claimed_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// AppInitTaskInput is the admin-side creation payload.
type AppInitTaskInput struct {
	RunnerID    string
	AppName     string
	ProjectDir  string
	RuntimeName string
	MCPRefs     string
}

// AppInitResult is the runner-side completion payload.
type AppInitResult struct {
	CredentialsPath   string `json:"credentials_path,omitempty"`
	ProjectConfigPath string `json:"project_config_path,omitempty"`
	Error             string `json:"error,omitempty"`
}

const appInitColumns = `
	task_id, runner_id, app_name, project_dir, runtime_name, mcp_refs,
	status, app_id, credentials_path, project_config_path, error,
	created_at, claimed_at, completed_at, updated_at`

// CreateAppInitTask queues one host-side project init request.
func (s *Store) CreateAppInitTask(ctx context.Context, input AppInitTaskInput) (AppInitTask, error) {
	if s == nil || s.pool == nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	input.RunnerID = strings.TrimSpace(input.RunnerID)
	input.AppName = strings.TrimSpace(input.AppName)
	input.ProjectDir = strings.TrimSpace(input.ProjectDir)
	input.RuntimeName = strings.TrimSpace(input.RuntimeName)
	input.MCPRefs = strings.TrimSpace(input.MCPRefs)
	if input.RunnerID == "" || input.AppName == "" || input.ProjectDir == "" {
		return AppInitTask{}, fmt.Errorf("runnerstore: runner_id, app_name, and project_dir are required")
	}
	task, err := scanAppInitTask(s.pool.QueryRow(ctx, `
		INSERT INTO app_init_tasks
			(task_id, runner_id, app_name, project_dir, runtime_name, mcp_refs, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'queued')
		RETURNING `+appInitColumns,
		"appinit_"+id.New(), input.RunnerID, input.AppName, input.ProjectDir,
		input.RuntimeName, input.MCPRefs,
	))
	if err != nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: create app init task: %w", err)
	}
	return task, nil
}

// ClaimAppInitTasks leases queued tasks to one runner. Running tasks whose
// runner vanished are returned to the queue after ten minutes.
func (s *Store) ClaimAppInitTasks(ctx context.Context, runnerID string, limit int) ([]AppInitTask, error) {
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
		return nil, fmt.Errorf("runnerstore: begin app init claim: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `
		UPDATE app_init_tasks
		SET status = 'queued', claimed_at = NULL, updated_at = now()
		WHERE status = 'running' AND claimed_at < now() - $1::interval
	`, fmt.Sprintf("%d milliseconds", appInitClaimTimeout.Milliseconds())); err != nil {
		return nil, fmt.Errorf("runnerstore: reclaim stale app init tasks: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT task_id
		FROM app_init_tasks
		WHERE status = 'queued' AND runner_id = $1
		ORDER BY created_at
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, runnerID, limit)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: select app init tasks: %w", err)
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			rows.Close()
			return nil, fmt.Errorf("runnerstore: scan app init id: %w", err)
		}
		ids = append(ids, taskID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate app init ids: %w", err)
	}
	if len(ids) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("runnerstore: commit empty app init claim: %w", err)
		}
		return []AppInitTask{}, nil
	}
	claimedRows, err := tx.Query(ctx, `
		UPDATE app_init_tasks
		SET status = 'running', claimed_at = now(), updated_at = now()
		WHERE task_id = ANY($1)
		RETURNING `+appInitColumns,
		ids,
	)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: claim app init tasks: %w", err)
	}
	tasks, err := scanAppInitTasks(claimedRows)
	claimedRows.Close()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("runnerstore: commit app init claim: %w", err)
	}
	return tasks, nil
}

// GetAppInitTask returns one task for the admin poll or runner preparation.
func (s *Store) GetAppInitTask(ctx context.Context, taskID string) (AppInitTask, error) {
	if s == nil || s.pool == nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	task, err := scanAppInitTask(s.pool.QueryRow(ctx, `
		SELECT `+appInitColumns+` FROM app_init_tasks WHERE task_id = $1
	`, strings.TrimSpace(taskID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppInitTask{}, ErrAppInitTaskNotFound
	}
	if err != nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: get app init task: %w", err)
	}
	return task, nil
}

// SetAppInitIdentity records the App identity created for a claimed task. The
// API key itself is returned to the runner once and never stored in this table.
func (s *Store) SetAppInitIdentity(ctx context.Context, runnerID, taskID, appID string) (AppInitTask, error) {
	if s == nil || s.pool == nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	taskID = strings.TrimSpace(taskID)
	appID = strings.TrimSpace(appID)
	if runnerID == "" || taskID == "" || appID == "" {
		return AppInitTask{}, fmt.Errorf("runnerstore: runner_id, task_id, and app_id are required")
	}
	task, err := scanAppInitTask(s.pool.QueryRow(ctx, `
		UPDATE app_init_tasks
		SET app_id = $3, updated_at = now()
		WHERE task_id = $1 AND runner_id = $2 AND status = 'running' AND app_id = ''
		RETURNING `+appInitColumns,
		taskID, runnerID, appID,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppInitTask{}, ErrAppInitTaskNotReady
	}
	if err != nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: set app init identity: %w", err)
	}
	return task, nil
}

// CompleteAppInitTask stores the host-side result.
func (s *Store) CompleteAppInitTask(ctx context.Context, runnerID, taskID string, result AppInitResult) (AppInitTask, error) {
	if s == nil || s.pool == nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runnerID = strings.TrimSpace(runnerID)
	taskID = strings.TrimSpace(taskID)
	if runnerID == "" || taskID == "" {
		return AppInitTask{}, fmt.Errorf("runnerstore: runner_id and task_id are required")
	}
	result.CredentialsPath = strings.TrimSpace(result.CredentialsPath)
	result.ProjectConfigPath = strings.TrimSpace(result.ProjectConfigPath)
	result.Error = strings.TrimSpace(result.Error)
	if len(result.Error) > maxAppInitError {
		result.Error = result.Error[:maxAppInitError]
	}
	status := AppInitCompleted
	if result.Error != "" {
		status = AppInitFailed
	}
	task, err := scanAppInitTask(s.pool.QueryRow(ctx, `
		UPDATE app_init_tasks SET
			status = $3,
			credentials_path = $4,
			project_config_path = $5,
			error = $6,
			completed_at = now(),
			updated_at = now()
		WHERE task_id = $1 AND runner_id = $2 AND status = 'running'
		RETURNING `+appInitColumns,
		taskID, runnerID, status, result.CredentialsPath, result.ProjectConfigPath, result.Error,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppInitTask{}, ErrAppInitTaskNotFound
	}
	if err != nil {
		return AppInitTask{}, fmt.Errorf("runnerstore: complete app init task: %w", err)
	}
	return task, nil
}

func scanAppInitTask(row pgx.Row) (AppInitTask, error) {
	var task AppInitTask
	if err := row.Scan(
		&task.TaskID, &task.RunnerID, &task.AppName, &task.ProjectDir,
		&task.RuntimeName, &task.MCPRefs, &task.Status, &task.AppID,
		&task.CredentialsPath, &task.ProjectConfigPath, &task.Error,
		&task.CreatedAt, &task.ClaimedAt, &task.CompletedAt, &task.UpdatedAt,
	); err != nil {
		return AppInitTask{}, err
	}
	return task, nil
}

func scanAppInitTasks(rows pgx.Rows) ([]AppInitTask, error) {
	tasks := make([]AppInitTask, 0)
	for rows.Next() {
		task, err := scanAppInitTask(rows)
		if err != nil {
			return nil, fmt.Errorf("runnerstore: scan app init task: %w", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate app init tasks: %w", err)
	}
	return tasks, nil
}
