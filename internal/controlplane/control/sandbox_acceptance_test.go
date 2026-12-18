// Levier — internal/controlplane/control
//
// Sandbox acceptance matrix: the end-to-end scenarios docs/logs/plans/SANDBOX_PATH.md
// requires before the path is considered usable.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/contract/protocol"
	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// acceptanceProvider is an in-memory engine that records every spec it is asked
// to launch, so the acceptance matrix can inspect both the number of containers
// and the wiring each one received. It implements the full sandbox surface the
// launcher and reaper use: Launch/Stop/Inspect plus ListManaged.
type acceptanceProvider struct {
	mu        sync.Mutex
	seq       int
	specs     map[string]sandbox.Spec
	status    map[string]sandbox.Status
	createdAt map[string]time.Time
	stopped   []string
	launchErr error
}

func newAcceptanceProvider() *acceptanceProvider {
	return &acceptanceProvider{
		specs:     make(map[string]sandbox.Spec),
		status:    make(map[string]sandbox.Status),
		createdAt: make(map[string]time.Time),
	}
}

func (p *acceptanceProvider) Launch(_ context.Context, spec sandbox.Spec) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.launchErr != nil {
		return "", p.launchErr
	}
	p.seq++
	id := fmt.Sprintf("container-%d", p.seq)
	p.specs[id] = spec
	p.status[id] = sandbox.StatusRunning
	p.createdAt[id] = time.Now()
	return id, nil
}

func (p *acceptanceProvider) Stop(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.status[id]; ok {
		delete(p.status, id)
		p.stopped = append(p.stopped, id)
	}
	return nil
}

func (p *acceptanceProvider) Inspect(_ context.Context, id string) (sandbox.Instance, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	status, ok := p.status[id]
	if !ok {
		return sandbox.Instance{}, sandbox.ErrNotFound
	}
	return sandbox.Instance{ID: id, Status: status}, nil
}

func (p *acceptanceProvider) ListManaged(context.Context) ([]sandbox.ManagedContainer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	containers := make([]sandbox.ManagedContainer, 0, len(p.status))
	for id, status := range p.status {
		spec := p.specs[id]
		containers = append(containers, sandbox.ManagedContainer{
			ID:        id,
			RunID:     spec.Labels[sandbox.LabelRun],
			Labels:    spec.Labels,
			Status:    status,
			CreatedAt: p.createdAt[id],
		})
	}
	return containers, nil
}

func (p *acceptanceProvider) launchCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seq
}

func (p *acceptanceProvider) spec(id string) sandbox.Spec {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.specs[id]
}

func (p *acceptanceProvider) age(id string, by time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.createdAt[id] = p.createdAt[id].Add(-by)
}

func (p *acceptanceProvider) containerID(n int) string { return fmt.Sprintf("container-%d", n) }

func newSandboxRun(runID string, caps ...string) runstore.Run {
	run := newRun()
	run.RunID = runID
	run.Runtime = "sandbox"
	run.RequiredCaps = caps
	return run
}

func setRunStatus(runs *fakeRuns, status string) {
	runs.mu.Lock()
	runs.run.Status = status
	runs.mu.Unlock()
}

func newSandboxLauncher(t *testing.T, provider *acceptanceProvider) *SandboxLauncher {
	t.Helper()
	launcher, err := NewSandboxLauncher(SandboxLaunchOptions{
		Provider:    provider,
		Tokens:      newFakeTokenRegistrar(),
		Image:       "levier-react:test",
		GatewayAddr: "gateway:3522",
		NewToken:    func() (string, error) { return "token-1", nil },
	})
	if err != nil {
		t.Fatalf("NewSandboxLauncher() error = %v", err)
	}
	return launcher
}

// ackDispatched connects the daemon and wires the fake hub to ack a dispatched
// task, mirroring a sandbox that mounted its volume and came online.
func ackDispatched(hub *fakeHub, ctrl *Control, daemonID string) {
	hub.mu.Lock()
	hub.daemonID = daemonID
	hub.mu.Unlock()
	hub.onSend = func(env *runtimev1.Envelope) {
		go ctrl.HandleEnvelope(daemonID, &runtimev1.Envelope{
			CorrelationId: env.GetMsgId(),
			Payload: &runtimev1.Envelope_TaskAck{
				TaskAck: &runtimev1.TaskAck{Accepted: true},
			},
		})
	}
}

