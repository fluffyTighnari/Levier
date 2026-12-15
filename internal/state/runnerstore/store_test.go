package runnerstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluffyTighnari/levier/internal/platform/db"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/testing/testutil"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testutil.EnvOrLegacy("LEVIER_TEST_POSTGRES", "MIDDLEWARE_TEST_POSTGRES") != "1" {
		t.Skip("LEVIER_TEST_POSTGRES is not set to 1")
	}
	dsn := testutil.EnvOrLegacy("LEVIER_TEST_DATABASE_URL", "MIDDLEWARE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEVIER_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	schema := strings.ToLower("mw_test_" + id.New())
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		pool.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		pool.Close()
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	return pool
}

func TestRunnerRegistrationHeartbeatAndLogs(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	runner, processes, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Version:  "1.0.0",
		Hostname: "localhost",
		Specs: []Spec{
			{Name: "counter", Kind: "app", AppID: "app_1", AppName: "counter-agent", SpecHash: "aaa"},
			{Name: "worker", Kind: "process", SpecHash: "ccc"},
			{Name: "echo", Kind: "runtime", RuntimeName: "echo1", SpecHash: "bbb"},
		},
	}, time.Minute)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if runner.RunnerID != "host-1" || !runner.Online {
		t.Fatalf("runner = %+v", runner)
	}
	if len(processes) != 3 {
		t.Fatalf("processes = %+v", processes)
	}
	if processes[1].RuntimeName != "echo1" {
		t.Fatalf("runtime_name = %q, want echo1", processes[1].RuntimeName)
	}
	if processes[0].AppID != "app_1" || processes[0].AppName != "counter-agent" {
		t.Fatalf("app binding = %+v", processes[0])
	}
	for _, process := range processes {
		if process.DesiredState != DesiredStopped || process.ActualState != StateUnknown {
			t.Fatalf("initial process = %+v", process)
		}
	}

	started, err := store.SetDesiredState(ctx, "host-1", "counter", DesiredRunning)
	if err != nil {
		t.Fatalf("SetDesiredState() error = %v", err)
	}
	if started.DesiredState != DesiredRunning {
		t.Fatalf("started = %+v", started)
	}
	desiredUpdatedAt := started.DesiredUpdatedAt

	now := time.Now().UTC()
	runner, processes, err = store.Heartbeat(ctx, Heartbeat{
		RunnerID: "host-1",
		Processes: []ProcessStatus{
			{Name: "counter", ActualState: StateRunning, PID: 4321, StartedAt: &now},
			{Name: "echo", ActualState: StateStopped},
		},
	}, time.Minute)
	if err != nil {
		t.Fatalf("Heartbeat() error = %v", err)
	}
	if len(processes) != 3 {
		t.Fatalf("processes = %+v", processes)
	}
	var counter ManagedProcess
	for _, process := range processes {
		if process.Name == "counter" {
			counter = process
		}
	}
	if counter.ActualState != StateRunning || counter.PID != 4321 || counter.DesiredState != DesiredRunning {
		t.Fatalf("counter = %+v", counter)
	}
	if !counter.DesiredUpdatedAt.Equal(desiredUpdatedAt) {
		t.Fatalf("heartbeat changed desired_updated_at: got %v want %v",
			counter.DesiredUpdatedAt, desiredUpdatedAt)
	}

	if err := store.AppendLogs(ctx, "host-1", []LogInput{
		{Name: "counter", Stream: "stdout", Line: "first"},
		{Name: "counter", Stream: "stderr", Line: "second"},
		{Name: "unknown", Stream: "stdout", Line: "ignored"},
	}); err != nil {
		t.Fatalf("AppendLogs() error = %v", err)
	}
	logs, err := store.ListLogs(ctx, LogFilter{RunnerID: "host-1", Name: "counter", Limit: 10})
	if err != nil {
		t.Fatalf("ListLogs() error = %v", err)
	}
	if len(logs) != 2 || logs[0].Line != "first" || logs[1].Line != "second" {
		t.Fatalf("logs = %+v", logs)
	}

	runners, err := store.ListRunners(ctx)
	if err != nil {
		t.Fatalf("ListRunners() error = %v", err)
	}
	if len(runners) != 1 || runners[0].ProcessCount != 3 || runners[0].RunningProcesses != 1 {
		t.Fatalf("runners = %+v", runners)
	}

	if _, err := store.SetDesiredState(ctx, "host-1", "missing", DesiredRunning); !errors.Is(err, ErrProcessNotFound) {
		t.Fatalf("missing process error = %v", err)
	}
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "counter", Kind: "app"}},
	}, time.Minute); err != nil {
		t.Fatalf("Register(replace) error = %v", err)
	}
	processes, err = store.ListProcesses(ctx, ProcessFilter{RunnerID: "host-1"})
	if err != nil {
		t.Fatalf("ListProcesses() error = %v", err)
	}
	if len(processes) != 1 || processes[0].Name != "counter" {
		t.Fatalf("pruned processes = %+v", processes)
	}
}

