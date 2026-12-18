// Levier — internal/app/httpapi
//
// Runtime workspace and revision HTTP tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/workspace"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runnerstore"
)

type fakeRevisionStore struct {
	revisions []register.RuntimeRevision
	nextID    int
}

func (f *fakeRevisionStore) CreateRuntimeRevision(_ context.Context, input register.RuntimeRevisionInput) (register.RuntimeRevision, error) {
	f.nextID++
	revision := register.RuntimeRevision{
		RevisionID:  fmt.Sprintf("rev-%d", f.nextID),
		RuntimeName: input.RuntimeName,
		ParentID:    input.ParentID,
		SourceHash:  input.SourceHash,
		SourcePath:  input.SourcePath,
		Manifest:    input.Manifest,
		Message:     input.Message,
		FileCount:   input.FileCount,
		TotalBytes:  input.TotalBytes,
		Status:      register.RuntimeRevisionDraft,
		CreatedAt:   time.Now().UTC(),
		CreatedBy:   input.CreatedBy,
	}
	f.revisions = append(f.revisions, revision)
	return revision, nil
}

func (f *fakeRevisionStore) GetRuntimeRevision(_ context.Context, runtimeName, revisionID string) (register.RuntimeRevision, error) {
	for _, revision := range f.revisions {
		if revision.RuntimeName == runtimeName && revision.RevisionID == revisionID {
			return revision, nil
		}
	}
	return register.RuntimeRevision{}, register.ErrRuntimeRevisionNotFound
}

func (f *fakeRevisionStore) ListRuntimeRevisions(_ context.Context, runtimeName string, limit int) ([]register.RuntimeRevision, error) {
	result := make([]register.RuntimeRevision, 0)
	for index := len(f.revisions) - 1; index >= 0 && len(result) < limit; index-- {
		if f.revisions[index].RuntimeName == runtimeName {
			result = append(result, f.revisions[index])
		}
	}
	return result, nil
}

func (f *fakeRevisionStore) GetActiveRuntimeRevision(_ context.Context, runtimeName string) (register.RuntimeRevision, error) {
	for _, revision := range f.revisions {
		if revision.RuntimeName == runtimeName && revision.Status == register.RuntimeRevisionActive {
			return revision, nil
		}
	}
	return register.RuntimeRevision{}, register.ErrRuntimeRevisionNotFound
}

func (f *fakeRevisionStore) ActivateRuntimeRevision(_ context.Context, runtimeName, revisionID, actor string) (register.RuntimeRevision, string, error) {
	previous := ""
	found := false
	now := time.Now().UTC()
	for index := range f.revisions {
		if f.revisions[index].RuntimeName != runtimeName {
			continue
		}
		if f.revisions[index].RevisionID == revisionID {
			found = true
			continue
		}
		if f.revisions[index].Status == register.RuntimeRevisionActive {
			previous = f.revisions[index].RevisionID
			f.revisions[index].Status = register.RuntimeRevisionSuperseded
		}
	}
	if !found {
		return register.RuntimeRevision{}, "", register.ErrRuntimeRevisionNotFound
	}
	for index := range f.revisions {
		if f.revisions[index].RuntimeName == runtimeName && f.revisions[index].RevisionID == revisionID {
			f.revisions[index].Status = register.RuntimeRevisionActive
			f.revisions[index].AppliedAt = &now
			f.revisions[index].AppliedBy = actor
			return f.revisions[index], previous, nil
		}
	}
	return register.RuntimeRevision{}, "", register.ErrRuntimeRevisionNotFound
}

func newWorkspaceTestServer(t *testing.T) (*httptest.Server, *fakeRevisionStore) {
	t.Helper()
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	store := &fakeRevisionStore{}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Workspace:  manager,
		Revisions:  store,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return httpServer, store
}

func workspaceFileURL(base, runtimeName, filePath string) string {
	return base + "/admin/runtimes/" + url.PathEscape(runtimeName) + "/workspace/file?path=" + url.QueryEscape(filePath)
}

