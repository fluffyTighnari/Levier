// Levier — App binding API and run-resolution tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakeBindingRegistry struct {
	*fakeApps
	bindings          map[string]register.AppBinding
	lastActorIP       string
	lastActorNickname string
}

func newFakeBindingRegistry() *fakeBindingRegistry {
	return &fakeBindingRegistry{
		fakeApps: newFakeApps(),
		bindings: make(map[string]register.AppBinding),
	}
}

func (f *fakeBindingRegistry) GetAppBinding(_ context.Context, appID string) (register.AppBinding, error) {
	binding, ok := f.bindings[appID]
	if !ok {
		return register.AppBinding{}, register.ErrAppBindingNotFound
	}
	return binding, nil
}

func (f *fakeBindingRegistry) UpsertAppBinding(
	_ context.Context,
	appID, runtimeName, actorIP, actorNickname string,
) (register.AppBinding, error) {
	app, err := f.GetApp(context.Background(), appID)
	if err != nil {
		return register.AppBinding{}, err
	}
	f.lastActorIP = actorIP
	f.lastActorNickname = actorNickname
	binding := register.AppBinding{
		AppID:             appID,
		AppName:           app.Name,
		TenantID:          app.TenantID,
		RuntimeName:       runtimeName,
		UpdatedAt:         time.Now().UTC(),
		UpdatedByIP:       actorIP,
		UpdatedByNickname: actorNickname,
	}
	f.bindings[appID] = binding
	return binding, nil
}

func (f *fakeBindingRegistry) DeleteAppBinding(_ context.Context, appID string) error {
	if _, ok := f.bindings[appID]; !ok {
		return register.ErrAppBindingNotFound
	}
	delete(f.bindings, appID)
	return nil
}

func (f *fakeBindingRegistry) ListAppBindings(_ context.Context, tenantID string) ([]register.AppBinding, error) {
	result := make([]register.AppBinding, 0)
	for _, binding := range f.bindings {
		if tenantID == "" || binding.TenantID == tenantID {
			result = append(result, binding)
		}
	}
	return result, nil
}

func bindingTestServer(t *testing.T) (*fakeBindingRegistry, *fakeStore, *httptest.Server) {
	t.Helper()
	registry := newFakeBindingRegistry()
	store := newFakeStore()
	server := NewServer(store, &fakeQueue{}, Config{
		AdminToken:   "admin-token",
		ConsoleToken: "console-token",
	}, registry)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	return registry, store, httpServer
}

func requestWithHeaders(t *testing.T, method, url string, headers map[string]string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	return resp
}

func TestAdminAppBinding(t *testing.T) {
	registry, _, httpServer := bindingTestServer(t)
	ctx := context.Background()
	app, _, _, err := registry.RegisterApp(ctx, "bound-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	app.TenantID = runstore.DefaultTenantID
	registry.apps[app.AppID] = app

	missing := requestWithHeaders(t, http.MethodGet,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"}, nil)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing binding status = %d", missing.StatusCode)
	}
	missing.Body.Close()

	unauthorized := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding", nil,
		[]byte(`{"runtime_name":"echo1"}`))
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	unauthorized.Body.Close()

	bad := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"}, []byte(`{"runtime_name":"  "}`))
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty runtime status = %d", bad.StatusCode)
	}
	bad.Body.Close()

	put := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"}, []byte(`{"runtime_name":"echo1"}`))
	if put.StatusCode != http.StatusOK {
		t.Fatalf("put status = %d", put.StatusCode)
	}
	var view AdminAppBindingView
	if err := json.NewDecoder(put.Body).Decode(&view); err != nil {
		t.Fatalf("decode binding: %v", err)
	}
	put.Body.Close()
	if view.RuntimeName != "echo1" || view.AppName != "bound-app" {
		t.Fatalf("binding = %+v", view)
	}

	trusted := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{
			"Authorization":   "Bearer admin-token",
			"X-Console-Token": "console-token",
			"X-Forwarded-For": "203.0.113.9",
			"X-Console-Actor": "alice",
		}, []byte(`{"runtime_name":"react1"}`))
	if trusted.StatusCode != http.StatusOK {
		t.Fatalf("trusted put status = %d", trusted.StatusCode)
	}
	trusted.Body.Close()
	if registry.lastActorIP != "203.0.113.9" || registry.lastActorNickname != "alice" {
		t.Fatalf("trusted actor = %q/%q", registry.lastActorIP, registry.lastActorNickname)
	}

	untrusted := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{
			"Authorization":   "Bearer admin-token",
			"X-Forwarded-For": "198.51.100.7",
			"X-Console-Actor": "mallory",
		}, []byte(`{"runtime_name":"echo1"}`))
	if untrusted.StatusCode != http.StatusOK {
		t.Fatalf("untrusted put status = %d", untrusted.StatusCode)
	}
	untrusted.Body.Close()
	if registry.lastActorIP == "198.51.100.7" || registry.lastActorNickname == "mallory" {
		t.Fatalf("untrusted actor was accepted: %q/%q", registry.lastActorIP, registry.lastActorNickname)
	}

	list := requestWithHeaders(t, http.MethodGet,
		httpServer.URL+"/admin/app-bindings",
		map[string]string{"Authorization": "Bearer admin-token"}, nil)
	if list.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", list.StatusCode)
	}
	var listBody AdminAppBindingListResponse
	if err := json.NewDecoder(list.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode binding list: %v", err)
	}
	list.Body.Close()
	if len(listBody.Bindings) != 1 || listBody.Bindings[0].AppID != app.AppID {
		t.Fatalf("bindings = %+v", listBody.Bindings)
	}

	del := requestWithHeaders(t, http.MethodDelete,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"}, nil)
	if del.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", del.StatusCode)
	}
	del.Body.Close()
	delAgain := requestWithHeaders(t, http.MethodDelete,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"}, nil)
	if delAgain.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete status = %d", delAgain.StatusCode)
	}
	delAgain.Body.Close()
}

