// Levier — internal/app/httpapi
//
// Virtual Runtime project API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/assistant"
	"github.com/fluffyTighnari/levier/internal/ops/runtimeproject"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

type fakeRuntimeProjectStore struct {
	project runtimestore.Project
	files   map[string]runtimestore.File
}

func newFakeRuntimeProjectStore() *fakeRuntimeProjectStore {
	return &fakeRuntimeProjectStore{files: make(map[string]runtimestore.File)}
}

func (f *fakeRuntimeProjectStore) CreateProject(_ context.Context, name, displayName, description string) (runtimestore.Project, error) {
	if f.project.RuntimeName != "" {
		return runtimestore.Project{}, runtimestore.ErrProjectExists
	}
	now := time.Now().UTC()
	f.project = runtimestore.Project{
		RuntimeName: name, DisplayName: displayName, Description: description,
		Template: "python", Entrypoint: "runtime.py", FileCount: 1,
		TotalBytes: int64(len(runtimeproject.PythonTemplate)), CreatedAt: now, UpdatedAt: now,
	}
	f.files["runtime.py"] = runtimestore.File{
		Path: "runtime.py", Content: runtimeproject.PythonTemplate,
		Size: int64(len(runtimeproject.PythonTemplate)), Hash: "hash-template", UpdatedAt: now,
	}
	return f.project, nil
}

func (f *fakeRuntimeProjectStore) ListProjects(context.Context) ([]runtimestore.Project, error) {
	if f.project.RuntimeName == "" {
		return []runtimestore.Project{}, nil
	}
	return []runtimestore.Project{f.project}, nil
}

func (f *fakeRuntimeProjectStore) GetProject(_ context.Context, name string) (runtimestore.Project, error) {
	if f.project.RuntimeName != name {
		return runtimestore.Project{}, runtimestore.ErrProjectNotFound
	}
	return f.project, nil
}

func (f *fakeRuntimeProjectStore) DeleteProject(_ context.Context, name string) error {
	if f.project.RuntimeName != name {
		return runtimestore.ErrProjectNotFound
	}
	f.project = runtimestore.Project{}
	f.files = make(map[string]runtimestore.File)
	return nil
}

func (f *fakeRuntimeProjectStore) ListFiles(_ context.Context, name string) ([]runtimestore.FileInfo, error) {
	if f.project.RuntimeName != name {
		return nil, runtimestore.ErrProjectNotFound
	}
	files := make([]runtimestore.FileInfo, 0, len(f.files))
	for _, file := range f.files {
		files = append(files, runtimestore.FileInfo{
			Path: file.Path, Size: file.Size, Hash: file.Hash, UpdatedAt: file.UpdatedAt,
		})
	}
	return files, nil
}

func (f *fakeRuntimeProjectStore) GetFile(_ context.Context, name, path string) (runtimestore.File, error) {
	if f.project.RuntimeName != name {
		return runtimestore.File{}, runtimestore.ErrProjectNotFound
	}
	file, ok := f.files[path]
	if !ok {
		return runtimestore.File{}, runtimestore.ErrFileNotFound
	}
	return file, nil
}

func (f *fakeRuntimeProjectStore) PutFile(_ context.Context, name, path, content, baseHash string) (runtimestore.File, error) {
	if f.project.RuntimeName != name {
		return runtimestore.File{}, runtimestore.ErrProjectNotFound
	}
	current, exists := f.files[path]
	if baseHash == "" && exists {
		return runtimestore.File{}, runtimestore.ErrFileConflict
	}
	if baseHash != "" && (!exists || current.Hash != baseHash) {
		return runtimestore.File{}, runtimestore.ErrFileConflict
	}
	now := time.Now().UTC()
	file := runtimestore.File{Path: path, Content: content, Size: int64(len(content)), Hash: "hash-" + path, UpdatedAt: now}
	f.files[path] = file
	return file, nil
}

type fakeRuntimeAssistant struct {
	suggestion assistant.Suggestion
	err        error
}

func (f fakeRuntimeAssistant) SuggestRuntime(context.Context, string, string) (assistant.Suggestion, error) {
	return f.suggestion, f.err
}

func newRuntimeProjectTestServer(t *testing.T, withAssistant bool) (*httptest.Server, *fakeRuntimeProjectStore) {
	t.Helper()
	store := newFakeRuntimeProjectStore()
	cfg := Config{
		AdminToken:      "admin-token",
		RuntimeProjects: store,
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
	return httpServer, store
}

func TestRuntimeProjectAPI(t *testing.T) {
	httpServer, _ := newRuntimeProjectTestServer(t, true)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects", "admin-token",
		[]byte(`{"name":"demo","description":"demo runtime"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	var project runtimestore.Project
	if err := json.NewDecoder(resp.Body).Decode(&project); err != nil {
		t.Fatalf("decode project: %v", err)
	}
	resp.Body.Close()
	if project.RuntimeName != "demo" || project.FileCount != 1 {
		t.Fatalf("project = %+v", project)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-projects", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtime-projects/demo/files", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tree status = %d", resp.StatusCode)
	}
	var tree AdminRuntimeProjectTree
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	resp.Body.Close()
	if len(tree.Files) != 1 || tree.Files[0].Path != "runtime.py" {
		t.Fatalf("tree = %+v", tree)
	}

	resp = request(t, http.MethodPut,
		httpServer.URL+"/admin/runtime-projects/demo/files/file?path=runtime.py", "admin-token",
		[]byte(`{"content":"print('hello')\n","base_hash":"hash-template"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put file status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet,
		httpServer.URL+"/admin/runtime-projects/demo/files/file?path=runtime.py", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get file status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects/demo/assist", "admin-token",
		[]byte(`{"instruction":"reply hello"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("assist status = %d", resp.StatusCode)
	}
	var proposal AdminRuntimeProjectAssistResponse
	if err := json.NewDecoder(resp.Body).Decode(&proposal); err != nil {
		t.Fatalf("decode assist: %v", err)
	}
	resp.Body.Close()
	if proposal.Path != "runtime.py" || proposal.Diff == "" || proposal.Provider != "openai" {
		t.Fatalf("proposal = %+v", proposal)
	}

	resp = request(t, http.MethodDelete, httpServer.URL+"/admin/runtime-projects/demo", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeProjectAssistRequiresProvider(t *testing.T) {
	httpServer, _ := newRuntimeProjectTestServer(t, false)
	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects", "admin-token",
		[]byte(`{"name":"demo"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects/demo/assist", "admin-token",
		[]byte(`{"instruction":"reply hello"}`))
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("missing provider status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeProjectAssistRejectsEmptyInstruction(t *testing.T) {
	httpServer, _ := newRuntimeProjectTestServer(t, true)
	resp := request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects", "admin-token",
		[]byte(`{"name":"demo"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	for _, body := range []string{
		`{"instruction":"   "}`,
		`{"instruction":"` + strings.Repeat("x", 4001) + `"}`,
	} {
		resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtime-projects/demo/assist", "admin-token",
			[]byte(body))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("instruction validation status = %d", resp.StatusCode)
		}
		resp.Body.Close()
	}
}