func disconnectHub(hub *fakeHub) {
	hub.mu.Lock()
	hub.daemonID = ""
	hub.onSend = nil
	hub.mu.Unlock()
}

// Scenario 1: submit a sandbox run, the container comes up, the run completes,
// and the container is gone. This is the basic closed loop: launch-on-miss,
// dispatch, then terminal reclamation.
func TestSandboxAcceptanceScenario1ContainerLifecycle(t *testing.T) {
	ctx := context.Background()
	run := newSandboxRun("run-1", capability.Sandbox)
	runs := &fakeRuns{run: run}
	hub := &fakeHub{}
	provider := newAcceptanceProvider()
	launcher := newSandboxLauncher(t, provider)
	ctrl := New(runs, hub, Config{AckTimeout: time.Second, EnsureDispatch: launcher.EnsureDispatch})

	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("first Handle() error = %v, want a retryable miss", err)
	}
	if provider.launchCount() != 1 {
		t.Fatalf("launches = %d, want one container", provider.launchCount())
	}
	containerID := provider.containerID(1)
	if err := provider.spec(containerID).Validate(); err != nil {
		t.Fatalf("launched spec is invalid: %v", err)
	}

	daemonID := sandboxDaemonID("run-1")
	ackDispatched(hub, ctrl, daemonID)
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("second Handle() error = %v", err)
	}
	if runs.assignedTo != daemonID {
		t.Fatalf("assigned to %q, want %q", runs.assignedTo, daemonID)
	}

	// The run finishes; the reaper finds the container by label and removes it.
	setRunStatus(runs, runstore.StatusCompleted)
	reaper := newAcceptanceReaper(t, provider, SandboxRunLookup(runs), nil)
	result, err := reaper.Reap(ctx)
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Stopped != 1 || result.Terminal != 1 {
		t.Fatalf("Reap() = %+v, want one terminal container stopped", result)
	}
	if _, err := provider.Inspect(ctx, containerID); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("Inspect() after completion error = %v, want ErrNotFound", err)
	}
}

// Scenario 2: two rounds of one session run in different containers, and both
// mount the same durable session volume at the same path. The conversation
// itself lives on that volume; step 0.2 proves a fresh process reads it back.
func TestSandboxAcceptanceScenario2SessionSurvivesContainerSwap(t *testing.T) {
	ctx := context.Background()
	run := newSandboxRun("run-1", capability.Sandbox, capability.Session)
	run.SessionID = "session-1"
	runs := &fakeRuns{run: run}
	hub := &fakeHub{}
	provider := newAcceptanceProvider()
	launcher := newSandboxLauncher(t, provider)
	ctrl := New(runs, hub, Config{AckTimeout: time.Second, EnsureDispatch: launcher.EnsureDispatch})

	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("round one Handle() error = %v, want a retryable miss", err)
	}
	first := provider.containerID(1)
	firstSpec := provider.spec(first)
	ackDispatched(hub, ctrl, sandboxDaemonID("run-1"))
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("round one dispatch error = %v", err)
	}

	// Round one ends and its container is reclaimed.
	setRunStatus(runs, runstore.StatusCompleted)
	reaper := newAcceptanceReaper(t, provider, SandboxRunLookup(runs), nil)
	if _, err := reaper.Reap(ctx); err != nil {
		t.Fatalf("Reap() error = %v", err)
	}

	// Round two is the next run of the same session, in a new container.
	second := newSandboxRun("run-2", capability.Sandbox, capability.Session)
	second.SessionID = "session-1"
	runs.mu.Lock()
	runs.run = second
	runs.mu.Unlock()
	disconnectHub(hub)

	task := testTask()
	task.RunID = "run-2"
	if err := ctrl.Handle(ctx, task, workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("round two Handle() error = %v, want a retryable miss", err)
	}
	secondID := provider.containerID(2)
	if secondID == first {
		t.Fatal("the second round reused the first container instead of a fresh one")
	}
	secondSpec := provider.spec(secondID)

	if !sameSessionVolume(firstSpec, secondSpec) {
		t.Fatalf("containers do not share the durable session volume:\nfirst=%+v\nsecond=%+v",
			firstSpec.Mounts, secondSpec.Mounts)
	}
	if firstSpec.Env[sandbox.EnvSessionPath] != sandbox.SessionPath ||
		secondSpec.Env[sandbox.EnvSessionPath] != sandbox.SessionPath {
		t.Fatalf("session path env = %q / %q, want %q",
			firstSpec.Env[sandbox.EnvSessionPath], secondSpec.Env[sandbox.EnvSessionPath], sandbox.SessionPath)
	}
}

