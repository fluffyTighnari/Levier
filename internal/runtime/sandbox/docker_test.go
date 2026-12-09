// Levier — internal/runtime/sandbox
//
// Docker Engine API client tests: create/start, remove, inspect, error mapping.
//
// Copyright 2026 The Levier Authors.
package sandbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/fluffyTighnari/levier/internal/runtime/ports"
	"github.com/fluffyTighnari/levier/internal/runtime/sandbox"
)

var _ ports.SandboxProvider = (*sandbox.DockerProvider)(nil)

type recordedCall struct {
	method string
	path   string
	query  string
}

type createBody struct {
	Image      string            `json:"Image"`
	User       string            `json:"User"`
	WorkingDir string            `json:"WorkingDir"`
	Env        []string          `json:"Env"`
	Labels     map[string]string `json:"Labels"`
	Entrypoint []string          `json:"Entrypoint"`
	Cmd        []string          `json:"Cmd"`
	HostConfig struct {
		Memory         int64             `json:"Memory"`
		NanoCpus       int64             `json:"NanoCpus"`
		PidsLimit      int64             `json:"PidsLimit"`
		ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
		Tmpfs          map[string]string `json:"Tmpfs"`
		Mounts         []struct {
			Type   string `json:"Type"`
			Source string `json:"Source"`
			Target string `json:"Target"`
		} `json:"Mounts"`
		NetworkMode string   `json:"NetworkMode"`
		CapDrop     []string `json:"CapDrop"`
		CapAdd      []string `json:"CapAdd"`
		SecurityOpt []string `json:"SecurityOpt"`
		IpcMode     string   `json:"IpcMode"`
	} `json:"HostConfig"`
}

type fakeEngine struct {
	mu           sync.Mutex
	calls        []recordedCall
	created      createBody
	initCreated  createBody
	initExitCode int
	exists       bool
	running      bool
}

func (f *fakeEngine) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, recordedCall{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery})
}

func (f *fakeEngine) callsSnapshot() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedCall(nil), f.calls...)
}

