// Levier — managed process reconciliation.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"log/slog"
	"sync"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

const (
	maxQueuedLogLines = 10_000
	// A process that stayed up this long gets a fresh restart backoff.
	restartResetAfter = time.Minute
)

type managedProcess struct {
	spec Spec

	proc           Process
	state          string
	desired        string
	pid            int
	exitCode       *int
	lastError      string
	startedAt      *time.Time
	stoppedAt      *time.Time
	stopping       bool
	restarting     bool
	done           chan struct{}
	generation     uint64
	restartAttempt int
}

// Manager owns the approved local processes and their latest state.
type Manager struct {
	mu        sync.Mutex
	specs     map[string]Spec
	order     []string
	processes map[string]*managedProcess
	launcher  Launcher
	logger    *slog.Logger

	logs         []runnerstore.LogInput
	lastUpdated  map[string]time.Time
	lastRestart  map[string]time.Time
	restartGuard func(revisionID string) error
	checkout     func(runtimeName, sourceHash string) error
	preflight    string
	shuttingDown bool
}

// NewManager builds a manager for the configured specs.
func NewManager(specs []Spec, launcher Launcher, logger *slog.Logger) *Manager {
	if launcher == nil {
		launcher = NewOSLauncher()
	}
	if logger == nil {
		logger = slog.Default()
	}
	manager := &Manager{
		specs:       make(map[string]Spec, len(specs)),
		order:       make([]string, 0, len(specs)),
		processes:   make(map[string]*managedProcess, len(specs)),
		launcher:    launcher,
		logger:      logger,
		lastUpdated: make(map[string]time.Time),
		lastRestart: make(map[string]time.Time),
	}
	for _, spec := range specs {
		manager.specs[spec.Name] = spec
		manager.order = append(manager.order, spec.Name)
		state := runnerstore.StateUnknown
		lastError := ""
		if spec.Kind == KindApp && spec.PreflightError != "" {
			state = runnerstore.StateBlocked
			lastError = spec.PreflightError
		}
		manager.processes[spec.Name] = &managedProcess{
			spec:      spec,
			state:     state,
			lastError: lastError,
		}
	}
	return manager
}

// SpecInfos returns the secret-free registration catalog.
func (m *Manager) SpecInfos() []runnerstore.Spec {
	infos := make([]runnerstore.Spec, 0, len(m.order))
	for _, name := range m.order {
		spec := m.specs[name]
		infos = append(infos, runnerstore.Spec{
			Name:        spec.Name,
			Kind:        spec.Kind,
			RuntimeName: spec.RuntimeName,
			AppID:       spec.AppID,
			AppName:     spec.AppName,
			SpecHash:    spec.Hash(),
		})
	}
	return infos
}

// Statuses snapshots every approved process.
func (m *Manager) Statuses() []runnerstore.ProcessStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	statuses := make([]runnerstore.ProcessStatus, 0, len(m.order))
	for _, name := range m.order {
		process := m.processes[name]
		statuses = append(statuses, runnerstore.ProcessStatus{
			Name:        name,
			AppID:       process.spec.AppID,
			AppName:     process.spec.AppName,
			ActualState: process.state,
			PID:         process.pid,
			ExitCode:    process.exitCode,
			LastError:   process.lastError,
			StartedAt:   process.startedAt,
			StoppedAt:   process.stoppedAt,
		})
	}
	return statuses
}