func TestHeartbeatAcceptsWindowsExitCode(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "counter", Kind: "app"}},
	}, time.Minute); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	exitCode := int(^uint32(0))
	if _, processes, err := store.Heartbeat(ctx, Heartbeat{
		RunnerID:  "host-1",
		Processes: []ProcessStatus{{Name: "counter", ActualState: StateFailed, ExitCode: &exitCode}},
	}, time.Minute); err != nil {
		t.Fatalf("Heartbeat() error = %v", err)
	} else if len(processes) != 1 || processes[0].ExitCode == nil || *processes[0].ExitCode != exitCode {
		t.Fatalf("processes = %+v", processes)
	}
}

func TestHeartbeatClearsStaleStopFieldsOnRestart(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "counter", Kind: "app"}},
	}, time.Minute); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	stoppedAt := time.Now().UTC().Add(-time.Minute)
	exitCode := 7
	if _, _, err := store.Heartbeat(ctx, Heartbeat{
		RunnerID: "host-1",
		Processes: []ProcessStatus{{
			Name: "counter", ActualState: StateFailed, ExitCode: &exitCode,
			LastError: "boom", StoppedAt: &stoppedAt,
		}},
	}, time.Minute); err != nil {
		t.Fatalf("failed heartbeat error = %v", err)
	}
	startedAt := time.Now().UTC()
	_, processes, err := store.Heartbeat(ctx, Heartbeat{
		RunnerID: "host-1",
		Processes: []ProcessStatus{{
			Name: "counter", ActualState: StateRunning, PID: 123, StartedAt: &startedAt,
		}},
	}, time.Minute)
	if err != nil {
		t.Fatalf("running heartbeat error = %v", err)
	}
	process := processes[0]
	if process.ExitCode != nil || process.LastError != "" || process.StoppedAt != nil {
		t.Fatalf("stale fields survived restart: %+v", process)
	}
	if process.StartedAt == nil || process.StartedAt.Sub(startedAt).Abs() > time.Millisecond {
		t.Fatalf("started_at = %v, want ~%v", process.StartedAt, startedAt)
	}
}

