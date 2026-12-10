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

const maxQueuedLogLines = 10_000

type managedProcess struct {
	spec Spec

	proc      Process
	state     string
	pid       int
	exitCode  *int
	lastError string
	startedAt *time.Time
	stoppedAt *time.Time
	stopping  bool
	done      chan struct{}
}

// Manager owns the approved local processes and their latest state.
type Manager struct {
	mu        sync.Mutex
	specs     map[string]Spec
	order     []string
	processes map[string]*managedProcess
	launcher  Launcher
	logger    *slog.Logger

	logs        []runnerstore.LogInput
	lastDesired map[string]string
	lastUpdated map[string]time.Time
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
		lastDesired: make(map[string]string),
		lastUpdated: make(map[string]time.Time),
	}
	for _, spec := range specs {
		manager.specs[spec.Name] = spec
		manager.order = append(manager.order, spec.Name)
		manager.processes[spec.Name] = &managedProcess{
			spec:  spec,
			state: runnerstore.StateUnknown,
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
			Name:     spec.Name,
			Kind:     spec.Kind,
			SpecHash: spec.Hash(),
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
// A failed process is not restarted automatically; a new Start action changes
// the desired updated_at and retries it.
func (m *Manager) Apply(desired []runnerstore.ManagedProcess) {
	start := make([]string, 0)
	stop := make([]string, 0)
	m.mu.Lock()
	for _, process := range desired {
		spec, ok := m.specs[process.Name]
		if !ok {
			continue
		}
		record := m.processes[spec.Name]
		previous := m.lastDesired[spec.Name]
		previousUpdated := m.lastUpdated[spec.Name]
		updated := process.UpdatedAt
		m.lastDesired[spec.Name] = process.DesiredState
		if updated.After(previousUpdated) {
			m.lastUpdated[spec.Name] = updated
		}
		changed := previous != process.DesiredState || updated.After(previousUpdated)

		switch process.DesiredState {
		case runnerstore.DesiredRunning:
			if record.state == runnerstore.StateRunning ||
				record.state == runnerstore.StateStarting ||
				record.state == runnerstore.StateStopping {
				continue
			}
			if (record.state == runnerstore.StateFailed || record.state == runnerstore.StateExited) && !changed {
				continue
			}
			start = append(start, spec.Name)
		case runnerstore.DesiredStopped:
			if record.state == runnerstore.StateRunning || record.state == runnerstore.StateStarting {
				stop = append(stop, spec.Name)
			} else if record.state == runnerstore.StateUnknown {
				record.state = runnerstore.StateStopped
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
}

// Start launches one approved spec.
func (m *Manager) Start(name string) {
	m.mu.Lock()
	record, ok := m.processes[name]
	if !ok {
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
	record.state = runnerstore.StateStarting
	record.lastError = ""
	record.done = make(chan struct{})
	m.mu.Unlock()

	process, err := m.launcher.Start(spec, func(stream, line string, truncated bool) {
		m.recordLog(spec.Name, stream, line, truncated)
	})

	m.mu.Lock()
	record = m.processes[name]
	if record == nil {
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
		m.mu.Unlock()
		m.logger.Warn("managed process start failed", "spec", name, "err", err)
		return
	}
	started := time.Now().UTC()
	record.proc = process
	record.pid = process.PID()
	record.state = runnerstore.StateRunning
	record.startedAt = &started
	record.stoppedAt = nil
	record.exitCode = nil
	done := record.done
	m.mu.Unlock()

	go func() {
		waitErr := process.Wait()
		m.finish(name, process, waitErr)
		_ = done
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
	if record.state == runnerstore.StateStopped ||
		record.state == runnerstore.StateFailed ||
		record.state == runnerstore.StateExited ||
		record.state == runnerstore.StateUnknown {
		record.state = runnerstore.StateStopped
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
	names := make([]string, 0)
	for _, name := range m.order {
		record := m.processes[name]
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
	defer m.mu.Unlock()
	record := m.processes[name]
	if record == nil || record.proc != process {
		return
	}
	now := time.Now().UTC()
	record.proc = nil
	record.pid = 0
	record.exitCode = process.ExitCode()
	record.stoppedAt = &now
	if record.stopping {
		record.state = runnerstore.StateStopped
		record.stopping = false
	} else if waitErr != nil {
		record.state = runnerstore.StateFailed
		record.lastError = waitErr.Error()
	} else {
		record.state = runnerstore.StateExited
	}
	if record.done != nil {
		close(record.done)
		record.done = nil
	}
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
