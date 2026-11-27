// Levier — internal/app/httpapi
//
// Minimal App HTTP API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/state/runstore"
	"github.com/fluffyTighnari/levier/internal/state/workflow"
)

type fakeStore struct {
	run           runstore.Run
	runs          map[string]runstore.Run
	idempotency   map[string]runstore.Run
	events        []runstore.Event
	sessions      map[string]runstore.Session
	sessionEvents []runstore.Event
	lastAfterA    int32
	lastAfterS    int64
	lastLimit     int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		runs:        make(map[string]runstore.Run),
		idempotency: make(map[string]runstore.Run),
		sessions:    make(map[string]runstore.Session),
	}
}

func (f *fakeStore) CreateRun(_ context.Context, run runstore.Run) (runstore.Run, error) {
	if run.IdempotencyKey != "" {
		if existing, ok := f.idempotency[run.IdempotencyKey]; ok {
			if existing.RequestHash != run.RequestHash {
				return runstore.Run{}, runstore.ErrIdempotencyConflict
			}
			return existing, nil
		}
	}
	run.CreatedAt = time.Now()
	run.UpdatedAt = run.CreatedAt
	f.runs[run.RunID] = run
	if run.IdempotencyKey != "" {
		f.idempotency[run.IdempotencyKey] = run
	}
	return run, nil
}

func (f *fakeStore) GetRun(_ context.Context, runID string) (runstore.Run, error) {
	run, ok := f.runs[runID]
	if !ok {
		return runstore.Run{}, runstore.ErrRunNotFound
	}
	return run, nil
}