func (f *fakeEngine) handler(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44","MinAPIVersion":"1.24"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/create":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read create body: %v", err)
			}
			var created createBody
			if err := json.Unmarshal(body, &created); err != nil {
				t.Errorf("decode create body: %v", err)
			}
			f.mu.Lock()
			if len(created.Entrypoint) > 0 {
				f.initCreated = created
				f.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"Id":"init-1","Warnings":[]}`))
				return
			}
			f.created = created
			f.exists = true
			f.running = false
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"cid-1","Warnings":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/init-1/start":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/init-1/wait":
			f.mu.Lock()
			status := f.initExitCode
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]int{"StatusCode": status})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1.44/containers/init-1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/cid-1/start":
			f.mu.Lock()
			f.running = true
			f.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1.44/containers/cid-1/json":
			f.mu.Lock()
			exists, running := f.exists, f.running
			f.mu.Unlock()
			if !exists {
				writeDockerError(w, http.StatusNotFound, "No such container: cid-1")
				return
			}
			status := "exited"
			if running {
				status = "running"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":    "cid-1",
				"State": map[string]any{"Status": status, "Running": running},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1.44/containers/cid-1":
			f.mu.Lock()
			existed := f.exists
			f.exists = false
			f.running = false
			f.mu.Unlock()
			if !existed {
				writeDockerError(w, http.StatusNotFound, "No such container: cid-1")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected docker request %s %s", r.Method, r.URL.Path)
			writeDockerError(w, http.StatusNotFound, "unexpected")
		}
	})
}

func writeDockerError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

func newSessionSpec(t *testing.T, image string) sandbox.Spec {
	t.Helper()
	spec, err := sandbox.SessionSpec(sandbox.Options{
		Image:     image,
		RunID:     "run-1",
		SessionID: "session-1",
		Env:       map[string]string{"LEVIER_DAEMON_ID": "sandbox-run-1"},
	})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	return spec
}

func newVolumeLessSpec(t *testing.T, image string) sandbox.Spec {
	t.Helper()
	spec := newSessionSpec(t, image)
	spec.Mounts = nil
	return spec
}

func TestDockerProviderLaunchStartsAndStopRemoves(t *testing.T) {
	engine := &fakeEngine{}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}

	spec := newSessionSpec(t, "levier-react:1.4.2")
	id, err := provider.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if id != "cid-1" {
		t.Fatalf("Launch() id = %q, want cid-1", id)
	}

	engine.mu.Lock()
	created := engine.created
	engine.mu.Unlock()

	if created.Image != "levier-react:1.4.2" {
		t.Errorf("create Image = %q", created.Image)
	}
	if !contains(created.Env, "LEVIER_SESSION_STORE=file") {
		t.Errorf("create Env = %v, want file session store", created.Env)
	}
	if !contains(created.Env, "LEVIER_SESSION_PATH=/sessions") {
		t.Errorf("create Env = %v, want /sessions session path", created.Env)
	}
	if !contains(created.Env, "LEVIER_DAEMON_ID=sandbox-run-1") {
		t.Errorf("create Env = %v, want daemon wiring", created.Env)
	}
	if len(created.HostConfig.Mounts) != 1 || created.HostConfig.Mounts[0].Type != "volume" ||
		created.HostConfig.Mounts[0].Source != sandbox.SessionVolume || created.HostConfig.Mounts[0].Target != sandbox.SessionPath {
		t.Errorf("create HostConfig.Mounts = %+v, want the durable session volume", created.HostConfig.Mounts)
	}
	if created.Labels[sandbox.LabelRun] != "run-1" || created.Labels[sandbox.LabelSession] != "session-1" {
		t.Errorf("create Labels = %v, want run/session labels", created.Labels)
	}
	if created.HostConfig.Memory != sandbox.DefaultMemoryBytes ||
		created.HostConfig.NanoCpus != sandbox.DefaultNanoCPUs ||
		created.HostConfig.PidsLimit != sandbox.DefaultPIDsLimit {
		t.Errorf("create HostConfig = %+v, want defaults", created.HostConfig)
	}
	if created.User != sandbox.DefaultUser {
		t.Errorf("create User = %q, want non-root %q", created.User, sandbox.DefaultUser)
	}
	if created.WorkingDir != sandbox.WorkspacePath {
		t.Errorf("create WorkingDir = %q, want %q", created.WorkingDir, sandbox.WorkspacePath)
	}
	if !created.HostConfig.ReadonlyRootfs {
		t.Error("create ReadonlyRootfs = false, want a read-only root filesystem")
	}
	if _, ok := created.HostConfig.Tmpfs[sandbox.WorkspacePath]; !ok {
		t.Errorf("create Tmpfs = %v, want a %s workspace", created.HostConfig.Tmpfs, sandbox.WorkspacePath)
	}
	if created.HostConfig.NetworkMode != sandbox.NetworkNone {
		t.Errorf("create NetworkMode = %q, want %q", created.HostConfig.NetworkMode, sandbox.NetworkNone)
	}

	instance, err := provider.Inspect(context.Background(), id)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if !instance.Running() || instance.ID != "cid-1" {
		t.Fatalf("Inspect() = %+v, want running cid-1", instance)
	}

	if err := provider.Stop(context.Background(), id); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, err := provider.Inspect(context.Background(), id); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("Inspect() after Stop error = %v, want ErrNotFound", err)
	}

	calls := engine.callsSnapshot()
	if len(calls) != 10 {
		t.Fatalf("calls = %+v, want version/init create/start/wait/delete/create/start/inspect/delete/inspect", calls)
	}
	if calls[0].method != http.MethodGet || calls[0].path != "/version" {
		t.Errorf("first call = %+v, want the one-time version probe", calls[0])
	}
	if calls[1].method != http.MethodPost || calls[1].path != "/v1.44/containers/create" {
		t.Errorf("init create call = %+v, want the session initializer", calls[1])
	}
	if calls[2].path != "/v1.44/containers/init-1/start" ||
		calls[3].path != "/v1.44/containers/init-1/wait" ||
		calls[4].path != "/v1.44/containers/init-1" {
		t.Errorf("init lifecycle = %+v, want start/wait/delete", calls[1:5])
	}
	if calls[5].method != http.MethodPost || calls[5].path != "/v1.44/containers/create" {
		t.Errorf("create call = %+v, want create", calls[5])
	}
	if calls[6].path != "/v1.44/containers/cid-1/start" {
		t.Errorf("start call = %+v, want start", calls[6])
	}
	if calls[8].method != http.MethodDelete || calls[8].query != "force=true" {
		t.Errorf("delete call = %+v, want force remove", calls[8])
	}
}

func TestDockerProviderChownsSessionVolumeBeforeLaunch(t *testing.T) {
	engine := &fakeEngine{}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	if _, err := provider.Launch(context.Background(), newSessionSpec(t, "levier-react:1.4.2")); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}

	engine.mu.Lock()
	initCreated := engine.initCreated
	mainCreated := engine.created
	engine.mu.Unlock()

	if initCreated.User != sandbox.InitUser {
		t.Errorf("init User = %q, want %q", initCreated.User, sandbox.InitUser)
	}
	if len(initCreated.Entrypoint) != 5 ||
		initCreated.Entrypoint[0] != "/bin/sh" ||
		initCreated.Entrypoint[1] != "-c" ||
		initCreated.Entrypoint[3] != sandbox.DefaultUser ||
		initCreated.Entrypoint[4] != sandbox.SessionPath {
		t.Errorf("init Entrypoint = %v, want a chown of %s to %s", initCreated.Entrypoint, sandbox.SessionPath, sandbox.DefaultUser)
	}
	if len(initCreated.HostConfig.Mounts) != 1 ||
		initCreated.HostConfig.Mounts[0].Source != sandbox.SessionVolume ||
		initCreated.HostConfig.Mounts[0].Target != sandbox.SessionPath {
		t.Errorf("init HostConfig.Mounts = %+v, want the session volume", initCreated.HostConfig.Mounts)
	}
	if !initCreated.HostConfig.ReadonlyRootfs || initCreated.HostConfig.NetworkMode != sandbox.NetworkNone {
		t.Errorf("init HostConfig = %+v, want read-only rootfs and no network", initCreated.HostConfig)
	}
	if initCreated.Labels[sandbox.LabelManaged] != sandbox.ManagedSandbox ||
		initCreated.Labels[sandbox.LabelRun] != "run-1" ||
		initCreated.Labels[sandbox.LabelSession] != "session-1" {
		t.Errorf("init Labels = %v, want managed run/session labels so a crashed init can be reaped", initCreated.Labels)
	}
	if mainCreated.User != sandbox.DefaultUser {
		t.Errorf("runtime User = %q, want non-root %q", mainCreated.User, sandbox.DefaultUser)
	}
	if len(mainCreated.Entrypoint) != 0 {
		t.Errorf("runtime Entrypoint = %v, want the image entrypoint", mainCreated.Entrypoint)
	}
}

func TestDockerProviderAbortsLaunchWhenSessionInitFails(t *testing.T) {
	engine := &fakeEngine{initExitCode: 1}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	_, err = provider.Launch(context.Background(), newSessionSpec(t, "image"))
	if err == nil || !strings.Contains(err.Error(), "init exited with status 1") {
		t.Fatalf("Launch() error = %v, want the init failure", err)
	}

	engine.mu.Lock()
	created := engine.created
	exists := engine.exists
	engine.mu.Unlock()
	if exists || created.Image != "" {
		t.Fatalf("Launch() created the runtime after a failed init: %+v", created)
	}
}

func TestDockerProviderAppliesDefaultResourcesToDirectSpec(t *testing.T) {
	engine := &fakeEngine{}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}

	spec := sandbox.Spec{
		Image: "levier-react:1.4.2",
		Env: map[string]string{
			sandbox.EnvSessionStore: sandbox.SessionStoreFile,
			sandbox.EnvSessionPath:  sandbox.SessionPath,
		},
		Mounts: []sandbox.Mount{{Type: "volume", Source: sandbox.SessionVolume, Target: sandbox.SessionPath}},
	}
	if _, err := provider.Launch(context.Background(), spec); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}

	engine.mu.Lock()
	created := engine.created
	engine.mu.Unlock()
	if created.HostConfig.Memory != sandbox.DefaultMemoryBytes ||
		created.HostConfig.NanoCpus != sandbox.DefaultNanoCPUs ||
		created.HostConfig.PidsLimit != sandbox.DefaultPIDsLimit {
		t.Errorf("create HostConfig = %+v, want defaults even for a direct spec", created.HostConfig)
	}
	if created.User != sandbox.DefaultUser || !created.HostConfig.ReadonlyRootfs {
		t.Errorf("create User/ReadonlyRootfs = %q/%v, want hardening even for a direct spec", created.User, created.HostConfig.ReadonlyRootfs)
	}
	if _, ok := created.HostConfig.Tmpfs[sandbox.WorkspacePath]; !ok {
		t.Errorf("create Tmpfs = %v, want a workspace even for a direct spec", created.HostConfig.Tmpfs)
	}
	if created.HostConfig.NetworkMode != sandbox.NetworkNone {
		t.Errorf("create NetworkMode = %q, want %q even for a direct spec", created.HostConfig.NetworkMode, sandbox.NetworkNone)
	}
}

// Capability hardening (P1-2) must reach the engine: the sandbox drops all
// capabilities, refuses privilege escalation, and gets its own IPC namespace.
// The one-shot session initializer keeps only what chown needs.
func TestDockerProviderAppliesCapabilityHardening(t *testing.T) {
	engine := &fakeEngine{}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}

	spec, err := sandbox.SessionSpec(sandbox.Options{Image: "levier-react:1.4.2", RunID: "run-hardening"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	if _, err := provider.Launch(context.Background(), spec); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}

	engine.mu.Lock()
	created := engine.created
	initCreated := engine.initCreated
	engine.mu.Unlock()

	if len(created.HostConfig.CapDrop) != 1 || created.HostConfig.CapDrop[0] != sandbox.DefaultCapDrop {
		t.Errorf("create CapDrop = %v, want [%s]", created.HostConfig.CapDrop, sandbox.DefaultCapDrop)
	}
	if !contains(created.HostConfig.SecurityOpt, sandbox.DefaultSecurityOpt) {
		t.Errorf("create SecurityOpt = %v, want %s", created.HostConfig.SecurityOpt, sandbox.DefaultSecurityOpt)
	}
	if created.HostConfig.IpcMode != sandbox.DefaultIpcMode {
		t.Errorf("create IpcMode = %q, want %q", created.HostConfig.IpcMode, sandbox.DefaultIpcMode)
	}

	if !contains(initCreated.HostConfig.CapDrop, sandbox.DefaultCapDrop) {
		t.Errorf("init CapDrop = %v, want %s", initCreated.HostConfig.CapDrop, sandbox.DefaultCapDrop)
	}
	if !contains(initCreated.HostConfig.CapAdd, "CHOWN") {
		t.Errorf("init CapAdd = %v, want CHOWN for the chown initializer", initCreated.HostConfig.CapAdd)
	}
	if !contains(initCreated.HostConfig.SecurityOpt, sandbox.DefaultSecurityOpt) {
		t.Errorf("init SecurityOpt = %v, want %s", initCreated.HostConfig.SecurityOpt, sandbox.DefaultSecurityOpt)
	}
	if initCreated.HostConfig.IpcMode != sandbox.DefaultIpcMode {
		t.Errorf("init IpcMode = %q, want %q", initCreated.HostConfig.IpcMode, sandbox.DefaultIpcMode)
	}
}

// A dedicated network from the spec must reach the engine's HostConfig; that is
// what lets the container dial the gateway while remaining off the public net.
func TestDockerProviderLaunchUsesSpecifiedNetwork(t *testing.T) {
	engine := &fakeEngine{}
	server := httptest.NewServer(engine.handler(t))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}

	spec, err := sandbox.SessionSpec(sandbox.Options{
		Image: "levier-react:1.4.2",
		RunID: "run-net",
		Isolation: sandbox.Isolation{
			Network: sandbox.NetworkPolicy{Mode: "levier_sandbox", Allowlist: []string{"levier:9090"}},
		},
	})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}
	if _, err := provider.Launch(context.Background(), spec); err != nil {
		t.Fatalf("Launch() error = %v", err)
	}

	engine.mu.Lock()
	created := engine.created
	engine.mu.Unlock()
	if created.HostConfig.NetworkMode != "levier_sandbox" {
		t.Errorf("create NetworkMode = %q, want levier_sandbox", created.HostConfig.NetworkMode)
	}
}

func TestDockerProviderStopIsIdempotentOnMissingContainer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/version" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44"}`))
			return
		}
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		writeDockerError(w, http.StatusNotFound, "No such container: gone")
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	if err := provider.Stop(context.Background(), "gone"); err != nil {
		t.Fatalf("Stop() error = %v, want nil for a missing container", err)
	}
}