func TestAdminAppBindingWarnsWhenRuntimeOffline(t *testing.T) {
	registry := newFakeBindingRegistry()
	app, _, _, err := registry.RegisterApp(context.Background(), "offline-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Daemons:    &fakeDaemonSource{},
	}, registry)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	resp := requestWithHeaders(t, http.MethodPut,
		httpServer.URL+"/admin/apps/"+app.AppID+"/binding",
		map[string]string{"Authorization": "Bearer admin-token"},
		[]byte(`{"runtime_name":"offline1"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var view AdminAppBindingView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if view.Warning == "" {
		t.Fatal("offline runtime binding did not produce a warning")
	}
}

func TestCreateRunUsesAppBinding(t *testing.T) {
	registry, store, httpServer := bindingTestServer(t)
	ctx := context.Background()
	app, _, _, err := registry.RegisterApp(ctx, "run-app", false)
	if err != nil {
		t.Fatalf("RegisterApp() error = %v", err)
	}
	app.TenantID = runstore.DefaultTenantID
	registry.apps[app.AppID] = app
	registry.bindings[app.AppID] = register.AppBinding{
		AppID: app.AppID, AppName: app.Name, TenantID: runstore.DefaultTenantID, RuntimeName: "echo1",
	}

	submit := func(body string) *http.Response {
		return requestWithHeaders(t, http.MethodPost, httpServer.URL+"/api/v1/runs",
			map[string]string{"Authorization": "Bearer admin-token"}, []byte(body))
	}

	resp := submit(`{"app_id":"` + app.AppID + `","input":[{"role":"user","content":"hello"}]}`)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("binding run status = %d", resp.StatusCode)
	}
	var accepted CreateRunResponse
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		t.Fatalf("decode run: %v", err)
	}
	resp.Body.Close()
	if stored := store.runs[accepted.RunID]; stored.RuntimeName != "echo1" {
		t.Fatalf("stored runtime = %q, want echo1", stored.RuntimeName)
	}

	override := submit(`{"app_id":"` + app.AppID + `","runtime_name":"explicit1","input":[{"role":"user","content":"hello"}]}`)
	if override.StatusCode != http.StatusAccepted {
		t.Fatalf("override status = %d", override.StatusCode)
	}
	var overridden CreateRunResponse
	if err := json.NewDecoder(override.Body).Decode(&overridden); err != nil {
		t.Fatalf("decode override: %v", err)
	}
	override.Body.Close()
	if stored := store.runs[overridden.RunID]; stored.RuntimeName != "explicit1" {
		t.Fatalf("explicit runtime = %q", stored.RuntimeName)
	}

	delete(registry.bindings, app.AppID)
	missing := submit(`{"app_id":"` + app.AppID + `","input":[{"role":"user","content":"hello"}]}`)
	if missing.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing binding status = %d", missing.StatusCode)
	}
	var errorBody ErrorResponse
	if err := json.NewDecoder(missing.Body).Decode(&errorBody); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	missing.Body.Close()
	if errorBody.Error.Code != string(errs.CodeBadRequest) {
		t.Fatalf("error code = %q", errorBody.Error.Code)
	}
}
