// Levier — host runner and managed-process storage.
//
// The control plane stores only runner-reported spec hashes and desired state;
// it never receives or persists the command line or environment of a managed
// process. The approved command stays on the host in runner.yaml.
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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/id"
)

const (
	StatusOnline  = "online"
	StatusOffline = "offline"

	StateUnknown  = "unknown"
	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "running"
	StateStopping = "stopping"
	StateExited   = "exited"
	StateFailed   = "failed"
	StateBlocked  = "blocked"

	DesiredRunning = "running"
	DesiredStopped = "stopped"
)

var (
	// ErrRunnerNotFound reports an unknown runner id.
	ErrRunnerNotFound = errors.New("runnerstore: runner not found")
	// ErrProcessNotFound reports an unknown managed process.
	ErrProcessNotFound = errors.New("runnerstore: managed process not found")
	// ErrInvalidRegistration reports malformed runner input.
	ErrInvalidRegistration = errors.New("runnerstore: invalid registration")
)

// Runner is one host agent registration.
type Runner struct {
	RunnerID         string            `json:"runner_id"`
	Status           string            `json:"status"`
	Version          string            `json:"version"`
	Hostname         string            `json:"hostname"`
	Capabilities     map[string]string `json:"capabilities,omitempty"`
	RegisteredAt     time.Time         `json:"registered_at"`
	LastSeenAt       time.Time         `json:"last_seen_at"`
	LeaseExpiresAt   time.Time         `json:"lease_expires_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	Online           bool              `json:"online"`
	ProcessCount     int               `json:"process_count"`
	RunningProcesses int               `json:"running_processes"`
}

// Spec is the secret-free description a runner reports at registration.
type Spec struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	RuntimeName string `json:"runtime_name,omitempty"`
	AppID       string `json:"app_id,omitempty"`
	AppName     string `json:"app_name,omitempty"`
	SpecHash    string `json:"spec_hash"`
}

// Registration is the POST /runner/register body.
type Registration struct {
	RunnerID     string            `json:"runner_id"`
	Version      string            `json:"version"`
	Hostname     string            `json:"hostname"`
	Capabilities map[string]string `json:"capabilities,omitempty"`
	Specs        []Spec            `json:"specs"`
}

// ProcessStatus is the state one runner reports for a managed process.
type ProcessStatus struct {
	Name        string     `json:"name"`
	AppID       string     `json:"app_id,omitempty"`
	AppName     string     `json:"app_name,omitempty"`
	ActualState string     `json:"actual_state"`
	PID         int        `json:"pid"`
	ExitCode    *int       `json:"exit_code,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	StoppedAt   *time.Time `json:"stopped_at,omitempty"`
}

// Heartbeat is the POST /runner/{id}/heartbeat body.
type Heartbeat struct {
	RunnerID    string          `json:"runner_id"`
	Version     string          `json:"version"`
	Processes   []ProcessStatus `json:"processes"`
	SandboxBusy bool            `json:"sandbox_busy,omitempty"`
}

