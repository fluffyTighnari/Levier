// Levier — internal/app/httpapi
//
// App/Runtime pair API tests.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakePairRegistry struct {
	pairs []register.AppRuntimePair
	next  int
}

func (f *fakePairRegistry) RegisterApp(context.Context, string, bool) (runstore.App, string, bool, error) {
	return runstore.App{}, "", false, nil
}
func (f *fakePairRegistry) GetApp(context.Context, string) (runstore.App, error) {
	return runstore.App{}, nil
}
func (f *fakePairRegistry) AuthenticateAPIKey(context.Context, string) (runstore.App, error) {
	return runstore.App{}, nil
}
func (f *fakePairRegistry) UpdateApp(context.Context, string, string, bool) (runstore.App, error) {
	return runstore.App{}, nil
}
func (f *fakePairRegistry) RotateAPIKey(context.Context, string) (string, error) { return "", nil }

func (f *fakePairRegistry) UpsertAppRuntimePair(_ context.Context, appID, runtimeName string, weight int) (register.AppRuntimePair, error) {
	for index := range f.pairs {
		if f.pairs[index].AppID == appID && f.pairs[index].RuntimeName == runtimeName {
			f.pairs[index].Weight = weight
			f.pairs[index].UpdatedAt = time.Now().UTC()
			return f.pairs[index], nil
		}
	}
	f.next++
	pair := register.AppRuntimePair{
		PairID: "pair-" + string(rune('0'+f.next)), AppID: appID, AppName: "app",
		TenantID: "default", RuntimeName: runtimeName, Weight: weight, Enabled: true,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	f.pairs = append(f.pairs, pair)
	return pair, nil
}

func (f *fakePairRegistry) UpdateAppRuntimePair(_ context.Context, pairID string, weight *int, enabled *bool) (register.AppRuntimePair, error) {
	for index := range f.pairs {
		if f.pairs[index].PairID != pairID {
			continue
		}
		if weight != nil {
			f.pairs[index].Weight = *weight
		}
		if enabled != nil {
			f.pairs[index].Enabled = *enabled
		}
		f.pairs[index].UpdatedAt = time.Now().UTC()
		return f.pairs[index], nil
	}
	return register.AppRuntimePair{}, register.ErrAppRuntimePairNotFound
}

func (f *fakePairRegistry) ListAppRuntimePairs(context.Context, string) ([]register.AppRuntimePair, error) {
	return append([]register.AppRuntimePair(nil), f.pairs...), nil
}

func (f *fakePairRegistry) GetAppRuntimePair(_ context.Context, pairID string) (register.AppRuntimePair, error) {
	for _, pair := range f.pairs {
		if pair.PairID == pairID {
			return pair, nil
		}
	}
	return register.AppRuntimePair{}, register.ErrAppRuntimePairNotFound
}

func (f *fakePairRegistry) DeleteAppRuntimePair(_ context.Context, pairID string) error {
	for index := range f.pairs {
		if f.pairs[index].PairID == pairID {
			f.pairs = append(f.pairs[:index], f.pairs[index+1:]...)
			return nil
		}
	}
	return register.ErrAppRuntimePairNotFound
}

func TestRuntimePairAPI(t *testing.T) {
	registry := &fakePairRegistry{}
	probes := &fakeProbeRunner{result: probeResponseForPair()}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Probes:     probes,
	}, registry)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/pairs", "admin-token",
		[]byte(`{"app_id":"app-1","runtime_name":"echo1","weight":2}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create pair status = %d", resp.StatusCode)
	}
	var pair register.AppRuntimePair
	if err := json.NewDecoder(resp.Body).Decode(&pair); err != nil {
		t.Fatalf("decode pair: %v", err)
	}
	resp.Body.Close()
	if pair.PairID == "" || pair.Weight != 2 {
		t.Fatalf("pair = %+v", pair)
	}

	resp = request(t, http.MethodPut, httpServer.URL+"/admin/pairs/"+pair.PairID, "admin-token",
		[]byte(`{"weight":7,"enabled":false}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update pair status = %d", resp.StatusCode)
	}
	var updated register.AppRuntimePair
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		t.Fatalf("decode updated pair: %v", err)
	}
	resp.Body.Close()
	if updated.Weight != 7 || updated.Enabled {
		t.Fatalf("updated pair = %+v", updated)
	}

	resp = request(t, http.MethodPut, httpServer.URL+"/admin/pairs/"+pair.PairID, "admin-token",
		[]byte(`{"enabled":true}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable pair status = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		t.Fatalf("decode re-enabled pair: %v", err)
	}
	resp.Body.Close()
	if updated.Weight != 7 || !updated.Enabled {
		t.Fatalf("re-enabled pair = %+v", updated)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/pairs", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list pair status = %d", resp.StatusCode)
	}
	var list AdminRuntimePairListResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	resp.Body.Close()
	if len(list.Pairs) != 1 {
		t.Fatalf("pairs = %+v", list.Pairs)
	}
	if list.Pairs[0].Weight != 7 || !list.Pairs[0].Enabled {
		t.Fatalf("listed pair = %+v", list.Pairs[0])
	}

	resp = request(t, http.MethodPut, httpServer.URL+"/admin/pairs/missing", "admin-token",
		[]byte(`{"weight":3}`))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing pair update status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(t, http.MethodPost, httpServer.URL+"/admin/pairs/"+pair.PairID+"/probe", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("probe status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if probes.request.AppID != "app-1" || probes.request.RuntimeName != "echo1" {
		t.Fatalf("probe request = %+v", probes.request)
	}

	resp = request(t, http.MethodDelete, httpServer.URL+"/admin/pairs/"+pair.PairID, "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete pair status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if len(registry.pairs) != 0 {
		t.Fatalf("pairs after delete = %+v", registry.pairs)
	}
}

func probeResponseForPair() probe.Response {
	return probe.Response{OK: true, AppID: "app-1", RuntimeName: "echo1"}
}

func TestSelectPairRuntimeSkipsDisabledAndUsesWeight(t *testing.T) {
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{
		AdminToken: "admin-token",
		Daemons: &fakeDaemonSource{daemons: []connection.DaemonInfo{
			{RuntimeName: "echo1", Healthy: true, MaxConcurrentRuns: 4, RunningCount: 1},
			{RuntimeName: "react1", Healthy: true, MaxConcurrentRuns: 8, RunningCount: 1},
		}},
	}, &fakePairRegistry{})

	pairs := []register.AppRuntimePair{
		{RuntimeName: "echo1", Weight: 5, Enabled: false},
		{RuntimeName: "react1", Weight: 1, Enabled: true},
	}
	if got := server.selectPairRuntime(pairs); got != "react1" {
		t.Fatalf("disabled pair selected %q, want react1", got)
	}

	pairs[0].Enabled = true
	if got := server.selectPairRuntime(pairs); got != "echo1" {
		t.Fatalf("weighted pair selected %q, want echo1", got)
	}

	pairs[0].Weight = 1
	if got := server.selectPairRuntime(pairs); got != "react1" {
		t.Fatalf("capacity tie-break selected %q, want react1", got)
	}
}