func TestRuntimeWorkspaceAndRevisions(t *testing.T) {
	httpServer, _ := newWorkspaceTestServer(t)

	resp := requestWithHeaders(t, http.MethodGet, httpServer.URL+"/admin/runtimes/echo1/workspace", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/echo1/workspace", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tree status = %d", resp.StatusCode)
	}
	var tree AdminRuntimeWorkspaceTree
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	resp.Body.Close()
	if tree.RuntimeName != "echo1" || len(tree.Files) != 0 {
		t.Fatalf("empty tree = %+v", tree)
	}

	resp = request(t, http.MethodPut, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token",
		[]byte(`{"content":"print('one')\n","base_hash":""}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("write status = %d", resp.StatusCode)
	}
	var first workspace.File
	if err := json.NewDecoder(resp.Body).Decode(&first); err != nil {
		t.Fatalf("decode write: %v", err)
	}
	resp.Body.Close()
	if first.Path != "app.py" || first.Hash == "" {
		t.Fatalf("first file = %+v", first)
	}

	resp = request(t, http.MethodPut, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token",
		[]byte(`{"content":"print('bad')\n","base_hash":""}`))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale write status = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read status = %d", resp.StatusCode)
	}
	var read workspace.File
	if err := json.NewDecoder(resp.Body).Decode(&read); err != nil {
		t.Fatalf("decode read: %v", err)
	}
	resp.Body.Close()
	if read.Content != "print('one')\n" {
		t.Fatalf("read content = %q", read.Content)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/echo1/revisions", "admin-token",
		[]byte(`{"message":"first"}`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create revision status = %d", resp.StatusCode)
	}
	var firstRevision AdminRuntimeRevisionView
	if err := json.NewDecoder(resp.Body).Decode(&firstRevision); err != nil {
		t.Fatalf("decode revision: %v", err)
	}
	resp.Body.Close()
	if firstRevision.RevisionID == "" || firstRevision.Status != register.RuntimeRevisionDraft ||
		firstRevision.FileCount != 1 || firstRevision.Message != "first" {
		t.Fatalf("first revision = %+v", firstRevision)
	}

	resp = request(t, http.MethodPut, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token",
		[]byte(fmt.Sprintf(`{"content":"print('two')\n","base_hash":%q}`, first.Hash)))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/runtimes/echo1/revisions", "admin-token", nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second revision status = %d", resp.StatusCode)
	}
	var secondRevision AdminRuntimeRevisionView
	if err := json.NewDecoder(resp.Body).Decode(&secondRevision); err != nil {
		t.Fatalf("decode second revision: %v", err)
	}
	resp.Body.Close()
	if secondRevision.ParentID != firstRevision.RevisionID {
		t.Fatalf("second parent = %q, want %q", secondRevision.ParentID, firstRevision.RevisionID)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/echo1/revisions", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list revisions status = %d", resp.StatusCode)
	}
	var listed AdminRuntimeRevisionListResponse
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatalf("decode revision list: %v", err)
	}
	resp.Body.Close()
	if len(listed.Revisions) != 2 {
		t.Fatalf("listed revisions = %+v", listed.Revisions)
	}

	resp = request(t, http.MethodGet,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+firstRevision.RevisionID+"/diff", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("diff status = %d", resp.StatusCode)
	}
	var diff AdminRuntimeRevisionDiffResponse
	if err := json.NewDecoder(resp.Body).Decode(&diff); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	resp.Body.Close()
	if len(diff.Files) != 1 || diff.Files[0].Status != "modified" || diff.Additions != 1 || diff.Deletions != 1 {
		t.Fatalf("diff = %+v", diff)
	}

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+firstRevision.RevisionID+"/apply", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status = %d", resp.StatusCode)
	}
	var applied AdminRuntimeRevisionActionResponse
	if err := json.NewDecoder(resp.Body).Decode(&applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	resp.Body.Close()
	if applied.Revision.Status != register.RuntimeRevisionActive || applied.Restarted {
		t.Fatalf("applied = %+v", applied)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/runtimes/echo1/workspace", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tree after apply status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&tree); err != nil {
		t.Fatalf("decode tree after apply: %v", err)
	}
	resp.Body.Close()
	if tree.ActiveRevisionID != firstRevision.RevisionID {
		t.Fatalf("active revision = %q", tree.ActiveRevisionID)
	}

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+secondRevision.RevisionID+"/apply", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second apply status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&applied); err != nil {
		t.Fatalf("decode second apply: %v", err)
	}
	resp.Body.Close()
	if applied.PreviousRevisionID != firstRevision.RevisionID {
		t.Fatalf("second apply previous = %q", applied.PreviousRevisionID)
	}

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+firstRevision.RevisionID+"/rollback", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&applied); err != nil {
		t.Fatalf("decode rollback: %v", err)
	}
	resp.Body.Close()
	if applied.Revision.RevisionID != firstRevision.RevisionID ||
		applied.PreviousRevisionID != secondRevision.RevisionID {
		t.Fatalf("rollback = %+v", applied)
	}
}

func TestApplyRevisionRestartRequiresApproval(t *testing.T) {
	manager, err := workspace.New(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatalf("workspace.New() error = %v", err)
	}
	first, err := manager.WriteFile("echo1", "version.txt", "one\n", "")
	if err != nil {
		t.Fatalf("WriteFile(one) error = %v", err)
	}
	one, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(one) error = %v", err)
	}
	if _, err := manager.WriteFile("echo1", "version.txt", "two\n", first.Hash); err != nil {
		t.Fatalf("WriteFile(two) error = %v", err)
	}
	two, err := manager.Snapshot("echo1")
	if err != nil {
		t.Fatalf("Snapshot(two) error = %v", err)
	}

	revisions := &fakeRevisionStore{}
	revOne, err := revisions.CreateRuntimeRevision(context.Background(), register.RuntimeRevisionInput{
		RuntimeName: "echo1", SourceHash: one.Hash, SourcePath: one.Path,
	})
	if err != nil {
		t.Fatalf("create rev one: %v", err)
	}
	revTwo, err := revisions.CreateRuntimeRevision(context.Background(), register.RuntimeRevisionInput{
		RuntimeName: "echo1", SourceHash: two.Hash, SourcePath: two.Path, ParentID: revOne.RevisionID,
	})
	if err != nil {
		t.Fatalf("create rev two: %v", err)
	}
	runners := &fakeRunnerStore{
		runner: runnerstore.Runner{RunnerID: "runner-1", Status: runnerstore.StatusOnline, Online: true},
		processes: []runnerstore.ManagedProcess{{
			ProcessID: "proc-1", RunnerID: "runner-1", Kind: "runtime",
			Name: "echo-runtime", RuntimeName: "echo1",
			DesiredState: runnerstore.DesiredStopped, ActualState: runnerstore.StateStopped,
		}},
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Workspace:  manager,
		Revisions:  revisions,
		Runners:    runners,
	})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revOne.RevisionID+"/apply?restart=true",
		"admin-token", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unapproved restart status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	if _, err := manager.ApproveRevision(revOne.RevisionID, "echo1", one.Hash, "alice"); err != nil {
		t.Fatalf("ApproveRevision() error = %v", err)
	}
	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revOne.RevisionID+"/apply?restart=true",
		"admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approved restart status = %d", resp.StatusCode)
	}
	var action AdminRuntimeRevisionActionResponse
	if err := json.NewDecoder(resp.Body).Decode(&action); err != nil {
		t.Fatalf("decode restart: %v", err)
	}
	resp.Body.Close()
	if !action.Restarted || action.Process == nil || action.Process.RestartRevisionID != revOne.RevisionID ||
		action.Process.RestartSourceHash != one.Hash {
		t.Fatalf("action = %+v", action)
	}
	if !action.Revision.Approved {
		t.Fatalf("revision approval = %+v", action.Revision)
	}

	// Rolling back to the second revision with restart issues a new restart
	// request carrying that snapshot hash. Checkout happens on the runner after
	// it stops the process.
	if _, err := manager.ApproveRevision(revTwo.RevisionID, "echo1", two.Hash, "alice"); err != nil {
		t.Fatalf("approve rev two: %v", err)
	}
	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/"+revTwo.RevisionID+"/rollback?restart=true",
		"admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback restart status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&action); err != nil {
		t.Fatalf("decode rollback restart: %v", err)
	}
	resp.Body.Close()
	if !action.Restarted || action.Process == nil || action.Process.RestartSourceHash != two.Hash {
		t.Fatalf("rollback action = %+v", action)
	}
}

func TestRuntimeWorkspaceRejectsUnsafePaths(t *testing.T) {
	httpServer, _ := newWorkspaceTestServer(t)

	for _, path := range []string{"../secret", "/etc/passwd", `C:\secret`, ".env", "node_modules/app.js"} {
		resp := request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "echo1", path), "admin-token", nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("GET %q status = %d, want 400", path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	resp := request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "../escape", "app.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsafe runtime status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "echo1", "missing.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing file status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost,
		httpServer.URL+"/admin/runtimes/echo1/revisions/missing/apply", "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing revision status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRuntimeWorkspaceDeleteFileAndDirectory(t *testing.T) {
	httpServer, _ := newWorkspaceTestServer(t)

	for path, content := range map[string]string{
		"app.py":      "print('app')\n",
		"pkg/tool.py": "print('tool')\n",
	} {
		resp := request(t, http.MethodPut, workspaceFileURL(httpServer.URL, "echo1", path), "admin-token",
			[]byte(fmt.Sprintf(`{"content":%q,"base_hash":""}`, content)))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PUT %s status = %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	resp := request(t, http.MethodDelete, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE file status = %d, want 204", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "echo1", "app.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET deleted file status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodDelete, workspaceFileURL(httpServer.URL, "echo1", "pkg"), "admin-token", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE directory without recursive status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodDelete, workspaceFileURL(httpServer.URL, "echo1", "pkg")+"&recursive=true", "admin-token", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE directory recursive status = %d, want 204", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodGet, workspaceFileURL(httpServer.URL, "echo1", "pkg/tool.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET deleted directory file status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodDelete, workspaceFileURL(httpServer.URL, "echo1", "missing.py"), "admin-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("DELETE missing status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(t, http.MethodDelete, workspaceFileURL(httpServer.URL, "echo1", "../escape"), "admin-token", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE unsafe status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
}