// ManagedProcess is one approved host process and its desired/actual state.
type ManagedProcess struct {
	ProcessID          string     `json:"process_id"`
	RunnerID           string     `json:"runner_id"`
	Kind               string     `json:"kind"`
	Name               string     `json:"name"`
	RuntimeName        string     `json:"runtime_name,omitempty"`
	AppID              string     `json:"app_id,omitempty"`
	AppName            string     `json:"app_name,omitempty"`
	SpecHash           string     `json:"spec_hash"`
	DesiredState       string     `json:"desired_state"`
	ActualState        string     `json:"actual_state"`
	PID                int        `json:"pid"`
	ExitCode           *int       `json:"exit_code,omitempty"`
	LastError          string     `json:"last_error,omitempty"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	StoppedAt          *time.Time `json:"stopped_at,omitempty"`
	RestartRequestedAt *time.Time `json:"restart_requested_at,omitempty"`
	RestartRevisionID  string     `json:"restart_revision_id,omitempty"`
	RestartSourceHash  string     `json:"restart_source_hash,omitempty"`
	DesiredUpdatedAt   time.Time  `json:"desired_updated_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ProcessFilter narrows a managed-process list.
type ProcessFilter struct {
	RunnerID    string
	Kind        string
	RuntimeName string
}

// LogInput is one stdout/stderr line sent by a runner.
type LogInput struct {
	Name      string    `json:"name"`
	Stream    string    `json:"stream"`
	Line      string    `json:"line"`
	Truncated bool      `json:"truncated,omitempty"`
	TS        time.Time `json:"ts,omitempty"`
}

// LogEntry is one stored stdout/stderr line.
type LogEntry struct {
	Seq       int64     `json:"seq"`
	RunnerID  string    `json:"runner_id"`
	Name      string    `json:"name"`
	Stream    string    `json:"stream"`
	Line      string    `json:"line"`
	Truncated bool      `json:"truncated,omitempty"`
	TS        time.Time `json:"ts"`
}

// LogFilter narrows a managed-process log query.
type LogFilter struct {
	RunnerID string
	Name     string
	AfterSeq int64
	Limit    int
}

// Store is the PostgreSQL-backed runner registry and managed-process store.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a runner store.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const runnerColumns = `
	runner_id, status, version, hostname, capabilities_json,
	registered_at, last_seen_at, lease_expires_at, updated_at`

const managedProcessColumns = `
	process_id, runner_id, kind, name, runtime_name, app_id, app_name, spec_hash,
	desired_state, actual_state, pid, exit_code, last_error,
	started_at, stopped_at, restart_requested_at, restart_revision_id,
	restart_source_hash, desired_updated_at, updated_at`

// Register creates or takes over a runner registration and upserts its specs.
func (s *Store) Register(ctx context.Context, registration Registration, ttl time.Duration) (Runner, []ManagedProcess, error) {
	if s == nil || s.pool == nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	registration.RunnerID = strings.TrimSpace(registration.RunnerID)
	if registration.RunnerID == "" {
		return Runner{}, nil, fmt.Errorf("%w: runner_id is required", ErrInvalidRegistration)
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	leaseInterval := fmt.Sprintf("%d milliseconds", ttl.Milliseconds())
	seen := make(map[string]struct{}, len(registration.Specs))
	names := make([]string, 0, len(registration.Specs))
	for _, spec := range registration.Specs {
		name := strings.TrimSpace(spec.Name)
		if name == "" || (spec.Kind != "app" && spec.Kind != "runtime" && spec.Kind != "process") {
			return Runner{}, nil, fmt.Errorf("%w: spec name and kind app|runtime|process are required", ErrInvalidRegistration)
		}
		if _, exists := seen[name]; exists {
			return Runner{}, nil, fmt.Errorf("%w: duplicate spec %q", ErrInvalidRegistration, name)
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	capabilities, err := marshalMap(registration.Capabilities)
	if err != nil {
		return Runner{}, nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: begin register: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	runner, err := scanRunner(tx.QueryRow(ctx, `
		INSERT INTO runners (
			runner_id, status, version, hostname, capabilities_json,
			registered_at, last_seen_at, lease_expires_at, updated_at
		) VALUES ($1, 'online', $2, $3, $4, now(), now(), now() + $5::interval, now())
		ON CONFLICT (runner_id) DO UPDATE SET
			status = 'online',
			version = EXCLUDED.version,
			hostname = EXCLUDED.hostname,
			capabilities_json = EXCLUDED.capabilities_json,
			last_seen_at = now(),
			lease_expires_at = EXCLUDED.lease_expires_at,
			updated_at = now()
		RETURNING `+runnerColumns,
		registration.RunnerID, registration.Version, registration.Hostname, capabilities, leaseInterval,
	))
	if err != nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: register runner: %w", err)
	}

	for _, spec := range registration.Specs {
		_, err := tx.Exec(ctx, `
			INSERT INTO managed_processes (
				process_id, runner_id, kind, name, runtime_name, app_id, app_name, spec_hash,
				desired_state, actual_state, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'stopped', 'unknown', now())
			ON CONFLICT (runner_id, name) DO UPDATE SET
				kind = EXCLUDED.kind,
				runtime_name = EXCLUDED.runtime_name,
				app_id = EXCLUDED.app_id,
				app_name = EXCLUDED.app_name,
				spec_hash = EXCLUDED.spec_hash,
				updated_at = now()
		`, "proc_"+id.New(), registration.RunnerID,
			spec.Kind, strings.TrimSpace(spec.Name), strings.TrimSpace(spec.RuntimeName),
			strings.TrimSpace(spec.AppID), strings.TrimSpace(spec.AppName), spec.SpecHash)
		if err != nil {
			return Runner{}, nil, fmt.Errorf("runnerstore: upsert process: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM managed_processes
		WHERE runner_id = $1 AND NOT (name = ANY($2))
	`, registration.RunnerID, names); err != nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: prune processes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: commit register: %w", err)
	}
	runner, err = s.GetRunner(ctx, registration.RunnerID)
	if err != nil {
		return Runner{}, nil, err
	}
	processes, err := s.ListProcesses(ctx, ProcessFilter{RunnerID: registration.RunnerID})
	return runner, processes, err
}

