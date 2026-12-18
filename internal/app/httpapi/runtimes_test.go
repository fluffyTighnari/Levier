// Levier — internal/app/httpapi
//
// Canonical Runtime API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/ops/runtimecontainer"
	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

type fakeCanonicalRuntimeStore struct {
	runtimes map[string]runtimestore.Runtime
}

func newFakeCanonicalRuntimeStore() *fakeCanonicalRuntimeStore {
	return &fakeCanonicalRuntimeStore{runtimes: map[string]runtimestore.Runtime{}}
}

func (f *fakeCanonicalRuntimeStore) CreateRuntime(_ context.Context, input runtimestore.CreateRuntimeInput) (runtimestore.Runtime, error) {
	name := strings.ToLower(strings.TrimSpace(input.Name))
	if name == "" || strings.Contains(name, " ") {
		return runtimestore.Runtime{}, runtimestore.ErrInvalidRuntime
	}
	for existing := range f.runtimes {
		if strings.EqualFold(existing, name) {
			return runtimestore.Runtime{}, runtimestore.ErrRuntimeExists
		}
	}
	now := time.Now().UTC()
	runtime := runtimestore.Runtime{
		RuntimeName:       name,
		DisplayName:       defaultTestString(input.DisplayName, name),
		Description:       input.Description,
		SourceKind:        defaultTestString(input.SourceKind, runtimestore.SourceManaged),
		ExecutionKind:     defaultTestString(input.ExecutionKind, runtimestore.ExecutionRunner),
		Editable:          input.Editable == nil || *input.Editable,
		Entrypoint:        defaultTestString(input.Entrypoint, "runtime.py"),
		Labels:            map[string]string{},
		WorkspaceKind:     defaultTestString(input.WorkspaceKind, runtimestore.WorkspaceManagedRoot),
		WorkspaceStatus:   "ready",
		MaxConcurrentRuns: input.MaxConcurrentRuns,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	f.runtimes[name] = runtime
	return runtime, nil
}

func (f *fakeCanonicalRuntimeStore) EnsureObservedRuntime(_ context.Context, name string) (runtimestore.Runtime, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	for existing, runtime := range f.runtimes {
		if strings.EqualFold(existing, name) {
			return runtime, nil
		}
	}
	now := time.Now().UTC()
	runtime := runtimestore.Runtime{
		RuntimeName: name, DisplayName: name,
		SourceKind: runtimestore.SourceExternal, ExecutionKind: runtimestore.ExecutionRunner,
		Editable: false, Entrypoint: "runtime.py",
		WorkspaceKind: runtimestore.WorkspaceRunnerPath, WorkspaceStatus: "missing",
		Labels: map[string]string{}, CreatedAt: now, UpdatedAt: now,
	}
	f.runtimes[name] = runtime
	return runtime, nil
}

func (f *fakeCanonicalRuntimeStore) AdoptRuntime(_ context.Context, input runtimestore.AdoptRuntimeInput) (runtimestore.Runtime, error) {
	for existing, runtime := range f.runtimes {
		if !strings.EqualFold(existing, input.Name) {
			continue
		}
		runtime.DisplayName = defaultTestString(input.DisplayName, runtime.DisplayName)
		runtime.Description = input.Description
		runtime.SourceKind = runtimestore.SourceExternal
		runtime.ExecutionKind = defaultTestString(input.ExecutionKind, runtimestore.ExecutionRunner)
		runtime.Editable = true
		runtime.WorkspaceKind = runtimestore.WorkspaceManagedRoot
		runtime.WorkspaceStatus = "ready"
		runtime.UpdatedAt = time.Now().UTC()
		f.runtimes[existing] = runtime
		return runtime, nil
	}
	return runtimestore.Runtime{}, runtimestore.ErrRuntimeNotFound
}

func (f *fakeCanonicalRuntimeStore) ListRuntimes(context.Context) ([]runtimestore.Runtime, error) {
	result := make([]runtimestore.Runtime, 0, len(f.runtimes))
	for _, runtime := range f.runtimes {
		result = append(result, runtime)
	}
	return result, nil
}

func (f *fakeCanonicalRuntimeStore) GetRuntime(_ context.Context, name string) (runtimestore.Runtime, error) {
	for existing, runtime := range f.runtimes {
		if strings.EqualFold(existing, strings.TrimSpace(name)) {
			return runtime, nil
		}
	}
	return runtimestore.Runtime{}, runtimestore.ErrRuntimeNotFound
}

func (f *fakeCanonicalRuntimeStore) UpdateRuntime(_ context.Context, name string, input runtimestore.UpdateRuntimeInput) (runtimestore.Runtime, error) {
	for existing, runtime := range f.runtimes {
		if !strings.EqualFold(existing, strings.TrimSpace(name)) {
			continue
		}
		if input.DisplayName != nil {
			runtime.DisplayName = *input.DisplayName
		}
		if input.Description != nil {
			runtime.Description = *input.Description
		}
		if input.MaxConcurrentRuns != nil {
			runtime.MaxConcurrentRuns = *input.MaxConcurrentRuns
		}
		if input.Labels != nil {
			runtime.Labels = input.Labels
		}
		runtime.UpdatedAt = time.Now().UTC()
		f.runtimes[existing] = runtime
		return runtime, nil
	}
	return runtimestore.Runtime{}, runtimestore.ErrRuntimeNotFound
}

func (f *fakeCanonicalRuntimeStore) DeleteRuntime(_ context.Context, name string) error {
	for existing := range f.runtimes {
		if strings.EqualFold(existing, strings.TrimSpace(name)) {
			delete(f.runtimes, existing)
			return nil
		}
	}
	return runtimestore.ErrRuntimeNotFound
}

func (f *fakeCanonicalRuntimeStore) SetActiveRevision(_ context.Context, name, revisionID string) error {
	for existing, runtime := range f.runtimes {
		if strings.EqualFold(existing, strings.TrimSpace(name)) {
			runtime.ActiveRevisionID = revisionID
			runtime.UpdatedAt = time.Now().UTC()
			f.runtimes[existing] = runtime
			return nil
		}
	}
	return runtimestore.ErrRuntimeNotFound
}

type fakeRuntimeAssistant struct {
	suggestion assistant.Suggestion
	err        error
}

func (f fakeRuntimeAssistant) SuggestRuntime(context.Context, string, string) (assistant.Suggestion, error) {
	return f.suggestion, f.err
}

func (f fakeRuntimeAssistant) ExplainRun(context.Context, assistant.ExplainInput) (assistant.Explanation, error) {
	return assistant.Explanation{}, f.err
}

func defaultTestString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func newRuntimeAPITestServer(t *testing.T, withAssistant bool) (*httptest.Server, *fakeCanonicalRuntimeStore, *fakeRevisionStore, *workspace.Manager) {
	t.Helper()
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	runtimes := newFakeCanonicalRuntimeStore()
	revisions := &fakeRevisionStore{}
	cfg := Config{
		AdminToken: "admin-token",
		Workspace:  manager,
		Revisions:  revisions,
		Runtimes:   runtimes,
	}
	if withAssistant {
		cfg.Assistant = fakeRuntimeAssistant{suggestion: assistant.Suggestion{
			Content:  "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    await ctx.reply('hello')\n    return 'completed'\n",
			Provider: "openai",
			Model:    "test-model",
		}}
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, cfg)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, runtimes, revisions, manager
}

func TestAdminRuntimeRegister(t *testing.T) {
	httpServer, runtimes, _, _ := newRuntimeAPITestServer(t, false)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/register", "admin-token",
		[]byte(`{"name":" Host1 "}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register status = %d", resp.StatusCode)
	}
	var registered runtimestore.Runtime
	if err := json.NewDecoder(resp.Body).Decode(&registered); err != nil {
		t.Fatalf("decode registered: %v", err)
	}
	resp.Body.Close()
	if registered.RuntimeName != "host1" || registered.SourceKind != runtimestore.SourceExternal ||
		registered.Editable || registered.WorkspaceKind != runtimestore.WorkspaceRunnerPath ||
		registered.WorkspaceStatus != "missing" {
		t.Fatalf("registered = %+v", registered)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/register", "admin-token",
		[]byte(`{"name":"host1"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("repeat register status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if len(runtimes.runtimes) != 1 {
		t.Fatalf("runtimes = %+v", runtimes.runtimes)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/register", "admin-token",
		[]byte(`{"name":""}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("blank register status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeAPI(t *testing.T) {
	httpServer, runtimes, revisions, manager := newRuntimeAPITestServer(t, true)

	resp := request(t, http.MethodGet, httpServer.URL+"/admin/runtimes", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	var list AdminRuntimeListResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	resp.Body.Close()
	if len(list.Runtimes) != 0 {
		t.Fatalf("initial runtimes = %+v", list.Runtimes)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes", "admin-token",
		[]byte(`{"name":"demo","description":"canonical runtime"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	var created runtimestore.Runtime
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	resp.Body.Close()
	if created.RuntimeName != "demo" || created.ActiveRevisionID == "" || created.WorkspaceKind != runtimestore.WorkspaceManagedRoot {
		t.Fatalf("created = %+v", created)
	}
	file, err := manager.ReadFile("demo", "runtime.py")
	if err != nil || !strings.Contains(file.Content, "async def run") {
		t.Fatalf("starter file = %+v, %v", file, err)
	}
	if !strings.Contains(file.Content, "capabilities") {
		t.Fatalf("starter file is missing capability hint: %q", file.Content)
	}
	guide, err := manager.ReadFile("demo", "RUNTIME_GUIDE.md")
	if err != nil || !strings.Contains(guide.Content, "能力（Capabilities）") || !strings.Contains(guide.Content, "levier_runtime.llm") {
		t.Fatalf("starter guide = %+v, %v", guide, err)
	}
	history, err := revisions.ListRuntimeRevisions(context.Background(), "demo", 10)
	if err != nil || len(history) != 1 || history[0].Status != "active" {
		t.Fatalf("initial revision = %+v, %v", history, err)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes", "admin-token",
		[]byte(`{"name":"DEMO"}`))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if len(runtimes.runtimes) != 1 {
		t.Fatalf("runtimes = %+v", runtimes.runtimes)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/DEMO", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPut,
		httpServer.URL+"/admin/runtimes/demo/workspace/file?path=runtime.py", "admin-token",
		[]byte(`{"content":"print('edited')\n","base_hash":"`+file.Hash+`"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put file status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/demo/assist", "admin-token",
		[]byte(`{"instruction":"reply hello"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("assist status = %d", resp.StatusCode)
	}
	var proposal AdminRuntimeAssistResponse
	if err := json.NewDecoder(resp.Body).Decode(&proposal); err != nil {
		t.Fatalf("decode assist: %v", err)
	}
	resp.Body.Close()
	if proposal.Path != "runtime.py" || proposal.Diff == "" || proposal.Provider != "openai" {
		t.Fatalf("proposal = %+v", proposal)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/demo/revisions", "admin-token",
		[]byte(`{"message":"edited"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create revision status = %d", resp.StatusCode)
	}
	var revision AdminRuntimeRevisionView
	if err := json.NewDecoder(resp.Body).Decode(&revision); err != nil {
		t.Fatalf("decode revision: %v", err)
	}
	resp.Body.Close()
	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/demo/revisions/"+revision.RevisionID+"/apply", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	current, _ := runtimes.GetRuntime(context.Background(), "demo")
	if current.ActiveRevisionID != revision.RevisionID {
		t.Fatalf("canonical active revision = %q, want %q", current.ActiveRevisionID, revision.RevisionID)
	}

	resp = request(t, http.MethodDelete, httpServer.URL+"/admin/runtimes/demo", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if _, err := manager.ReadFile("demo", "runtime.py"); err == nil {
		t.Fatal("workspace still readable after delete")
	}
}

type fakeRuntimeContainerManager struct {
	status          runtimecontainer.Status
	logs            string
	ensured         int
	stopped         int
	workspaceScript string
	workspaceOutput string
	workspaceExit   int
}

func (f *fakeRuntimeContainerManager) Enabled() bool { return true }

func (f *fakeRuntimeContainerManager) Ensure(context.Context, runtimestore.Runtime) (runtimecontainer.Status, error) {
	f.ensured++
	return f.status, nil
}

func (f *fakeRuntimeContainerManager) Stop(context.Context, string) error {
	f.stopped++
	return nil
}

func (f *fakeRuntimeContainerManager) Restart(context.Context, runtimestore.Runtime) (runtimecontainer.Status, error) {
	return f.status, nil
}

func (f *fakeRuntimeContainerManager) Status(context.Context, string) (runtimecontainer.Status, error) {
	return f.status, nil
}

func (f *fakeRuntimeContainerManager) Logs(context.Context, string, int) (string, error) {
	return f.logs, nil
}

func (f *fakeRuntimeContainerManager) EnsureWorkspace(context.Context, runtimestore.Runtime) (runtimecontainer.Status, error) {
	return f.status, nil
}

func (f *fakeRuntimeContainerManager) RunWorkspaceCommand(_ context.Context, _ runtimestore.Runtime, script string, _ time.Duration) (runtimecontainer.WorkspaceCommandResult, error) {
	f.workspaceScript = script
	return runtimecontainer.WorkspaceCommandResult{Output: f.workspaceOutput, ExitCode: f.workspaceExit}, nil
}

func (f *fakeRuntimeContainerManager) Terminal(context.Context, runtimestore.Runtime, int, int) (runtimecontainer.TerminalSession, error) {
	return nil, nil
}

func (f *fakeRuntimeContainerManager) TouchWorkspace(context.Context, string) error {
	return nil
}

func (f *fakeRuntimeContainerManager) StopWorkspace(context.Context, string) error {
	return nil
}

func TestRuntimeAdoptAndClone(t *testing.T) {
	httpServer, _, _, manager := newRuntimeAPITestServer(t, false)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/adopt", "admin-token",
		[]byte(`{"name":"external1","description":"observed runtime"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("adopt status = %d", resp.StatusCode)
	}
	var adopted runtimestore.Runtime
	if err := json.NewDecoder(resp.Body).Decode(&adopted); err != nil {
		t.Fatalf("decode adopted: %v", err)
	}
	resp.Body.Close()
	if !adopted.Editable || adopted.SourceKind != runtimestore.SourceExternal {
		t.Fatalf("adopted = %+v", adopted)
	}
	if _, err := manager.ReadFile("external1", "runtime.py"); !errors.Is(err, workspace.ErrFileNotFound) {
		t.Fatalf("adopted workspace should be empty, err = %v", err)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes", "admin-token",
		[]byte(`{"name":"source"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("source create status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/source/clone", "admin-token",
		[]byte(`{"new_name":"source-copy"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("clone status = %d", resp.StatusCode)
	}
	var cloned runtimestore.Runtime
	if err := json.NewDecoder(resp.Body).Decode(&cloned); err != nil {
		t.Fatalf("decode cloned: %v", err)
	}
	resp.Body.Close()
	if cloned.RuntimeName != "source-copy" || cloned.ActiveRevisionID == "" {
		t.Fatalf("cloned = %+v", cloned)
	}
	file, err := manager.ReadFile("source-copy", "runtime.py")
	if err != nil || !strings.Contains(file.Content, "async def run") {
		t.Fatalf("cloned file = %+v, %v", file, err)
	}
}

func TestRuntimeImportAPI(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatalf("mkdir source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source, "runtime.py"), []byte("print('imported')\n"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:         "admin-token",
		Workspace:          manager,
		Revisions:          &fakeRevisionStore{},
		Runtimes:           newFakeCanonicalRuntimeStore(),
		RuntimeImportRoots: []string{root},
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	body, _ := json.Marshal(map[string]string{
		"name": "imported", "source_path": source, "description": "imported runtime",
	})
	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/import", "admin-token", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("import status = %d", resp.StatusCode)
	}
	var imported AdminRuntimeImportResponse
	if err := json.NewDecoder(resp.Body).Decode(&imported); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	resp.Body.Close()
	if imported.Runtime.RuntimeName != "imported" || imported.Runtime.ActiveRevisionID == "" ||
		imported.ImportedFiles != 1 || imported.SkippedFiles != 0 {
		t.Fatalf("imported = %+v", imported)
	}
	file, err := manager.ReadFile("imported", "runtime.py")
	if err != nil || file.Content != "print('imported')\n" {
		t.Fatalf("imported file = %+v, %v", file, err)
	}

	outside, _ := json.Marshal(map[string]string{
		"name": "outside", "source_path": t.TempDir(),
	})
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/import", "admin-token", outside)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("outside import status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeImportRequiresRoots(t *testing.T) {
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Workspace:  manager,
		Revisions:  &fakeRevisionStore{},
		Runtimes:   newFakeCanonicalRuntimeStore(),
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/import", "admin-token",
		[]byte(`{"name":"demo","source_path":"/tmp/demo"}`))
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("import without roots status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeContainerAPI(t *testing.T) {
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	runtimes := newFakeCanonicalRuntimeStore()
	revisions := &fakeRevisionStore{}
	containers := &fakeRuntimeContainerManager{
		status: runtimecontainer.Status{
			RuntimeName: "demo", ContainerID: "container-1", State: "running", Running: true, Revision: "rev-1",
		},
		logs: "runtime started\n",
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken:        "admin-token",
		Workspace:         manager,
		Revisions:         revisions,
		Runtimes:          runtimes,
		RuntimeContainers: containers,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtimes", "admin-token",
		[]byte(`{"name":"demo"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	var created runtimestore.Runtime
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	resp.Body.Close()
	if created.ExecutionKind != runtimestore.ExecutionContainer || containers.ensured != 1 {
		t.Fatalf("created = %+v, ensured = %d", created, containers.ensured)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/demo/container", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status code = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/demo/container/restart", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/demo/container/logs", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logs status = %d", resp.StatusCode)
	}
	var logs map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&logs); err != nil {
		t.Fatalf("decode logs: %v", err)
	}
	resp.Body.Close()
	if logs["logs"] != "runtime started\n" {
		t.Fatalf("logs = %+v", logs)
	}
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/demo/container/stop", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stop status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if containers.stopped != 1 {
		t.Fatalf("stopped = %d", containers.stopped)
	}
}
