package runner

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeProcess struct {
	pid        int
	exit       chan error
	termMu     sync.Mutex
	terminated []bool
	code       *int
	waitOnce   sync.Once
	waitErr    error
}

func newFakeProcess(pid int) *fakeProcess {
	return &fakeProcess{pid: pid, exit: make(chan error, 1), code: intPtr(0)}
}

func (p *fakeProcess) PID() int { return p.pid }

func (p *fakeProcess) Wait() error {
	p.waitOnce.Do(func() {
		p.waitErr = <-p.exit
	})
	return p.waitErr
}

func (p *fakeProcess) Terminate(force bool) error {
	p.termMu.Lock()
	p.terminated = append(p.terminated, force)
	p.termMu.Unlock()
	select {
	case p.exit <- nil:
	default:
	}
	return nil
}

func (p *fakeProcess) ExitCode() *int { return p.code }

type fakeLauncher struct {
	mu       sync.Mutex
	started  []Spec
	startErr error
	nextPID  int
	process  *fakeProcess
}

func (l *fakeLauncher) Start(spec Spec, _ func(stream, line string, truncated bool)) (Process, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.started = append(l.started, spec)
	if l.startErr != nil {
		return nil, l.startErr
	}
	l.nextPID++
	process := newFakeProcess(l.nextPID)
	l.process = process
	return process, nil
}

func (l *fakeLauncher) startedCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.started)
}

func testManager(t *testing.T) (*Manager, *fakeLauncher) {
	t.Helper()
	return testManagerWithSpec(t, Spec{
		Name:    "counter",
		Kind:    "app",
		Command: []string{"python", "app.py"},
		Cwd:     ".",
	})
}

func testManagerWithSpec(t *testing.T, spec Spec) (*Manager, *fakeLauncher) {
	t.Helper()
	launcher := &fakeLauncher{}
	manager := NewManager([]Spec{spec}, launcher, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return manager, launcher
}

func waitForStarts(t *testing.T, launcher *fakeLauncher, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if launcher.startedCount() >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("started %d times, want %d", launcher.startedCount(), want)
}

func waitForState(t *testing.T, manager *Manager, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, status := range manager.Statuses() {
			if status.Name == "counter" && status.ActualState == want {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process did not reach %q: %+v", want, manager.Statuses())
}

func TestManagerStartsAndStopsApprovedProcess(t *testing.T) {
	manager, launcher := testManager(t)
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: time.Now().UTC(),
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	if launcher.startedCount() != 1 {
		t.Fatalf("started = %d", launcher.startedCount())
	}

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: time.Now().UTC().Add(time.Second),
	}})
	waitForState(t, manager, runnerstore.StateStopped)
	if launcher.process == nil || len(launcher.process.terminated) == 0 {
		t.Fatal("process was not terminated")
	}
}

func TestManagerDoesNotRestartFailedProcessUntilDesiredChanges(t *testing.T) {
	manager, launcher := testManager(t)
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	launcher.process.exit <- errors.New("boom")
	waitForState(t, manager, runnerstore.StateFailed)

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	time.Sleep(50 * time.Millisecond)
	if launcher.startedCount() != 1 {
		t.Fatalf("failed process restarted automatically: %d starts", launcher.startedCount())
	}

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now.Add(time.Second),
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	if launcher.startedCount() != 2 {
		t.Fatalf("start after explicit retry = %d, want 2", launcher.startedCount())
	}
}

func TestManagerRestartsFailedProcessOnFailurePolicy(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:              "counter",
		Kind:              "app",
		Command:           []string{"python", "app.py"},
		Cwd:               ".",
		Restart:           RestartOnFailure,
		RestartBackoff:    Duration(10 * time.Millisecond),
		RestartMaxBackoff: Duration(20 * time.Millisecond),
	})
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	launcher.process.exit <- errors.New("boom")
	waitForStarts(t, launcher, 2)
	waitForState(t, manager, runnerstore.StateRunning)

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: now.Add(time.Second),
	}})
	waitForState(t, manager, runnerstore.StateStopped)
	time.Sleep(80 * time.Millisecond)
	if launcher.startedCount() != 2 {
		t.Fatalf("stopped process restarted: %d starts", launcher.startedCount())
	}
}

