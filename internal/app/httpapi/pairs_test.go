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