// Heartbeat renews a runner lease and applies reported process state.
func (s *Store) Heartbeat(ctx context.Context, heartbeat Heartbeat, ttl time.Duration) (Runner, []ManagedProcess, error) {
	if s == nil || s.pool == nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	leaseInterval := fmt.Sprintf("%d milliseconds", ttl.Milliseconds())
	runner, err := scanRunner(s.pool.QueryRow(ctx, `
		UPDATE runners SET
			status = 'online',
			version = CASE WHEN $2 <> '' THEN $2 ELSE version END,
			last_seen_at = now(),
			lease_expires_at = now() + $3::interval,
			updated_at = now()
		WHERE runner_id = $1
		RETURNING `+runnerColumns,
		heartbeat.RunnerID, heartbeat.Version, leaseInterval,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return Runner{}, nil, ErrRunnerNotFound
	}
	if err != nil {
		return Runner{}, nil, fmt.Errorf("runnerstore: heartbeat runner: %w", err)
	}
	for _, status := range heartbeat.Processes {
		if !validActualState(status.ActualState) {
			continue
		}
		_, err := s.pool.Exec(ctx, `
			UPDATE managed_processes SET
				app_id = CASE WHEN $9 <> '' THEN $9 ELSE app_id END,
				app_name = CASE WHEN $10 <> '' THEN $10 ELSE app_name END,
				actual_state = $3,
				pid = $4,
				exit_code = CASE WHEN $3 IN ('starting', 'running') THEN NULL::bigint ELSE $5::bigint END,
				last_error = CASE WHEN $3 IN ('starting', 'running') THEN ''::text ELSE $6::text END,
				started_at = CASE
					WHEN $3 = 'running' AND $7::timestamptz IS NOT NULL THEN $7::timestamptz
					WHEN $3 = 'starting' THEN NULL::timestamptz
					ELSE COALESCE($7::timestamptz, started_at)
				END,
				stopped_at = CASE
					WHEN $3 IN ('starting', 'running', 'stopping') THEN NULL::timestamptz
					ELSE COALESCE($8::timestamptz, stopped_at)
				END,
				updated_at = now()
			WHERE runner_id = $1 AND name = $2
		`, heartbeat.RunnerID, status.Name, status.ActualState, status.PID,
			status.ExitCode, status.LastError, status.StartedAt, status.StoppedAt,
			strings.TrimSpace(status.AppID), strings.TrimSpace(status.AppName))
		if err != nil {
			return Runner{}, nil, fmt.Errorf("runnerstore: update process status: %w", err)
		}
	}
	runner, err = s.GetRunner(ctx, heartbeat.RunnerID)
	if err != nil {
		return Runner{}, nil, err
	}
	processes, err := s.ListProcesses(ctx, ProcessFilter{RunnerID: heartbeat.RunnerID})
	return runner, processes, err
}

// GetRunner returns one runner.
func (s *Store) GetRunner(ctx context.Context, runnerID string) (Runner, error) {
	if s == nil || s.pool == nil {
		return Runner{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	runner, err := scanRunner(s.pool.QueryRow(ctx,
		"SELECT "+runnerColumns+" FROM runners WHERE runner_id = $1", runnerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Runner{}, ErrRunnerNotFound
	}
	if err != nil {
		return Runner{}, fmt.Errorf("runnerstore: get runner: %w", err)
	}
	runner.Online = runner.LeaseExpiresAt.After(time.Now().UTC()) && runner.Status == StatusOnline
	if !runner.Online {
		runner.Status = StatusOffline
	}
	return runner, nil
}

// ListRunners returns registered runners, computing online status from leases.
func (s *Store) ListRunners(ctx context.Context) ([]Runner, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+runnerColumns+`,
			(SELECT count(*) FROM managed_processes p WHERE p.runner_id = r.runner_id),
			(SELECT count(*) FROM managed_processes p
			  WHERE p.runner_id = r.runner_id AND p.actual_state = 'running')
		FROM runners r
		ORDER BY runner_id
	`)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: list runners: %w", err)
	}
	defer rows.Close()
	now := time.Now().UTC()
	runners := make([]Runner, 0)
	for rows.Next() {
		runner, err := scanRunnerCounts(rows)
		if err != nil {
			return nil, err
		}
		runner.Online = runner.LeaseExpiresAt.After(now) && runner.Status == StatusOnline
		if !runner.Online {
			runner.Status = StatusOffline
		}
		runners = append(runners, runner)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate runners: %w", err)
	}
	return runners, nil
}

// ListProcesses returns managed processes matching the filter.
func (s *Store) ListProcesses(ctx context.Context, filter ProcessFilter) ([]ManagedProcess, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+managedProcessColumns+`
		FROM managed_processes
		WHERE ($1 = '' OR runner_id = $1)
		  AND ($2 = '' OR kind = $2)
		  AND ($3 = '' OR runtime_name = $3)
		ORDER BY runner_id, name
	`, strings.TrimSpace(filter.RunnerID), strings.TrimSpace(filter.Kind),
		strings.TrimSpace(filter.RuntimeName))
	if err != nil {
		return nil, fmt.Errorf("runnerstore: list processes: %w", err)
	}
	defer rows.Close()
	return scanProcesses(rows)
}

// GetProcess returns one managed process.
func (s *Store) GetProcess(ctx context.Context, runnerID, name string) (ManagedProcess, error) {
	if s == nil || s.pool == nil {
		return ManagedProcess{}, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	process, err := scanProcess(s.pool.QueryRow(ctx, `
		SELECT `+managedProcessColumns+`
		FROM managed_processes
		WHERE runner_id = $1 AND name = $2
	`, runnerID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return ManagedProcess{}, ErrProcessNotFound
	}
	if err != nil {
		return ManagedProcess{}, fmt.Errorf("runnerstore: get process: %w", err)
	}
	return process, nil
}

// SetDesiredState changes one process's desired state.
func (s *Store) SetDesiredState(ctx context.Context, runnerID, name, desired string) (ManagedProcess, error) {
	if desired != DesiredRunning && desired != DesiredStopped {
		return ManagedProcess{}, fmt.Errorf("%w: desired_state must be running or stopped", ErrInvalidRegistration)
	}
	process, err := scanProcess(s.pool.QueryRow(ctx, `
		UPDATE managed_processes SET desired_state = $3, desired_updated_at = now(), updated_at = now()
		WHERE runner_id = $1 AND name = $2
		RETURNING `+managedProcessColumns+`
	`, runnerID, name, desired))
	if errors.Is(err, pgx.ErrNoRows) {
		return ManagedProcess{}, ErrProcessNotFound
	}
	if err != nil {
		return ManagedProcess{}, fmt.Errorf("runnerstore: set desired state: %w", err)
	}
	return process, nil
}

// SetRestartRequest asks the runner to restart one process on a specific
// locally approved revision. The timestamp is the idempotency key.
func (s *Store) SetRestartRequest(ctx context.Context, runnerID, name, revisionID, sourceHash string) (ManagedProcess, error) {
	runnerID = strings.TrimSpace(runnerID)
	name = strings.TrimSpace(name)
	revisionID = strings.TrimSpace(revisionID)
	sourceHash = strings.TrimSpace(sourceHash)
	if runnerID == "" || name == "" || revisionID == "" || sourceHash == "" {
		return ManagedProcess{}, fmt.Errorf("%w: runner_id, name, revision_id, and source_hash are required", ErrInvalidRegistration)
	}
	process, err := scanProcess(s.pool.QueryRow(ctx, `
		UPDATE managed_processes SET
			desired_state = 'running',
			restart_requested_at = now(),
			restart_revision_id = $3,
			restart_source_hash = $4,
			desired_updated_at = now(),
			updated_at = now()
		WHERE runner_id = $1 AND name = $2
		RETURNING `+managedProcessColumns+`
	`, runnerID, name, revisionID, sourceHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return ManagedProcess{}, ErrProcessNotFound
	}
	if err != nil {
		return ManagedProcess{}, fmt.Errorf("runnerstore: request restart: %w", err)
	}
	return process, nil
}

// AppendLogs stores a bounded batch of process output.
func (s *Store) AppendLogs(ctx context.Context, runnerID string, entries []LogInput) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("runnerstore: postgres pool is nil")
	}
	if len(entries) == 0 {
		return nil
	}
	if len(entries) > 500 {
		entries = entries[:500]
	}
	processIDs := make(map[string]string)
	rows, err := s.pool.Query(ctx, `
		SELECT name, process_id FROM managed_processes WHERE runner_id = $1
	`, runnerID)
	if err != nil {
		return fmt.Errorf("runnerstore: load process ids: %w", err)
	}
	for rows.Next() {
		var name, processID string
		if err := rows.Scan(&name, &processID); err != nil {
			rows.Close()
			return fmt.Errorf("runnerstore: scan process id: %w", err)
		}
		processIDs[name] = processID
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("runnerstore: iterate process ids: %w", err)
	}

	inserted := make(map[string]struct{})
	for _, entry := range entries {
		processID := processIDs[entry.Name]
		if processID == "" {
			continue
		}
		stream := entry.Stream
		if stream != "stdout" && stream != "stderr" {
			stream = "stdout"
		}
		line := truncateLine(entry.Line)
		truncated := entry.Truncated || line != entry.Line
		ts := entry.TS
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO managed_process_logs
				(process_id, runner_id, stream, line, truncated, ts)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, processID, runnerID, stream, line, truncated, ts); err != nil {
			return fmt.Errorf("runnerstore: append process log: %w", err)
		}
		inserted[processID] = struct{}{}
	}
	for processID := range inserted {
		if _, err := s.pool.Exec(ctx, `
			DELETE FROM managed_process_logs
			WHERE process_id = $1
			  AND log_id NOT IN (
				SELECT log_id FROM managed_process_logs
				WHERE process_id = $1
				ORDER BY log_id DESC
				LIMIT 2000
			  )
		`, processID); err != nil {
			return fmt.Errorf("runnerstore: prune process logs: %w", err)
		}
	}
	return nil
}

// ListLogs returns recent process output in chronological order.
func (s *Store) ListLogs(ctx context.Context, filter LogFilter) ([]LogEntry, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("runnerstore: postgres pool is nil")
	}
	if filter.Limit <= 0 || filter.Limit > 2000 {
		filter.Limit = 500
	}
	rows, err := s.pool.Query(ctx, `
		SELECT seq, runner_id, name, stream, line, truncated, ts
		FROM (
			SELECT l.log_id AS seq, l.runner_id, p.name, l.stream, l.line, l.truncated, l.ts
			FROM managed_process_logs l
			JOIN managed_processes p ON p.process_id = l.process_id
			WHERE l.runner_id = $1 AND p.name = $2 AND l.log_id > $3
			ORDER BY l.log_id DESC
			LIMIT $4
		) recent
		ORDER BY seq
	`, filter.RunnerID, filter.Name, filter.AfterSeq, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: list process logs: %w", err)
	}
	defer rows.Close()
	logs := make([]LogEntry, 0)
	for rows.Next() {
		var entry LogEntry
		if err := rows.Scan(&entry.Seq, &entry.RunnerID, &entry.Name,
			&entry.Stream, &entry.Line, &entry.Truncated, &entry.TS); err != nil {
			return nil, fmt.Errorf("runnerstore: scan process log: %w", err)
		}
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate process logs: %w", err)
	}
	return logs, nil
}