func TestManagerCleanExitRestartPolicies(t *testing.T) {
	now := time.Now().UTC()
	for _, test := range []struct {
		name    string
		policy  string
		restart bool
	}{
		{name: "on-failure", policy: RestartOnFailure, restart: false},
		{name: "always", policy: RestartAlways, restart: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, launcher := testManagerWithSpec(t, Spec{
				Name:              "counter",
				Kind:              "app",
				Command:           []string{"python", "app.py"},
				Cwd:               ".",
				Restart:           test.policy,
				RestartBackoff:    Duration(10 * time.Millisecond),
				RestartMaxBackoff: Duration(20 * time.Millisecond),
			})
			manager.Apply([]runnerstore.ManagedProcess{{
				Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
			}})
			waitForState(t, manager, runnerstore.StateRunning)
			launcher.process.exit <- nil
			if test.restart {
				waitForStarts(t, launcher, 2)
				waitForState(t, manager, runnerstore.StateRunning)
			} else {
				waitForState(t, manager, runnerstore.StateExited)
				time.Sleep(80 * time.Millisecond)
				if launcher.startedCount() != 1 {
					t.Fatalf("clean exit restarted: %d starts", launcher.startedCount())
				}
			}
		})
	}
}

func TestManagerStopCancelsPendingRestart(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:              "counter",
		Kind:              "app",
		Command:           []string{"python", "app.py"},
		Cwd:               ".",
		Restart:           RestartOnFailure,
		RestartBackoff:    Duration(200 * time.Millisecond),
		RestartMaxBackoff: Duration(200 * time.Millisecond),
	})
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	launcher.process.exit <- errors.New("boom")
	waitForState(t, manager, runnerstore.StateFailed)
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: now.Add(time.Second),
	}})
	waitForState(t, manager, runnerstore.StateStopped)
	time.Sleep(300 * time.Millisecond)
	if launcher.startedCount() != 1 {
		t.Fatalf("pending restart started after stop: %d starts", launcher.startedCount())
	}
}

func TestManagerRestartRequiresApproval(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:        "counter",
		Kind:        "runtime",
		RuntimeName: "counter",
		Command:     []string{"python", "app.py"},
		Cwd:         ".",
	})
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	waitForState(t, manager, runnerstore.StateRunning)

	manager.SetRestartGuard(func(revisionID string) error {
		if revisionID != "rev_approved" {
			return errors.New("revision is not approved")
		}
		return nil
	})
	checkoutCalled := false
	manager.SetCheckout(func(runtimeName, sourceHash string) error {
		if runtimeName != "counter" || sourceHash != strings.Repeat("a", 64) {
			t.Errorf("checkout = %q/%q", runtimeName, sourceHash)
		}
		for _, status := range manager.Statuses() {
			if status.Name == "counter" && status.ActualState != runnerstore.StateStopped {
				t.Errorf("checkout ran before process stopped: %s", status.ActualState)
			}
		}
		checkoutCalled = true
		return nil
	})
	requested := now.Add(time.Second)
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: requested,
		RestartRequestedAt: &requested, RestartRevisionID: "rev_rejected",
		RestartSourceHash: strings.Repeat("a", 64),
	}})
	time.Sleep(80 * time.Millisecond)
	if launcher.startedCount() != 1 {
		t.Fatalf("unapproved restart started a process: %d starts", launcher.startedCount())
	}

	approvedAt := now.Add(2 * time.Second)
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: approvedAt,
		RestartRequestedAt: &approvedAt, RestartRevisionID: "rev_approved",
		RestartSourceHash: strings.Repeat("a", 64),
	}})
	waitForStarts(t, launcher, 2)
	waitForState(t, manager, runnerstore.StateRunning)
	if !checkoutCalled {
		t.Fatal("approved restart did not check out the snapshot")
	}
}