// Apply reconciles the control plane's desired state with local processes.
// A spec whose restart policy is on-failure or always is kept running by the
// supervisor even when the process exits; never waits for a new Start action.
func (m *Manager) Apply(desired []runnerstore.ManagedProcess) {
	start := make([]string, 0)
	stop := make([]string, 0)
	type restartRequest struct {
		name       string
		revisionID string
		sourceHash string
	}
	restarts := make([]restartRequest, 0)
	m.mu.Lock()
	for _, process := range desired {
		spec, ok := m.specs[process.Name]
		if !ok {
			continue
		}
		record := m.processes[spec.Name]
		previousUpdated := m.lastUpdated[spec.Name]
		updated := process.DesiredUpdatedAt
		if updated.IsZero() {
			// Older control planes and in-memory test doubles may only provide
			// updated_at. Heartbeats must not advance the desired timestamp.
			updated = process.UpdatedAt
		}
		if process.RestartRequestedAt != nil &&
			process.RestartRequestedAt.After(m.lastRestart[spec.Name]) &&
			process.DesiredState == runnerstore.DesiredRunning {
			m.lastRestart[spec.Name] = *process.RestartRequestedAt
			if updated.After(previousUpdated) {
				m.lastUpdated[spec.Name] = updated
			}
			record.desired = runnerstore.DesiredRunning
			restarts = append(restarts, restartRequest{
				name: spec.Name, revisionID: process.RestartRevisionID,
				sourceHash: process.RestartSourceHash,
			})
			continue
		}
		// Desired state is authoritative only when its desired timestamp advances.
		// Heartbeat status updates change actual_state and updated_at, but not
		// desired_updated_at, so they must not start an exited process again.
		// This also ignores a heartbeat response generated before a Start or Stop
		// that arrives after it, which would otherwise restart or stop twice.
		if !updated.After(previousUpdated) {
			continue
		}
		record.desired = process.DesiredState
		m.lastUpdated[spec.Name] = updated

		switch process.DesiredState {
		case runnerstore.DesiredRunning:
			if record.state == runnerstore.StateRunning ||
				record.state == runnerstore.StateStarting ||
				record.state == runnerstore.StateStopping {
				continue
			}
			start = append(start, spec.Name)
		case runnerstore.DesiredStopped:
			if record.state == runnerstore.StateRunning || record.state == runnerstore.StateStarting {
				stop = append(stop, spec.Name)
			} else if record.state == runnerstore.StateUnknown ||
				record.state == runnerstore.StateFailed ||
				record.state == runnerstore.StateExited {
				record.state = runnerstore.StateStopped
				record.stopping = false
			}
		}
	}
	m.mu.Unlock()

	for _, name := range start {
		go m.Start(name)
	}
	for _, name := range stop {
		go m.Stop(name)
	}
	for _, request := range restarts {
		go m.Restart(request.name, request.revisionID, request.sourceHash)
	}
}

// SetRestartGuard installs a host-local approval check for restart requests.
func (m *Manager) SetRestartGuard(guard func(revisionID string) error) {
	m.mu.Lock()
	m.restartGuard = guard
	m.mu.Unlock()
}

// SetPreflightServer enables re-checking blocked kind: app specs after an App
// initialization task writes their project locator and credentials.
func (m *Manager) SetPreflightServer(server string) {
	m.mu.Lock()
	m.preflight = server
	m.mu.Unlock()
}

// RecheckBlocked retries host-side preflight for blocked App specs. A spec
// whose locator is still missing stays blocked with a refreshed last_error; one
// that is now valid becomes startable and starts if the control plane still
// wants it running.
func (m *Manager) RecheckBlocked() {
	m.mu.Lock()
	server := m.preflight
	if server == "" {
		m.mu.Unlock()
		return
	}
	names := make([]string, 0)
	for name, record := range m.processes {
		if record.spec.Kind != KindApp || record.spec.PreflightError == "" {
			continue
		}
		if record.state == runnerstore.StateStarting || record.state == runnerstore.StateRunning ||
			record.state == runnerstore.StateStopping {
			continue
		}
		names = append(names, name)
	}
	m.mu.Unlock()

	for _, name := range names {
		m.mu.Lock()
		record := m.processes[name]
		if record == nil {
			m.mu.Unlock()
			continue
		}
		spec := record.spec
		m.mu.Unlock()

		err := prepareAppSpec(&spec, server)

		m.mu.Lock()
		record = m.processes[name]
		if record == nil {
			m.mu.Unlock()
			continue
		}
		record.spec = spec
		if err != nil {
			record.spec.PreflightError = err.Error()
			if record.state == runnerstore.StateBlocked {
				record.lastError = err.Error()
			}
			m.mu.Unlock()
			continue
		}
		record.spec.PreflightError = ""
		if record.state == runnerstore.StateBlocked {
			record.state = runnerstore.StateStopped
			record.lastError = ""
		}
		desired := record.desired
		state := record.state
		m.mu.Unlock()

		if desired == runnerstore.DesiredRunning &&
			(state == runnerstore.StateStopped || state == runnerstore.StateExited || state == runnerstore.StateFailed) {
			go m.Start(name)
		}
	}
}

// SetCheckout installs the snapshot checkout used after a process stops and
// before it starts for an approved restart.
func (m *Manager) SetCheckout(checkout func(runtimeName, sourceHash string) error) {
	m.mu.Lock()
	m.checkout = checkout
	m.mu.Unlock()
}