func TestDockerProviderLaunchCleansUpWhenStartFails(t *testing.T) {
	var mu sync.Mutex
	var removed bool
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/create":
			mu.Lock()
			creates++
			initCreate := creates == 1
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			if initCreate {
				_, _ = w.Write([]byte(`{"Id":"init-2"}`))
			} else {
				_, _ = w.Write([]byte(`{"Id":"cid-2"}`))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/init-2/start":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/init-2/wait":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"StatusCode":0}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/v1.44/containers/init-2":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.44/containers/cid-2/start":
			writeDockerError(w, http.StatusInternalServerError, "boom")
		case r.Method == http.MethodDelete && r.URL.Path == "/v1.44/containers/cid-2":
			mu.Lock()
			removed = true
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected docker request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	_, err = provider.Launch(context.Background(), newSessionSpec(t, "image"))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Launch() error = %v, want the start failure", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !removed {
		t.Fatal("Launch() did not force-remove the created container after start failed")
	}
}

func TestDockerProviderLaunchRejectsInvalidSpecBeforeCallingEngine(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/version" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44"}`))
			return
		}
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	if _, err := provider.Launch(context.Background(), sandbox.Spec{}); err == nil {
		t.Fatal("Launch() error = nil, want a spec validation error")
	}
	if called {
		t.Fatal("Launch() called the engine with an invalid spec")
	}
}

func TestDockerProviderInspectMapsExitedToStopped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/version" {
			_, _ = w.Write([]byte(`{"ApiVersion":"1.44"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Id":"cid-9","State":{"Status":"exited","Running":false}}`))
	}))
	defer server.Close()

	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: server.URL})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	instance, err := provider.Inspect(context.Background(), "cid-9")
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if instance.Running() || instance.Status != sandbox.StatusStopped || instance.ID != "cid-9" {
		t.Fatalf("Inspect() = %+v, want stopped cid-9", instance)
	}
}