func TestSandboxTaskLifecycle(t *testing.T) {
	pool := testPool(t)
	store := New(pool)
	ctx := context.Background()
	hash := strings.Repeat("a", 64)
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime_revisions (revision_id, runtime_name, source_hash, source_path)
		VALUES ('rev_1', 'demo', $1, $2)
	`, hash, "revisions/"+hash); err != nil {
		t.Fatalf("insert revision: %v", err)
	}

	task, err := store.CreateSandboxTask(ctx, SandboxTaskInput{
		RuntimeName: "demo",
		RevisionID:  "rev_1",
		SourceHash:  hash,
		Request:     SandboxRequest{Mode: "static", TimeoutMS: 30000},
	})
	if err != nil {
		t.Fatalf("CreateSandboxTask() error = %v", err)
	}
	if task.Status != SandboxQueued || task.Request.Mode != "static" {
		t.Fatalf("created task = %+v", task)
	}

	claimed, err := store.ClaimSandboxTasks(ctx, "runner-1", 1)
	if err != nil {
		t.Fatalf("ClaimSandboxTasks() error = %v", err)
	}
	if len(claimed) != 1 || claimed[0].TaskID != task.TaskID || claimed[0].RunnerID != "runner-1" {
		t.Fatalf("claimed = %+v", claimed)
	}

	exitCode := 0
	completed, err := store.CompleteSandboxTask(ctx, "runner-1", task.TaskID, SandboxResult{
		Mode: "static", ExitCode: &exitCode, Logs: "ok", DurationMS: 12,
	})
	if err != nil {
		t.Fatalf("CompleteSandboxTask() error = %v", err)
	}
	if completed.Status != SandboxCompleted || completed.ExitCode == nil || *completed.ExitCode != 0 {
		t.Fatalf("completed = %+v", completed)
	}
	if completed.Logs != "ok" || completed.DurationMS != 12 {
		t.Fatalf("completed result = %+v", completed)
	}

	if _, err := store.CompleteSandboxTask(ctx, "runner-2", task.TaskID, SandboxResult{Mode: "static"}); !errors.Is(err, ErrSandboxTaskNotFound) {
		t.Fatalf("second completion error = %v", err)
	}

	failedTask, err := store.CreateSandboxTask(ctx, SandboxTaskInput{
		RuntimeName: "demo", RevisionID: "rev_1", SourceHash: hash,
		Request: SandboxRequest{Mode: "docker"},
	})
	if err != nil {
		t.Fatalf("create second task: %v", err)
	}
	if _, err := store.ClaimSandboxTasks(ctx, "runner-1", 1); err != nil {
		t.Fatalf("claim second task: %v", err)
	}
	failed, err := store.CompleteSandboxTask(ctx, "runner-1", failedTask.TaskID, SandboxResult{
		Mode: "docker", Error: "docker unavailable", DurationMS: 1,
	})
	if err != nil {
		t.Fatalf("complete failed task: %v", err)
	}
	if failed.Status != SandboxFailed || failed.LastError != "docker unavailable" {
		t.Fatalf("failed task = %+v", failed)
	}

	if _, err := store.GetSandboxTask(ctx, "missing"); !errors.Is(err, ErrSandboxTaskNotFound) {
		t.Fatalf("missing task error = %v", err)
	}
}

func TestSetRestartRequest(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	hash := strings.Repeat("a", 64)
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "echo", Kind: "runtime", RuntimeName: "echo1"}},
	}, time.Minute); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	process, err := store.SetRestartRequest(ctx, "host-1", "echo", "rev-1", hash)
	if err != nil {
		t.Fatalf("SetRestartRequest() error = %v", err)
	}
	if process.DesiredState != DesiredRunning || process.RestartRevisionID != "rev-1" ||
		process.RestartSourceHash != hash || process.RestartRequestedAt == nil {
		t.Fatalf("process = %+v", process)
	}
	if _, err := store.SetRestartRequest(ctx, "host-1", "missing", "rev-1", hash); !errors.Is(err, ErrProcessNotFound) {
		t.Fatalf("missing process error = %v", err)
	}
}

func TestRunnerOfflineAndValidation(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()
	if _, _, err := store.Register(ctx, Registration{RunnerID: ""}, time.Minute); !errors.Is(err, ErrInvalidRegistration) {
		t.Fatalf("empty runner error = %v", err)
	}
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "dup", Kind: "app"}, {Name: "dup", Kind: "runtime"}},
	}, time.Minute); !errors.Is(err, ErrInvalidRegistration) {
		t.Fatalf("duplicate spec error = %v", err)
	}
	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "bad", Kind: "container"}},
	}, time.Minute); !errors.Is(err, ErrInvalidRegistration) {
		t.Fatalf("bad kind error = %v", err)
	}

	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Specs:    []Spec{{Name: "echo", Kind: "runtime"}},
	}, 10*time.Millisecond); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	runners, err := store.ListRunners(ctx)
	if err != nil {
		t.Fatalf("ListRunners() error = %v", err)
	}
	if len(runners) != 1 || runners[0].Online || runners[0].Status != StatusOffline {
		t.Fatalf("offline runner = %+v", runners)
	}
	if _, _, err := store.Heartbeat(ctx, Heartbeat{RunnerID: "missing"}, time.Minute); !errors.Is(err, ErrRunnerNotFound) {
		t.Fatalf("missing heartbeat error = %v", err)
	}
}