// Restart stops one process, checks out the approved snapshot, and starts it.
func (m *Manager) Restart(name, revisionID, sourceHash string) {
	m.mu.Lock()
	record, ok := m.processes[name]
	if !ok || m.shuttingDown || record.restarting {
		m.mu.Unlock()
		return
	}
	guard := m.restartGuard
	checkout := m.checkout
	runtimeName := record.spec.RuntimeName
	record.restarting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		record.restarting = false
		m.mu.Unlock()
	}()

	if guard != nil {
		if err := guard(revisionID); err != nil {
			m.logger.Warn("managed process restart rejected", "spec", name, "revision", revisionID, "err", err)
			m.mu.Lock()
			record.lastError = err.Error()
			m.mu.Unlock()
			return
		}
	}
	m.Stop(name)
	if checkout != nil {
		if sourceHash == "" || runtimeName == "" {
			m.mu.Lock()
			record.lastError = "approved restart has no runtime name or source hash"
			m.mu.Unlock()
			return
		}
		if err := checkout(runtimeName, sourceHash); err != nil {
			m.logger.Error("managed process checkout failed", "spec", name, "revision", revisionID, "err", err)
			m.mu.Lock()
			record.lastError = err.Error()
			m.mu.Unlock()
			return
		}
	}
	m.mu.Lock()
	record.desired = runnerstore.DesiredRunning
	record.restartAttempt = 0
	m.mu.Unlock()
	m.Start(name)
}

// Start launches one approved spec and resets its restart backoff.
func (m *Manager) Start(name string) {
	m.start(name, false)
}

func (m *Manager) start(name string, automatic bool) {
	m.mu.Lock()
	record, ok := m.processes[name]
	if !ok || m.shuttingDown {
		m.mu.Unlock()
		return
	}
	if record.desired == runnerstore.DesiredStopped ||
		(automatic && record.desired != runnerstore.DesiredRunning) {
		m.mu.Unlock()
		return
	}
	if record.state == runnerstore.StateStarting ||
		record.state == runnerstore.StateRunning ||
		record.state == runnerstore.StateStopping {
		m.mu.Unlock()
		return
	}
	spec := record.spec
	if spec.Kind == KindApp && spec.PreflightError != "" {
		now := time.Now().UTC()
		record.state = runnerstore.StateBlocked
		record.lastError = spec.PreflightError
		record.pid = 0
		record.exitCode = nil
		record.stoppedAt = &now
		if record.done != nil {
			close(record.done)
			record.done = nil
		}
		m.mu.Unlock()
		m.logger.Warn("managed process blocked by App preflight", "spec", name, "err", spec.PreflightError)
		return
	}
	record.state = runnerstore.StateStarting
	record.lastError = ""
	record.stopping = false
	record.startedAt = nil
	record.done = make(chan struct{})
	record.generation++
	if !automatic {
		record.restartAttempt = 0
	}
	done := record.done
	generation := record.generation
	m.mu.Unlock()

	process, err := m.launcher.Start(spec, func(stream, line string, truncated bool) {
		m.recordLog(spec.Name, stream, line, truncated)
	})

	m.mu.Lock()
	record = m.processes[name]
	if record == nil || record.generation != generation || record.done != done {
		m.mu.Unlock()
		if process != nil {
			_ = process.Terminate(true)
		}
		return
	}
	if err != nil {
		now := time.Now().UTC()
		record.state = runnerstore.StateFailed
		record.lastError = err.Error()
		record.stoppedAt = &now
		close(record.done)
		record.done = nil
		delay, restartGeneration, restart := m.nextRestartLocked(record, true, now)
		m.mu.Unlock()
		m.logger.Warn("managed process start failed", "spec", name, "err", err)
		if restart {
			m.logger.Info("managed process restart scheduled", "spec", name, "delay", delay)
			time.AfterFunc(delay, func() { m.restart(name, restartGeneration) })
		}
		return
	}
	started := time.Now().UTC()
	record.proc = process
	record.pid = process.PID()
	record.state = runnerstore.StateRunning
	record.startedAt = &started
	record.stoppedAt = nil
	record.exitCode = nil
	m.mu.Unlock()

	go func() {
		waitErr := process.Wait()
		m.finish(name, process, waitErr)
	}()
}

// Stop terminates one approved process and waits for its supervised exit.
func (m *Manager) Stop(name string) {
	m.mu.Lock()
	record, ok := m.processes[name]
	if !ok {
		m.mu.Unlock()
		return
	}
	record.desired = runnerstore.DesiredStopped
	record.generation++
	if record.state == runnerstore.StateStopped ||
		record.state == runnerstore.StateFailed ||
		record.state == runnerstore.StateExited ||
		record.state == runnerstore.StateUnknown {
		record.state = runnerstore.StateStopped
		record.stopping = false
		if record.done != nil {
			close(record.done)
			record.done = nil
		}
		m.mu.Unlock()
		return
	}
	if record.stopping {
		m.mu.Unlock()
		return
	}
	process := record.proc
	if process == nil {
		record.state = runnerstore.StateStopped
		record.stopping = false
		if record.done != nil {
			close(record.done)
			record.done = nil
		}
		m.mu.Unlock()
		return
	}
	record.stopping = true
	record.state = runnerstore.StateStopping
	timeout := record.spec.StopTimeoutValue()
	done := record.done
	m.mu.Unlock()

	_ = process.Terminate(false)
	if !waitDone(done, timeout) {
		_ = process.Terminate(true)
		waitDone(done, 2*time.Second)
	}
}