func (f *fakeStore) ListEvents(_ context.Context, _ string, afterAttempt int32, afterSeq int64, limit int) ([]runstore.Event, error) {
	f.lastAfterA = afterAttempt
	f.lastAfterS = afterSeq
	f.lastLimit = limit
	result := make([]runstore.Event, 0, len(f.events))
	for _, event := range f.events {
		if int32(event.Attempt) > afterAttempt ||
			(int32(event.Attempt) == afterAttempt && event.Seq > afterSeq) {
			result = append(result, event)
		}
	}
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (f *fakeStore) GetSession(_ context.Context, sessionID string) (runstore.Session, error) {
	session, ok := f.sessions[sessionID]
	if !ok {
		return runstore.Session{}, runstore.ErrSessionNotFound
	}
	return session, nil
}

func (f *fakeStore) EnsureSession(_ context.Context, sessionID, appID, tenantID string) (runstore.Session, error) {
	if session, ok := f.sessions[sessionID]; ok {
		if session.AppID != appID || session.TenantID != tenantID {
			return runstore.Session{}, runstore.ErrSessionConflict
		}
		return session, nil
	}
	session := runstore.Session{
		SessionID: sessionID,
		AppID:     appID,
		TenantID:  tenantID,
		Status:    "active",
	}
	f.sessions[sessionID] = session
	return session, nil
}

func (f *fakeStore) ListSessionEvents(_ context.Context, _ string, afterAttempt int32, afterSeq int64, limit int) ([]runstore.Event, error) {
	f.lastAfterA = afterAttempt
	f.lastAfterS = afterSeq
	f.lastLimit = limit
	return f.sessionEvents, nil
}

func (f *fakeStore) ListSessions(_ context.Context, appID, tenantID string, limit int) ([]runstore.Session, error) {
	result := make([]runstore.Session, 0)
	for _, session := range f.sessions {
		if session.AppID != appID || session.TenantID != tenantID {
			continue
		}
		result = append(result, session)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result, nil
}

func (f *fakeStore) CloseSession(_ context.Context, sessionID, appID, tenantID string) (runstore.Session, error) {
	session, ok := f.sessions[sessionID]
	if !ok || session.AppID != appID || session.TenantID != tenantID {
		return runstore.Session{}, runstore.ErrSessionNotFound
	}
	for _, run := range f.runs {
		if run.SessionID != sessionID {
			continue
		}
		switch run.Status {
		case runstore.StatusQueued, runstore.StatusAssigned, runstore.StatusRunning, runstore.StatusWaiting:
			return runstore.Session{}, runstore.ErrSessionActive
		}
	}
	session.Status = "expired"
	f.sessions[sessionID] = session
	return session, nil
}

func (f *fakeStore) ListRuns(_ context.Context, filter runstore.RunFilter) (runstore.RunPage, error) {
	page := runstore.RunPage{Runs: []runstore.Run{}}
	for _, run := range f.runs {
		if len(filter.Statuses) > 0 {
			matched := false
			for _, status := range filter.Statuses {
				if run.Status == status {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if filter.AppID != "" && run.AppID != filter.AppID {
			continue
		}
		page.Runs = append(page.Runs, run)
	}
	limit := filter.Limit
	if limit > 0 && len(page.Runs) > limit {
		page.Runs = page.Runs[:limit]
	}
	return page, nil
}

type fakeCanceller struct {
	run    runstore.Run
	reason string
}

func (f *fakeCanceller) CancelRun(_ context.Context, _ string, reason string) (runstore.Run, error) {
	f.reason = reason
	f.run.Status = "cancelled"
	return f.run, nil
}

type fakeResumer struct {
	run    runstore.Run
	err    error
	called bool
	resume json.RawMessage
}

func (f *fakeResumer) ResumeRun(_ context.Context, runID string, resume json.RawMessage) (runstore.Run, error) {
	f.called = true
	f.resume = append(json.RawMessage(nil), resume...)
	if f.err != nil {
		return runstore.Run{}, f.err
	}
	f.run.RunID = runID
	f.run.Status = runstore.StatusQueued
	return f.run, nil
}

type fakeQueue struct {
	tasks []workflow.Task
	err   error
	calls int
	errOn int
}

func (f *fakeQueue) Enqueue(_ context.Context, task workflow.Task) (workflow.Task, error) {
	f.calls++
	if f.err != nil {
		return workflow.Task{}, f.err
	}
	if f.errOn > 0 && f.calls == f.errOn {
		return workflow.Task{}, errors.New("queue unavailable")
	}
	for _, existing := range f.tasks {
		if existing.RunID == task.RunID && existing.Type == task.Type {
			return existing, nil
		}
	}
	f.tasks = append(f.tasks, task)
	return task, nil
}

func (f *fakeQueue) ListTasks(_ context.Context, filter workflow.TaskFilter) ([]workflow.Task, error) {
	result := make([]workflow.Task, 0, len(f.tasks))
	for _, task := range f.tasks {
		if filter.RunID != "" && task.RunID != filter.RunID {
			continue
		}
		if len(filter.Statuses) > 0 {
			matched := false
			for _, status := range filter.Statuses {
				if task.Status == status {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		result = append(result, task)
	}
	return result, nil
}

const validBody = `{
  "app_id": "app-1",
  "runtime_name": "echo1",
  "params": {"max_steps": 8},
  "input": [{"role": "user", "content": "hello"}],
  "model": {"provider": "anthropic", "model": "claude-test"},
  "timeouts": {"run_ms": 1000, "tool_ms": 500}
}`

func newTestServer(t *testing.T) (*fakeStore, *fakeQueue, *httptest.Server) {
	t.Helper()
	store := newFakeStore()
	queue := &fakeQueue{}
	server := NewServer(store, queue, Config{BearerToken: "token-1", AllowLegacyBearer: true})
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return store, queue, httpServer
}

func request(t *testing.T, method, url, token string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	return resp
}

func readBody(resp *http.Response) string {
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return strings.TrimSpace(string(raw))
}

func TestCreateRunStoresAdditiveCapabilities(t *testing.T) {
	store, _, server := newTestServer(t)
	body := []byte(`{
		"app_id": "app-1",
		"runtime_name": "echo1",
		"capabilities": ["session", "sandbox"],
		"input": [{"role": "user", "content": "hi"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %d: %s", resp.StatusCode, readBody(resp))
	}
	var created CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	resp.Body.Close()

	stored := store.runs[created.RunID]
	if !slices.Equal(stored.RequiredCaps, []string{"sandbox", "session"}) {
		t.Fatalf("required caps = %v, want [sandbox session]", stored.RequiredCaps)
	}
	// A session capability opens a session even though no session_id was sent.
	if created.SessionID == "" {
		t.Fatal("session id = empty, want a generated session")
	}
	// The compatibility field names the closest legacy shape.
	if stored.Runtime != "sandbox" {
		t.Fatalf("runtime = %q, want sandbox", stored.Runtime)
	}
}

func TestCreateRunRejectsUnknownCapability(t *testing.T) {
	_, _, server := newTestServer(t)
	body := []byte(`{
		"app_id": "app-1",
		"runtime_name": "echo1",
		"capabilities": ["longterm"],
		"input": [{"role": "user", "content": "hi"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST status = %d, want 400", resp.StatusCode)
	}
	if message := readBody(resp); !strings.Contains(message, "capability") {
		t.Fatalf("error = %q, want an unknown-capability message", message)
	}
}

func TestCreateRunSessionIDImpliesTheSessionCapability(t *testing.T) {
	store, _, server := newTestServer(t)
	body := []byte(`{
		"app_id": "app-1",
		"runtime_name": "react1",
		"capabilities": ["session"],
		"session_id": "session-1",
		"input": [{"role": "user", "content": "hi"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %d, want 202: %s", resp.StatusCode, readBody(resp))
	}
	var created CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	resp.Body.Close()
	if created.SessionID != "session-1" {
		t.Fatalf("session id = %q, want session-1", created.SessionID)
	}
	if !slices.Contains(store.runs[created.RunID].RequiredCaps, "session") {
		t.Fatalf("required caps = %v, want session", store.runs[created.RunID].RequiredCaps)
	}
}

func TestCreateRunRejectsSessionIDWithoutTheCapability(t *testing.T) {
	_, _, server := newTestServer(t)
	body := []byte(`{
		"app_id": "app-1",
		"runtime_name": "echo1",
		"session_id": "session-1",
		"input": [{"role": "user", "content": "hi"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST status = %d, want 400", resp.StatusCode)
	}
	if message := readBody(resp); !strings.Contains(message, "session") {
		t.Fatalf("error = %q, want a session capability message", message)
	}
}

func TestCreateRunTranslatesLegacyRuntimeField(t *testing.T) {
	store, _, server := newTestServer(t)
	body := []byte(`{
		"app_id": "app-1",
		"runtime_name": "echo1",
		"runtime": "longterm",
		"input": [{"role": "user", "content": "hi"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %d, want 202: %s", resp.StatusCode, readBody(resp))
	}
	var created CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	resp.Body.Close()

	stored := store.runs[created.RunID]
	if !slices.Equal(stored.RequiredCaps, []string{"session"}) {
		t.Fatalf("required caps = %v, want [session]", stored.RequiredCaps)
	}
	if stored.Runtime != "longterm" {
		t.Fatalf("runtime = %q, want longterm", stored.Runtime)
	}
}

func TestCreateRunGetRunAndEvents(t *testing.T) {
	store, queue, server := newTestServer(t)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", []byte(validBody))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %d", resp.StatusCode)
	}
	var created CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	resp.Body.Close()
	if created.RunID == "" || created.Status != RunStatusQueued {
		t.Fatalf("create response = %+v", created)
	}
	if len(queue.tasks) != 2 || queue.tasks[0].RunID != created.RunID {
		t.Fatalf("tasks = %+v", queue.tasks)
	}
	if queue.tasks[0].Type != workflow.TaskDispatch || queue.tasks[1].Type != workflow.TaskTimeout {
		t.Fatalf("task types = %v/%v", queue.tasks[0].Type, queue.tasks[1].Type)
	}
	stored := store.runs[created.RunID]
	if stored.RunTimeoutMS != 1000 || stored.ToolTimeoutMS != 500 {
		t.Fatalf("timeouts = %d/%d", stored.RunTimeoutMS, stored.ToolTimeoutMS)
	}

	resp = request(t, http.MethodGet, server.URL+"/api/v1/runs/"+created.RunID, "token-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET run status = %d", resp.StatusCode)
	}
	var view RunView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode run: %v", err)
	}
	resp.Body.Close()
	if view.RunID != created.RunID || view.Status != RunStatusQueued || view.RuntimeName != "echo1" {
		t.Fatalf("view = %+v", view)
	}

	store.events = []runstore.Event{{
		RunID: created.RunID, Attempt: 2, Seq: 3, Source: "daemon",
		Type: "RUN_STATUS", Payload: json.RawMessage(`{"status":"running"}`), TSMs: 10,
	}}
	resp = request(t, http.MethodGet, server.URL+"/api/v1/runs/"+created.RunID+"/events?after_attempt=1&after_seq=2&limit=10", "token-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET events status = %d", resp.StatusCode)
	}
	var events EventListResponse
	if err := json.NewDecoder(resp.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	resp.Body.Close()
	if len(events.Events) != 1 || events.Events[0].EventType != "RUN_STATUS" {
		t.Fatalf("events = %+v", events)
	}
	if store.lastAfterA != 1 || store.lastAfterS != 2 || store.lastLimit != 10 {
		t.Fatalf("query = %d/%d/%d", store.lastAfterA, store.lastAfterS, store.lastLimit)
	}
}

func TestCreateLongtermRunAssignsAndReturnsSession(t *testing.T) {
	store, _, server := newTestServer(t)
	body := []byte(`{
	  "app_id": "app-1",
	  "runtime": "longterm",
	  "runtime_name": "longterm1",
	  "input": [{"role": "user", "content": "hello"}]
	}`)
	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %d", resp.StatusCode)
	}
	var created CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	resp.Body.Close()
	if created.SessionID == "" {
		t.Fatal("longterm run did not return a session_id")
	}
	if store.runs[created.RunID].SessionID != created.SessionID {
		t.Fatalf("run session = %q, want %q", store.runs[created.RunID].SessionID, created.SessionID)
	}
	if store.sessions[created.SessionID].AppID != "app-1" {
		t.Fatalf("session = %+v", store.sessions[created.SessionID])
	}

	body = []byte(`{
	  "app_id": "app-2",
	  "runtime": "longterm",
	  "runtime_name": "longterm1",
	  "session_id": "` + created.SessionID + `",
	  "input": [{"role": "user", "content": "hello"}]
	}`)
	resp = request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-app session status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAuthAndValidation(t *testing.T) {
	_, _, server := newTestServer(t)

	resp := request(t, http.MethodPost, server.URL+"/api/v1/runs", "", []byte(validBody))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, server.URL+"/api/v1/runs", "wrong", []byte(validBody))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong auth status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, server.URL+"/api/v1/runs", "token-1", []byte(`{"runtime":"normal"}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid body status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, server.URL+"/api/v1/runs/missing", "token-1", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing run status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodGet, server.URL+"/healthz", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestIdempotentCreate(t *testing.T) {
	store, queue, server := newTestServer(t)

	post := func(body string, key string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/runs", bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatalf("NewRequest() error = %v", err)
		}
		req.Header.Set("Authorization", "Bearer token-1")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do() error = %v", err)
		}
		return resp
	}

	first := post(validBody, "key-1")
	if first.StatusCode != http.StatusAccepted {
		t.Fatalf("first status = %d", first.StatusCode)
	}
	var firstResponse CreateRunResponse
	_ = json.NewDecoder(first.Body).Decode(&firstResponse)
	first.Body.Close()

	second := post(validBody, "key-1")
	if second.StatusCode != http.StatusAccepted {
		t.Fatalf("second status = %d", second.StatusCode)
	}
	var secondResponse CreateRunResponse
	_ = json.NewDecoder(second.Body).Decode(&secondResponse)
	second.Body.Close()
	if firstResponse.RunID != secondResponse.RunID {
		t.Fatalf("run IDs differ: %s vs %s", firstResponse.RunID, secondResponse.RunID)
	}
	if len(queue.tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(queue.tasks))
	}
	if len(store.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(store.runs))
	}

	third := post(validBody+" ", "key-1")
	if third.StatusCode != http.StatusConflict {
		t.Fatalf("conflicting status = %d", third.StatusCode)
	}
	third.Body.Close()
}

func TestCancelRun(t *testing.T) {
	store := newFakeStore()
	store.runs["run-1"] = runstore.Run{RunID: "run-1", AppID: "app-1", Status: "running"}
	canceller := &fakeCanceller{run: store.runs["run-1"]}
	server := NewServer(store, &fakeQueue{}, Config{
		BearerToken:       "token-1",
		AllowLegacyBearer: true,
		Canceller:         canceller,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/api/v1/runs/run-1/cancel", "token-1", []byte(`{"reason":"user"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var cancelled CancelRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&cancelled); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if cancelled.Status != RunStatusCancelled || canceller.reason != "user" {
		t.Fatalf("cancelled = %+v reason=%q", cancelled, canceller.reason)
	}
}

func TestResumeRun(t *testing.T) {
	store := newFakeStore()
	store.runs["run-1"] = runstore.Run{
		RunID: "run-1", AppID: "app-1", Status: runstore.StatusWaiting, SessionID: "session-1",
	}
	resumer := &fakeResumer{run: runstore.Run{SessionID: "session-1"}}
	server := NewServer(store, &fakeQueue{}, Config{
		BearerToken:       "token-1",
		AllowLegacyBearer: true,
		Resumer:           resumer,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/api/v1/runs/run-1/resume", "token-1", []byte(`{"resume":{"approved":true}}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var resumed ResumeRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&resumed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if !resumer.called || resumed.Status != RunStatusQueued || resumed.SessionID != "session-1" {
		t.Fatalf("resumed = %+v called=%v", resumed, resumer.called)
	}
	if string(resumer.resume) != `{"approved":true}` {
		t.Fatalf("resume payload = %s", resumer.resume)
	}
}

func TestResumeRunRejectsNonWaiting(t *testing.T) {
	store := newFakeStore()
	store.runs["run-1"] = runstore.Run{RunID: "run-1", AppID: "app-1", Status: runstore.StatusRunning}
	resumer := &fakeResumer{err: runstore.ErrRunNotResumable}
	server := NewServer(store, &fakeQueue{}, Config{
		BearerToken:       "token-1",
		AllowLegacyBearer: true,
		Resumer:           resumer,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/api/v1/runs/run-1/resume", "token-1", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	var body ErrorResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	resp.Body.Close()
	if body.Error.Code != "RUN_NOT_RESUMABLE" {
		t.Fatalf("error code = %q", body.Error.Code)
	}
}

func TestListAndCloseSessions(t *testing.T) {
	store := newFakeStore()
	store.sessions["session-1"] = runstore.Session{
		SessionID: "session-1", AppID: "app-1", TenantID: "default", Status: "active",
	}
	store.runs["run-1"] = runstore.Run{
		RunID: "run-1", AppID: "app-1", SessionID: "session-1", Status: "completed",
	}
	server := NewServer(store, &fakeQueue{}, Config{BearerToken: "token-1", AllowLegacyBearer: true})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodGet, httpServer.URL+"/api/v1/sessions?app_id=app-1", "token-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET sessions status = %d", resp.StatusCode)
	}
	var listing SessionListResponse
	if err := json.NewDecoder(resp.Body).Decode(&listing); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	resp.Body.Close()
	if len(listing.Sessions) != 1 || listing.Sessions[0].SessionID != "session-1" {
		t.Fatalf("sessions = %+v", listing.Sessions)
	}

	resp = request(t, http.MethodPost, httpServer.URL+"/api/v1/sessions/session-1/close?app_id=app-1", "token-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("close status = %d", resp.StatusCode)
	}
	var closed SessionView
	_ = json.NewDecoder(resp.Body).Decode(&closed)
	resp.Body.Close()
	if closed.Status != "expired" {
		t.Fatalf("closed session = %+v", closed)
	}

	store.runs["run-1"] = runstore.Run{
		RunID: "run-1", AppID: "app-1", SessionID: "session-1", Status: "running",
	}
	store.sessions["session-1"] = runstore.Session{
		SessionID: "session-1", AppID: "app-1", TenantID: "default", Status: "active",
	}
	resp = request(t, http.MethodPost, httpServer.URL+"/api/v1/sessions/session-1/close?app_id=app-1", "token-1", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("active close status = %d", resp.StatusCode)
	}
	var body ErrorResponse
	_ = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if body.Error.Code != "SESSION_ACTIVE" {
		t.Fatalf("active close error = %+v", body)
	}
}

func TestQueueFailureReturns503(t *testing.T) {
	store := newFakeStore()
	queue := &fakeQueue{err: errors.New("queue down")}
	server := NewServer(store, queue, Config{BearerToken: "token-1", AllowLegacyBearer: true})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/api/v1/runs", "token-1", []byte(validBody))
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body ErrorResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	resp.Body.Close()
	if body.Error.Code != "QUEUE_UNAVAILABLE" {
		t.Fatalf("error code = %q", body.Error.Code)
	}
}

func postRunWithKey(t *testing.T, url, key string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/api/v1/runs", bytes.NewReader([]byte(validBody)))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	req.Header.Set("Authorization", "Bearer token-1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	return resp
}

func TestQueueFailureThenIdempotentRetryRepairsTasks(t *testing.T) {
	store := newFakeStore()
	queue := &fakeQueue{err: errors.New("queue down")}
	server := NewServer(store, queue, Config{BearerToken: "token-1", AllowLegacyBearer: true})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	first := postRunWithKey(t, httpServer.URL, "retry-key")
	if first.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("first status = %d", first.StatusCode)
	}
	first.Body.Close()
	if len(store.runs) != 1 || len(queue.tasks) != 0 {
		t.Fatalf("after failure: runs=%d tasks=%d", len(store.runs), len(queue.tasks))
	}

	queue.err = nil
	second := postRunWithKey(t, httpServer.URL, "retry-key")
	if second.StatusCode != http.StatusAccepted {
		t.Fatalf("retry status = %d", second.StatusCode)
	}
	var created CreateRunResponse
	_ = json.NewDecoder(second.Body).Decode(&created)
	second.Body.Close()

	if len(store.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(store.runs))
	}
	if len(queue.tasks) != 2 {
		t.Fatalf("tasks = %d, want 2 after retry", len(queue.tasks))
	}
	for _, task := range queue.tasks {
		if task.RunID != created.RunID {
			t.Fatalf("task run = %q, want %q", task.RunID, created.RunID)
		}
	}
}

func TestQueueTimeoutFailureThenRetryAddsMissingTask(t *testing.T) {
	store := newFakeStore()
	queue := &fakeQueue{errOn: 2}
	server := NewServer(store, queue, Config{BearerToken: "token-1", AllowLegacyBearer: true})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	first := postRunWithKey(t, httpServer.URL, "partial-key")
	if first.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("first status = %d", first.StatusCode)
	}
	first.Body.Close()
	if len(queue.tasks) != 1 || queue.tasks[0].Type != workflow.TaskDispatch {
		t.Fatalf("after partial failure tasks = %+v", queue.tasks)
	}

	queue.errOn = 0
	second := postRunWithKey(t, httpServer.URL, "partial-key")
	if second.StatusCode != http.StatusAccepted {
		t.Fatalf("retry status = %d", second.StatusCode)
	}
	second.Body.Close()
	if len(queue.tasks) != 2 {
		t.Fatalf("tasks = %+v, want dispatch+timeout", queue.tasks)
	}
	if queue.tasks[0].Type != workflow.TaskDispatch || queue.tasks[1].Type != workflow.TaskTimeout {
		t.Fatalf("task types = %v/%v", queue.tasks[0].Type, queue.tasks[1].Type)
	}
}

func TestHealthAndReady(t *testing.T) {
	tests := []struct {
		name       string
		check      func(context.Context) error
		wantStatus int
		wantState  string
		wantDB     string
	}{
		{"not configured", nil, http.StatusServiceUnavailable, "degraded", "not_configured"},
		{"ready", func(context.Context) error { return nil }, http.StatusOK, "ready", "up"},
		{"database down", func(context.Context) error { return errors.New("down") }, http.StatusServiceUnavailable, "degraded", "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := NewServer(newFakeStore(), &fakeQueue{}, Config{ReadinessCheck: tt.check})
			httpServer := httptest.NewServer(server.Handler())
			defer httpServer.Close()

			health, err := http.Get(httpServer.URL + "/healthz")
			if err != nil {
				t.Fatalf("healthz: %v", err)
			}
			var liveness HealthResponse
			_ = json.NewDecoder(health.Body).Decode(&liveness)
			health.Body.Close()
			if health.StatusCode != http.StatusOK || liveness.Status != "ok" {
				t.Fatalf("healthz = %d %+v", health.StatusCode, liveness)
			}

			ready, err := http.Get(httpServer.URL + "/readyz")
			if err != nil {
				t.Fatalf("readyz: %v", err)
			}
			var readiness HealthResponse
			_ = json.NewDecoder(ready.Body).Decode(&readiness)
			ready.Body.Close()
			if ready.StatusCode != tt.wantStatus || readiness.Status != tt.wantState || readiness.Database != tt.wantDB {
				t.Fatalf("readyz = %d %+v", ready.StatusCode, readiness)
			}
		})
	}
}

func TestSuccessfulAPIRequestIsLoggedAtInfo(t *testing.T) {
	store := newFakeStore()
	queue := &fakeQueue{}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	server := NewServer(store, queue, Config{
		BearerToken:       "token-1",
		AllowLegacyBearer: true,
		Logger:            logger,
	})
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	response := request(t, http.MethodPost, httpServer.URL+"/api/v1/runs", "token-1", []byte(validBody))
	response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", response.StatusCode)
	}
	output := buf.String()
	if !strings.Contains(output, "level=INFO") || !strings.Contains(output, "route=\"POST /api/v1/runs\"") {
		t.Fatalf("missing info access log:\n%s", output)
	}

	buf.Reset()
	health, err := http.Get(httpServer.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	health.Body.Close()
	if strings.Contains(buf.String(), "level=INFO") {
		t.Fatalf("health probe was logged at INFO:\n%s", buf.String())
	}
}