func TestManagerIgnoresStaleDesiredState(t *testing.T) {
	manager, launcher := testManager(t)
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	waitForState(t, manager, runnerstore.StateRunning)

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: now.Add(time.Second),
	}})
	waitForState(t, manager, runnerstore.StateStopped)

	// A heartbeat generated before the Stop must not resurrect the process.
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now,
	}})
	time.Sleep(50 * time.Millisecond)
	if launcher.startedCount() != 1 {
		t.Fatalf("stale running response restarted process: %d starts", launcher.startedCount())
	}

	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: now.Add(2 * time.Second),
	}})
	waitForState(t, manager, runnerstore.StateRunning)
	if launcher.startedCount() != 2 {
		t.Fatalf("new running response did not start: %d starts", launcher.startedCount())
	}

	// A heartbeat generated before the new Start must not stop it again.
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: now.Add(time.Second),
	}})
	time.Sleep(50 * time.Millisecond)
	if launcher.process == nil || len(launcher.process.terminated) != 0 {
		t.Fatal("stale stopped response terminated the process")
	}
}

func TestManagerIgnoresUnknownAndQueuesLogs(t *testing.T) {
	manager, _ := testManager(t)
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "unknown", DesiredState: runnerstore.DesiredRunning, UpdatedAt: time.Now().UTC(),
	}})
	time.Sleep(20 * time.Millisecond)
	manager.recordLog("counter", "stdout", "hello", false)
	manager.recordLog("counter", "stderr", "world", false)
	logs := manager.DrainLogs(10)
	if len(logs) != 2 || logs[0].Line != "hello" || logs[1].Stream != "stderr" {
		t.Fatalf("logs = %+v", logs)
	}
}

func TestReadLogLinesTruncatesLongLines(t *testing.T) {
	var lines []string
	var truncated []bool
	readLogLines(strings.NewReader(strings.Repeat("x", maxLogLineBytes+100)+"\nshort\n"),
		func(line string, wasTruncated bool) {
			lines = append(lines, line)
			truncated = append(truncated, wasTruncated)
		})
	if len(lines) != 2 || len(lines[0]) > maxLogLineBytes || !truncated[0] || lines[1] != "short" {
		t.Fatalf("lines = %d/%d truncated=%v", len(lines), len(lines[0]), truncated)
	}
}

func TestManagerBlocksUninitializedApp(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:           "counter",
		Kind:           KindApp,
		Command:        []string{"python", "app.py"},
		Cwd:            ".",
		PreflightError: ".levier.json not found",
	})
	manager.Start("counter")
	waitForState(t, manager, runnerstore.StateBlocked)
	if launcher.startedCount() != 0 {
		t.Fatalf("blocked spec started %d times", launcher.startedCount())
	}
}

func TestManagerRechecksBlockedAppAfterInit(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter", "http://127.0.0.1:3520")
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:           "counter",
		Kind:           KindApp,
		Command:        []string{"python", "app.py"},
		Cwd:            projectDir,
		PreflightError: ".levier.json not found",
	})
	manager.SetPreflightServer("http://127.0.0.1:3520")
	manager.Start("counter")
	waitForState(t, manager, runnerstore.StateBlocked)

	manager.RecheckBlocked()
	waitForState(t, manager, runnerstore.StateStopped)
	manager.Start("counter")
	waitForStarts(t, launcher, 1)
}

func TestManagerKeepsBlockedStateWhenDesiredStopped(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:           "counter",
		Kind:           KindApp,
		Command:        []string{"python", "app.py"},
		Cwd:            ".",
		PreflightError: ".levier.json not found",
	})
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: time.Now().UTC(),
	}})
	time.Sleep(30 * time.Millisecond)
	waitForState(t, manager, runnerstore.StateBlocked)
	if launcher.startedCount() != 0 {
		t.Fatalf("blocked spec started %d times", launcher.startedCount())
	}
}