func scanRunner(row pgx.Row) (Runner, error) {
	var runner Runner
	var capabilities []byte
	err := row.Scan(&runner.RunnerID, &runner.Status, &runner.Version, &runner.Hostname,
		&capabilities, &runner.RegisteredAt, &runner.LastSeenAt,
		&runner.LeaseExpiresAt, &runner.UpdatedAt)
	if err != nil {
		return Runner{}, err
	}
	runner.Capabilities = decodeMap(capabilities)
	return runner, nil
}

func scanRunnerCounts(row pgx.Row) (Runner, error) {
	var runner Runner
	var capabilities []byte
	err := row.Scan(&runner.RunnerID, &runner.Status, &runner.Version, &runner.Hostname,
		&capabilities, &runner.RegisteredAt, &runner.LastSeenAt,
		&runner.LeaseExpiresAt, &runner.UpdatedAt, &runner.ProcessCount, &runner.RunningProcesses)
	if err != nil {
		return Runner{}, err
	}
	runner.Capabilities = decodeMap(capabilities)
	return runner, nil
}

func scanProcess(row pgx.Row) (ManagedProcess, error) {
	var process ManagedProcess
	err := row.Scan(&process.ProcessID, &process.RunnerID, &process.Kind, &process.Name,
		&process.RuntimeName, &process.AppID, &process.AppName, &process.SpecHash,
		&process.DesiredState, &process.ActualState,
		&process.PID, &process.ExitCode, &process.LastError,
		&process.StartedAt, &process.StoppedAt,
		&process.RestartRequestedAt, &process.RestartRevisionID,
		&process.RestartSourceHash, &process.DesiredUpdatedAt, &process.UpdatedAt)
	if err != nil {
		return ManagedProcess{}, err
	}
	return process, nil
}

func scanProcesses(rows pgx.Rows) ([]ManagedProcess, error) {
	processes := make([]ManagedProcess, 0)
	for rows.Next() {
		process, err := scanProcess(rows)
		if err != nil {
			return nil, fmt.Errorf("runnerstore: scan process: %w", err)
		}
		processes = append(processes, process)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runnerstore: iterate processes: %w", err)
	}
	return processes, nil
}

func validActualState(state string) bool {
	switch state {
	case StateUnknown, StateStopped, StateStarting, StateRunning, StateStopping, StateExited, StateFailed, StateBlocked:
		return true
	default:
		return false
	}
}

func marshalMap(values map[string]string) ([]byte, error) {
	if values == nil {
		return []byte("{}"), nil
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("runnerstore: encode capabilities: %w", err)
	}
	return encoded, nil
}

func decodeMap(data []byte) map[string]string {
	if len(data) == 0 {
		return nil
	}
	var values map[string]string
	if err := json.Unmarshal(data, &values); err != nil {
		return nil
	}
	return values
}

func truncateLine(line string) string {
	const maxLineBytes = 16 << 10
	if len(line) <= maxLineBytes {
		return line
	}
	return strings.ToValidUTF8(line[:maxLineBytes], "") + " [truncated]"
}