// StopAll stops every running process during runner shutdown.
func (m *Manager) StopAll(timeout time.Duration) {
	m.mu.Lock()
	m.shuttingDown = true
	names := make([]string, 0)
	for _, name := range m.order {
		record := m.processes[name]
		record.desired = runnerstore.DesiredStopped
		record.generation++
		if record.state == runnerstore.StateRunning || record.state == runnerstore.StateStarting {
			names = append(names, name)
		}
	}
	m.mu.Unlock()
	for _, name := range names {
		done := make(chan struct{})
		go func() {
			m.Stop(name)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(timeout):
		}
	}
}

// DrainLogs returns up to limit queued output lines and removes them.
func (m *Manager) DrainLogs(limit int) []runnerstore.LogInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 || limit > len(m.logs) {
		limit = len(m.logs)
	}
	if limit == 0 {
		return nil
	}
	result := append([]runnerstore.LogInput(nil), m.logs[:limit]...)
	m.logs = append([]runnerstore.LogInput(nil), m.logs[limit:]...)
	return result
}

func (m *Manager) recordLog(name, stream, line string, truncated bool) {
	const maxLineBytes = 16 << 10
	if len(line) > maxLineBytes {
		line = line[:maxLineBytes]
		truncated = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.logs) >= maxQueuedLogLines {
		m.logs = m.logs[1:]
	}
	m.logs = append(m.logs, runnerstore.LogInput{
		Name:      name,
		Stream:    stream,
		Line:      line,
		Truncated: truncated,
		TS:        time.Now().UTC(),
	})
}

func (m *Manager) finish(name string, process Process, waitErr error) {
	m.mu.Lock()
	record := m.processes[name]
	if record == nil || record.proc != process {
		m.mu.Unlock()
		return
	}
	now := time.Now().UTC()
	record.proc = nil
	record.pid = 0
	record.exitCode = process.ExitCode()
	record.stoppedAt = &now
	failed := waitErr != nil
	wasStopping := record.stopping
	if record.stopping {
		record.state = runnerstore.StateStopped
		record.stopping = false
	} else if failed {
		record.state = runnerstore.StateFailed
		record.lastError = waitErr.Error()
	} else {
		record.state = runnerstore.StateExited
	}
	if record.done != nil {
		close(record.done)
		record.done = nil
	}
	delay, restartGeneration, restart := m.nextRestartLocked(record, failed, now)
	m.mu.Unlock()

	if !wasStopping && waitErr != nil {
		logProcessError(m.logger, name, waitErr)
	}
	if restart {
		m.logger.Info("managed process restart scheduled", "spec", name, "delay", delay)
		time.AfterFunc(delay, func() { m.restart(name, restartGeneration) })
	}
}

// nextRestartLocked computes the next automatic restart. The caller must hold
// m.mu. Manual starts and stops bump the generation so a pending timer becomes
// a no-op.
func (m *Manager) nextRestartLocked(record *managedProcess, failed bool, now time.Time) (time.Duration, uint64, bool) {
	if m.shuttingDown || record.stopping || record.desired != runnerstore.DesiredRunning {
		return 0, 0, false
	}
	if !record.spec.ShouldRestart(failed) {
		return 0, 0, false
	}
	attempt := record.restartAttempt
	if record.startedAt != nil && now.Sub(*record.startedAt) >= restartResetAfter {
		attempt = 0
	}
	delay := record.spec.RestartDelay(attempt)
	record.restartAttempt = attempt + 1
	return delay, record.generation, true
}

func (m *Manager) restart(name string, generation uint64) {
	m.mu.Lock()
	record := m.processes[name]
	if record == nil ||
		record.generation != generation ||
		m.shuttingDown ||
		record.desired != runnerstore.DesiredRunning ||
		record.stopping ||
		record.proc != nil ||
		(record.state != runnerstore.StateFailed && record.state != runnerstore.StateExited) {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	m.start(name, true)
}

func waitDone(done chan struct{}, timeout time.Duration) bool {
	if done == nil {
		return true
	}
	if timeout <= 0 {
		timeout = time.Second
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