func sameSessionVolume(a, b sandbox.Spec) bool {
	if len(a.Mounts) != 1 || len(b.Mounts) != 1 {
		return false
	}
	return a.Mounts[0] == b.Mounts[0] &&
		a.Mounts[0].Source == sandbox.SessionVolume &&
		a.Mounts[0].Target == sandbox.SessionPath
}

// Scenario 3: a run enters waiting, its container is destroyed, and a resume
// continues in a new container. The checkpoint lives on the control plane, so
// the container is disposable: resume must relaunch, not stay stranded.
func TestSandboxAcceptanceScenario3WaitingResumesInNewContainer(t *testing.T) {
	ctx := context.Background()
	run := newSandboxRun("run-1", capability.Sandbox)
	runs := &fakeRuns{run: run}
	hub := &fakeHub{}
	provider := newAcceptanceProvider()
	launcher := newSandboxLauncher(t, provider)
	ctrl := New(runs, hub, Config{AckTimeout: time.Second, EnsureDispatch: launcher.EnsureDispatch})

	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("first Handle() error = %v, want a retryable miss", err)
	}
	first := provider.containerID(1)
	daemonID := sandboxDaemonID("run-1")
	ackDispatched(hub, ctrl, daemonID)
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("dispatch error = %v", err)
	}

	// The run pauses, and its container dies (killed, OOM, or reclaimed). The
	// conversation does not live in the container, so it is safe to lose it.
	setRunStatus(runs, runstore.StatusWaiting)
	if err := provider.Stop(ctx, first); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	disconnectHub(hub)

	resumed, err := ctrl.ResumeRun(ctx, "run-1", json.RawMessage(`{"answer":"yes"}`))
	if err != nil {
		t.Fatalf("ResumeRun() error = %v", err)
	}
	if resumed.Status != runstore.StatusQueued {
		t.Fatalf("resumed status = %q, want queued", resumed.Status)
	}

	// The resumed run misses again; the launcher sees the old container is gone
	// and launches a replacement instead of deferring forever.
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); !isDispatchDeferred(err) {
		t.Fatalf("resumed Handle() error = %v, want a retryable miss", err)
	}
	if provider.launchCount() != 2 {
		t.Fatalf("launches = %d after resume, want two", provider.launchCount())
	}
	second := provider.containerID(2)
	if second == first {
		t.Fatal("resume reused the destroyed container")
	}

	ackDispatched(hub, ctrl, daemonID)
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("resumed dispatch error = %v", err)
	}
	if runs.assignedTo != daemonID {
		t.Fatalf("resumed run assigned to %q, want %q", runs.assignedTo, daemonID)
	}
}

// Scenario 4: a tool call made inside the sandbox reaches the App-side tool and
// its result returns to the same runtime connection. The container is just
// another daemon on the existing reverse channel.
func TestSandboxAcceptanceScenario4LocalToolRoundTrip(t *testing.T) {
	run := newToolRun()
	run.Runtime = "sandbox"
	run.AssignedDaemonID = "sandbox-run-1"
	runs := &fakeRuns{run: run}
	hub := &fakeHub{}
	invocationID := id.New()
	invoker := &fakeInvoker{result: &runtimev1.ToolCallResult{
		InvocationId: invocationID, Ok: true, ResultJson: `{"answer":42}`,
	}}
	ctrl := New(runs, hub, Config{Tools: invoker})

	request := &runtimev1.ToolCallRequest{
		InvocationId: invocationID, ToolName: "lookup", ArgumentsJson: `{"q":"x"}`, TimeoutMs: 1000,
	}
	env, err := protocol.NewRun("run-1", 1, 1, request)
	if err != nil {
		t.Fatalf("NewRun() error = %v", err)
	}
	if err := ctrl.HandleToolCall("sandbox-run-1", env); err != nil {
		t.Fatalf("HandleToolCall() error = %v", err)
	}
	if !invoker.called {
		t.Fatal("the sandbox tool call never reached the App tool")
	}
	if len(hub.sent) != 1 {
		t.Fatalf("responses sent = %d, want one", len(hub.sent))
	}
	if got := hub.sent[0].GetToolCallResult().GetResultJson(); got != `{"answer":42}` {
		t.Fatalf("tool result = %q, want the App tool result", got)
	}
}