func TestDockerProviderEndpointForms(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	cases := []struct {
		name    string
		host    string
		wantErr bool
	}{
		{name: "default unix socket", host: ""},
		{name: "explicit unix socket", host: "unix:///tmp/docker.sock"},
		{name: "bare socket path", host: "/tmp/docker.sock"},
		{name: "tcp endpoint", host: "tcp://127.0.0.1:2375"},
		{name: "http endpoint", host: "http://127.0.0.1:2375"},
		{name: "unix without path", host: "unix://", wantErr: true},
		{name: "tcp without address", host: "tcp://", wantErr: true},
		{name: "unsupported scheme", host: "ftp://example", wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: testCase.host})
			if testCase.wantErr && err == nil {
				t.Fatalf("NewDockerProvider(%q) error = nil, want error", testCase.host)
			}
			if !testCase.wantErr && err != nil {
				t.Fatalf("NewDockerProvider(%q) error = %v", testCase.host, err)
			}
		})
	}
}

func TestDockerProviderNegotiatesAPIVersion(t *testing.T) {
	cases := []struct {
		name          string
		serverVersion string
		override      string
		wantPath      string
		wantProbe     int
	}{
		{name: "server 1.44", serverVersion: "1.44", wantPath: "/v1.44/containers/create", wantProbe: 1},
		{name: "server 1.43", serverVersion: "1.43", wantPath: "/v1.43/containers/create", wantProbe: 1},
		{name: "invalid falls back", serverVersion: "not-a-version", wantPath: "/v1.44/containers/create", wantProbe: 1},
		{name: "newer server capped", serverVersion: "1.47", wantPath: "/v1.44/containers/create", wantProbe: 1},
		{name: "override skips probe", serverVersion: "1.44", override: "v1.43", wantPath: "/v1.43/containers/create", wantProbe: 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/version":
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]string{"ApiVersion": testCase.serverVersion})
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"Id":"cid-1"}`))
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
					w.WriteHeader(http.StatusNoContent)
				default:
					writeDockerError(w, http.StatusNotFound, "unexpected")
				}
			}))
			defer server.Close()

			provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{
				Host:       server.URL,
				APIVersion: testCase.override,
			})
			if err != nil {
				t.Fatalf("NewDockerProvider() error = %v", err)
			}
			if _, err := provider.Launch(context.Background(), newVolumeLessSpec(t, "image")); err != nil {
				t.Fatalf("Launch() error = %v", err)
			}

			mu.Lock()
			snapshot := append([]string(nil), paths...)
			mu.Unlock()
			probes := 0
			createPath := ""
			for _, path := range snapshot {
				if path == "/version" {
					probes++
				}
				if strings.HasSuffix(path, "/containers/create") {
					createPath = path
				}
			}
			if probes != testCase.wantProbe {
				t.Errorf("version probes = %d, want %d (paths=%v)", probes, testCase.wantProbe, snapshot)
			}
			if createPath != testCase.wantPath {
				t.Errorf("create path = %q, want %q (paths=%v)", createPath, testCase.wantPath, snapshot)
			}
		})
	}
}

// TestDockerProviderLiveLaunchAndStop exercises the real engine when one is
// available. Set LEVIER_DOCKER_TEST_IMAGE to a long-running image to run it.
func TestDockerProviderLiveLaunchAndStop(t *testing.T) {
	image := strings.TrimSpace(os.Getenv("LEVIER_DOCKER_TEST_IMAGE"))
	if image == "" {
		t.Skip("set LEVIER_DOCKER_TEST_IMAGE to run against a real Docker engine")
	}
	provider, err := sandbox.NewDockerProvider(sandbox.DockerConfig{Host: os.Getenv("LEVIER_DOCKER_TEST_HOST")})
	if err != nil {
		t.Fatalf("NewDockerProvider() error = %v", err)
	}
	spec, err := sandbox.SessionSpec(sandbox.Options{Image: image, RunID: "live-test"})
	if err != nil {
		t.Fatalf("SessionSpec() error = %v", err)
	}

	ctx := context.Background()
	id, err := provider.Launch(ctx, spec)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	defer func() { _ = provider.Stop(ctx, id) }()

	if _, err := provider.Inspect(ctx, id); err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if err := provider.Stop(ctx, id); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, err := provider.Inspect(ctx, id); !errors.Is(err, sandbox.ErrNotFound) {
		t.Fatalf("Inspect() after Stop error = %v, want ErrNotFound", err)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