func TestManagerRechecksBlockedAppAutoStartsWhenDesiredRunning(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter", "http://127.0.0.1:3520")
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:           "counter",
		Kind:           KindApp,
		Command:        []string{"python", "app.py"},
		Cwd:            projectDir,
		PreflightError: ".levier.json not found",
	})
	manager.SetPreflightServer("http://127.0.0.1:3520")
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning, UpdatedAt: time.Now().UTC(),
	}})
	waitForState(t, manager, runnerstore.StateBlocked)

	manager.RecheckBlocked()
	waitForStarts(t, launcher, 1)
}

func TestManagerRechecksBlockedAppWithoutStartingWhenDesiredStopped(t *testing.T) {
	projectDir := writeAppProject(t, "app_1", "counter", "http://127.0.0.1:3520")
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:           "counter",
		Kind:           KindApp,
		Command:        []string{"python", "app.py"},
		Cwd:            projectDir,
		PreflightError: ".levier.json not found",
	})
	manager.SetPreflightServer("http://127.0.0.1:3520")
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredStopped, UpdatedAt: time.Now().UTC(),
	}})
	waitForState(t, manager, runnerstore.StateBlocked)

	manager.RecheckBlocked()
	waitForState(t, manager, runnerstore.StateStopped)
	if launcher.startedCount() != 0 {
		t.Fatalf("desired stopped spec started %d times", launcher.startedCount())
	}
}

func TestManagerIgnoresHeartbeatStatusForRestartPolicy(t *testing.T) {
	manager, launcher := testManagerWithSpec(t, Spec{
		Name:    "counter",
		Kind:    KindApp,
		Command: []string{"python", "app.py"},
		Cwd:     ".",
		Restart: RestartNever,
	})
	now := time.Now().UTC()
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning,
		DesiredUpdatedAt: now, UpdatedAt: now,
	}})
	waitForStarts(t, launcher, 1)

	launcher.process.exit <- nil
	waitForState(t, manager, runnerstore.StateExited)

	// Heartbeat: same desired timestamp, newer status timestamp. A clean exit
	// under restart=never must stay exited.
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning,
		DesiredUpdatedAt: now, UpdatedAt: now.Add(2 * time.Second),
	}})
	time.Sleep(50 * time.Millisecond)
	if launcher.startedCount() != 1 {
		t.Fatalf("heartbeat restarted exited process: %d starts", launcher.startedCount())
	}

	// An explicit Start advances desired_updated_at and must launch again.
	manager.Apply([]runnerstore.ManagedProcess{{
		Name: "counter", DesiredState: runnerstore.DesiredRunning,
		DesiredUpdatedAt: now.Add(3 * time.Second), UpdatedAt: now.Add(3 * time.Second),
	}})
	waitForStarts(t, launcher, 2)
}

func TestCorrelationEnv(t *testing.T) {
	pairs := correlationEnv(Spec{
		Name: "counter", Kind: KindApp, RunnerID: "host-1", AppID: "app_1",
	})
	if len(pairs) != 3 {
		t.Fatalf("pairs = %v", pairs)
	}
	joined := strings.Join(pairs, "\n")
	for _, want := range []string{
		"LEVIER_RUNNER_ID=host-1",
		"LEVIER_SPEC_NAME=counter",
		"LEVIER_APP_ID=app_1",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %v", want, pairs)
		}
	}
}

func TestCorrelationEnvOmitsNonApp(t *testing.T) {
	pairs := correlationEnv(Spec{
		Name: "worker", Kind: KindProcess, RunnerID: "host-1", AppID: "app_1",
	})
	if len(pairs) != 0 {
		t.Fatalf("process env = %v", pairs)
	}
}

func intPtr(value int) *int { return &value }