// Scenario 5: two runs of one session cannot execute at once. The second stays
// queued and, crucially, does not launch a second container while the first
// holds the session lease.
func TestSandboxAcceptanceScenario5ConcurrentSessionRunQueues(t *testing.T) {
	ctx := context.Background()
	run := newSandboxRun("run-1", capability.Sandbox, capability.Session)
	run.SessionID = "session-1"
	runs := &fakeRuns{run: run}
	hub := &fakeHub{}
	provider := newAcceptanceProvider()
	launcher := newSandboxLauncher(t, provider)
	leases := &fakeSessionLeases{holder: "run-other"}
	ctrl := New(runs, hub, Config{
		AckTimeout:     time.Second,
		EnsureDispatch: launcher.EnsureDispatch,
		SessionLeases:  leases,
	})

	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); !errors.Is(err, errSessionLeaseHeld) {
		t.Fatalf("Handle() error = %v, want errSessionLeaseHeld", err)
	}
	if provider.launchCount() != 0 {
		t.Fatalf("launches = %d while the session is held, want zero", provider.launchCount())
	}
	current, _ := runs.GetRun(ctx, "run-1")
	if current.Status != runstore.StatusQueued {
		t.Fatalf("status = %q, want queued", current.Status)
	}

	// The holder finishes; the queued run dispatches to the connected daemon.
	if err := leases.ReleaseSessionRun(ctx, "session-1", "run-other"); err != nil {
		t.Fatalf("ReleaseSessionRun() error = %v", err)
	}
	daemonID := "daemon-1"
	ackDispatched(hub, ctrl, daemonID)
	if err := ctrl.Handle(ctx, testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("Handle() after release error = %v", err)
	}
	if runs.assignCalls != 1 {
		t.Fatalf("assign calls = %d, want one after the lease frees", runs.assignCalls)
	}
	if leases.held() != "run-1" {
		t.Fatalf("lease holder = %q, want run-1", leases.held())
	}
}

// Scenario 6: killing the control plane leaves no wild containers. A fresh
// reaper discovers containers by their persisted labels alone, with no
// in-memory bookkeeping, and reclaims the ones whose run is gone.
func TestSandboxAcceptanceScenario6RestartLeavesNoOrphans(t *testing.T) {
	ctx := context.Background()
	provider := newAcceptanceProvider()

	withRun, err := sandbox.SessionSpec(sandbox.Options{Image: "levier-react:test", RunID: "run-lost"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	withoutRun, err := sandbox.SessionSpec(sandbox.Options{Image: "levier-react:test"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	withRunID, err := provider.Launch(ctx, withRun)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	withoutRunID, err := provider.Launch(ctx, withoutRun)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	// The crash happened long enough ago that the orphan grace window elapsed.
	provider.age(withRunID, time.Hour)
	provider.age(withoutRunID, time.Hour)

	// A fresh control plane has no launch records; a lost run row means nothing
	// can prove the container is still wanted.
	lostRun := func(context.Context, string) (sandbox.RunState, error) {
		return sandbox.RunState{Found: false}, nil
	}
	reaper := newAcceptanceReaper(t, provider, lostRun, nil)
	result, err := reaper.Reap(ctx)
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if result.Stopped != 2 || result.Orphans != 2 {
		t.Fatalf("Reap() = %+v, want both orphaned containers stopped", result)
	}
	for _, id := range []string{withRunID, withoutRunID} {
		if _, err := provider.Inspect(ctx, id); !errors.Is(err, sandbox.ErrNotFound) {
			t.Fatalf("container %s survived the sweep: %v", id, err)
		}
	}
}

func newAcceptanceReaper(
	t *testing.T,
	provider *acceptanceProvider,
	lookup sandbox.RunLookup,
	now func() time.Time,
) *sandbox.Reaper {
	t.Helper()
	if now == nil {
		now = time.Now
	}
	reaper, err := sandbox.NewReaper(sandbox.ReaperConfig{
		Containers: provider,
		Stopper:    provider,
		RunLookup:  lookup,
		OrphanAge:  30 * time.Minute,
		Now:        now,
	})
	if err != nil {
		t.Fatalf("NewReaper() error = %v", err)
	}
	return reaper
}
