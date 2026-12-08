// Levier — internal/controlplane/control
//
// The sandbox provider abstraction plugged into the dispatch ensure seam: a
// fake implementation is launched by dispatch when no daemon is eligible.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

// A sandbox run that misses every daemon defers retryably, and the ensure seam
// launches a container through the SandboxProvider abstraction. Once the
// launched runtime connects, the retried dispatch finds it and succeeds.
func TestDispatchLaunchesSandboxProviderOnAMiss(t *testing.T) {
	run := newRun()
	run.Runtime = "sandbox"
	run.RequiredCaps = []string{capability.Sandbox}
	runs := &fakeRuns{run: run}
	hub := &fakeHub{} // nothing is connected yet
	provider := &fakeSandboxProvider{}

	ctrl := New(runs, hub, Config{
		AckTimeout: time.Second,
		EnsureDispatch: func(ctx context.Context, r runstore.Run, request PlacementRequest) error {
			if !slices.Contains(request.RequiredCapabilities, capability.Sandbox) {
				t.Fatalf("ensure request capabilities = %v, want sandbox", request.RequiredCapabilities)
			}
			spec, err := sandbox.SessionSpec(sandbox.Options{
				Image: "levier-react:test",
				RunID: r.RunID,
			})
			if err != nil {
				return err
			}
			id, err := provider.Launch(ctx, spec)
			if err != nil {
				return err
			}
			// Simulate the launched container's daemon connecting.
			hub.mu.Lock()
			hub.daemonID = "daemon-" + id
			hub.mu.Unlock()
			return nil
		},
	})

	err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{})
	if !isDispatchDeferred(err) {
		t.Fatalf("Handle() error = %v, want a retryable dispatch deferral", err)
	}
	if provider.launchCalls != 1 {
		t.Fatalf("provider Launch calls = %d, want one", provider.launchCalls)
	}

	// Dispatch handed the provider the session spec, not a hand-built container.
	launched := provider.lastSpec
	if launched.Image != "levier-react:test" {
		t.Fatalf("launched image = %q, want levier-react:test", launched.Image)
	}
	if got := launched.Env[sandbox.EnvSessionStore]; got != sandbox.SessionStoreFile {
		t.Fatalf("%s = %q, want %q", sandbox.EnvSessionStore, got, sandbox.SessionStoreFile)
	}
	if got := launched.Labels[sandbox.LabelRun]; got != "run-1" {
		t.Fatalf("%s = %q, want run-1", sandbox.LabelRun, got)
	}
	if err := launched.Validate(); err != nil {
		t.Fatalf("launched spec is invalid: %v", err)
	}

	// Inspect reports the launched container as running.
	instance, err := provider.Inspect(context.Background(), provider.lastID)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if !instance.Running() {
		t.Fatalf("Inspect() status = %q, want running", instance.Status)
	}

	// The now-connected daemon is eligible; the retry dispatches to it.
	daemonID := "daemon-" + provider.lastID
	hub.onSend = func(env *runtimev1.Envelope) {
		go ctrl.HandleEnvelope(daemonID, &runtimev1.Envelope{
			CorrelationId: env.GetMsgId(),
			Payload: &runtimev1.Envelope_TaskAck{
				TaskAck: &runtimev1.TaskAck{Accepted: true},
			},
		})
	}
	if err := ctrl.Handle(context.Background(), testTask(), workflow.Lease{}); err != nil {
		t.Fatalf("second Handle() error = %v", err)
	}
	if runs.assignCalls != 1 || len(hub.sent) != 1 {
		t.Fatalf("assigned=%d sent=%d, want one dispatch once the sandbox is ready", runs.assignCalls, len(hub.sent))
	}
	if provider.launchCalls != 1 {
		t.Fatalf("provider Launch calls = %d after dispatch, want still one", provider.launchCalls)
	}

	// Stop is idempotent and removes the instance.
	if err := provider.Stop(context.Background(), provider.lastID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, err := provider.Inspect(context.Background(), provider.lastID); err != sandbox.ErrNotFound {
		t.Fatalf("Inspect() after Stop error = %v, want ErrNotFound", err)
	}
}

type fakeSandboxProvider struct {
	launchCalls int
	lastSpec    sandbox.Spec
	lastID      string
	seq         int
	instances   map[string]sandbox.Instance
}

func (f *fakeSandboxProvider) Launch(_ context.Context, spec sandbox.Spec) (string, error) {
	f.launchCalls++
	f.lastSpec = spec
	f.seq++
	id := fmt.Sprintf("container-%d", f.seq)
	f.lastID = id
	if f.instances == nil {
		f.instances = make(map[string]sandbox.Instance)
	}
	f.instances[id] = sandbox.Instance{ID: id, Status: sandbox.StatusRunning}
	return id, nil
}

func (f *fakeSandboxProvider) Stop(_ context.Context, id string) error {
	delete(f.instances, id)
	return nil
}

func (f *fakeSandboxProvider) Inspect(_ context.Context, id string) (sandbox.Instance, error) {
	instance, ok := f.instances[id]
	if !ok {
		return sandbox.Instance{}, sandbox.ErrNotFound
	}
	return instance, nil
}

var _ ports.SandboxProvider = (*fakeSandboxProvider)(nil)
