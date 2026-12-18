package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fluffyTighnari/levier/internal/ops/modelcheck"
	"github.com/fluffyTighnari/levier/internal/state/register"
)

type fakeProviderApps struct {
	*fakeApps
	providers map[string]register.ModelProvider
}

func newFakeProviderApps() *fakeProviderApps {
	return &fakeProviderApps{
		fakeApps:  newFakeApps(),
		providers: make(map[string]register.ModelProvider),
	}
}

func (f *fakeProviderApps) UpsertModelProvider(_ context.Context, input register.ModelProviderInput) (register.ModelProvider, error) {
	provider := register.ModelProvider{
		Name:             input.Name,
		Adapter:          input.Adapter,
		BaseURL:          input.BaseURL,
		DefaultModel:     input.DefaultModel,
		Models:           input.Models,
		Params:           input.Params,
		SecretRef:        input.SecretRef,
		SecretConfigured: true,
		Enabled:          input.Enabled,
		Default:          input.Default,
	}
	f.providers[input.Name] = provider
	return provider, nil
}
func (f *fakeProviderApps) ListModelProviders(context.Context) ([]register.ModelProvider, error) {
	result := make([]register.ModelProvider, 0, len(f.providers))
	for _, provider := range f.providers {
		result = append(result, provider)
	}
	return result, nil
}
func (f *fakeProviderApps) GetModelProvider(_ context.Context, name string) (register.ModelProvider, error) {
	provider, ok := f.providers[name]
	if !ok {
		return register.ModelProvider{}, register.ErrModelProviderNotFound
	}
	return provider, nil
}
func (f *fakeProviderApps) DeleteModelProvider(_ context.Context, name string) error {
	if _, ok := f.providers[name]; !ok {
		return register.ErrModelProviderNotFound
	}
	delete(f.providers, name)
	return nil
}
func (f *fakeProviderApps) CheckModelProvider(ctx context.Context, name string) (register.ModelProvider, error) {
	return f.GetModelProvider(ctx, name)
}
func (f *fakeProviderApps) PutModelProviderSecret(ctx context.Context, name, apiKey string) (register.ModelProvider, error) {
	provider, err := f.GetModelProvider(ctx, name)
	if err != nil {
		return register.ModelProvider{}, err
	}
	if apiKey == "" {
		return register.ModelProvider{}, register.ErrModelProviderInvalid
	}
	provider.SecretConfigured = true
	f.providers[name] = provider
	return provider, nil
}

func TestModelProviderAdminAndPublicAPI(t *testing.T) {
	apps := newFakeProviderApps()
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{AdminToken: "admin-token"}, apps)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	body := []byte(`{"name":"deepseek","adapter":"openai_compatible","base_url":"https://api.deepseek.com","default_model":"deepseek-flash","secret_ref":"deepseek_api_key","params":{"temperature":"0.3","max_tokens":"2048"},"default":true}`)
	resp := request(t, http.MethodPost, httpServer.URL+"/admin/model-providers", "admin-token", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upsert status = %d", resp.StatusCode)
	}
	var created register.ModelProvider
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode provider: %v", err)
	}
	resp.Body.Close()
	if created.Name != "deepseek" || created.SecretRef != "deepseek_api_key" {
		t.Fatalf("provider = %+v", created)
	}
	if created.Params["temperature"] != "0.3" || created.Params["max_tokens"] != "2048" {
		t.Fatalf("provider params = %+v", created.Params)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/admin/model-providers", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	var list struct {
		Providers []map[string]any `json:"providers"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list.Providers) != 1 {
		t.Fatalf("providers = %+v", list.Providers)
	}
	if list.Providers[0]["secret_ref"] != "deepseek_api_key" {
		t.Fatalf("admin view missing secret ref: %+v", list.Providers[0])
	}

	resp = request(t, http.MethodPut, httpServer.URL+"/admin/model-providers/deepseek/secret", "admin-token", []byte(`{"api_key":"sk-test"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("secret status = %d", resp.StatusCode)
	}
	rawSecret, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(rawSecret, []byte("sk-test")) {
		t.Fatalf("secret response leaked key: %s", rawSecret)
	}

	resp = request(t, http.MethodGet, httpServer.URL+"/api/v1/model-providers", "admin-token", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public list status = %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(raw, []byte("secret_ref")) || bytes.Contains(raw, []byte("deepseek_api_key")) {
		t.Fatalf("public provider view leaked secret metadata: %s", raw)
	}
	if !bytes.Contains(raw, []byte(`"params":{"max_tokens":"2048","temperature":"0.3"}`)) &&
		!bytes.Contains(raw, []byte(`"params":{"temperature":"0.3","max_tokens":"2048"}`)) {
		t.Fatalf("public provider view missing response params: %s", raw)
	}
}

type fakeModelChecker struct {
	result modelcheck.Result
	err    error
	calls  []string
}

func (f *fakeModelChecker) Check(_ context.Context, name string) (modelcheck.Result, error) {
	f.calls = append(f.calls, name)
	if f.err != nil {
		return modelcheck.Result{}, f.err
	}
	return f.result, nil
}

func seedModelProvider(t *testing.T, serverURL string) {
	t.Helper()
	body := []byte(`{"name":"deepseek","adapter":"openai_compatible","base_url":"https://api.deepseek.com","default_model":"deepseek-flash","secret_ref":"deepseek_api_key","default":true}`)
	resp := request(t, http.MethodPost, serverURL+"/admin/model-providers", "admin-token", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed provider status = %d", resp.StatusCode)
	}
}

func TestModelProviderCheckRunsLiveProbe(t *testing.T) {
	apps := newFakeProviderApps()
	checker := &fakeModelChecker{result: modelcheck.Result{
		Provider: "deepseek", Adapter: "openai_compatible", Model: "deepseek-flash",
		BaseURL: "https://api.deepseek.com", LatencyMS: 42, Reply: "OK",
	}}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{AdminToken: "admin-token", ModelCheck: checker}, apps)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	seedModelProvider(t, httpServer.URL)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/model-providers/deepseek/check", "admin-token", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("check status = %d", resp.StatusCode)
	}
	var result struct {
		Name  string             `json:"name"`
		Check *modelcheck.Result `json:"check"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode check response: %v", err)
	}
	if result.Name != "deepseek" || result.Check == nil || result.Check.LatencyMS != 42 || result.Check.Reply != "OK" {
		t.Fatalf("check response = %+v", result)
	}
	if len(checker.calls) != 1 || checker.calls[0] != "deepseek" {
		t.Fatalf("checker calls = %v", checker.calls)
	}
}

func TestModelProviderCheckLiveFailureReturnsBadGateway(t *testing.T) {
	apps := newFakeProviderApps()
	checker := &fakeModelChecker{err: errors.New("modelcheck: provider returned 401 Unauthorized: invalid key")}
	server := NewServer(newFakeStore(), &fakeQueue{}, Config{AdminToken: "admin-token", ModelCheck: checker}, apps)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	seedModelProvider(t, httpServer.URL)

	resp := request(t, http.MethodPost, httpServer.URL+"/admin/model-providers/deepseek/check", "admin-token", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("check status = %d, want 502", resp.StatusCode)
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if envelope.Error.Code != "MODEL_PROVIDER_CHECK_FAILED" {
		t.Fatalf("error code = %q", envelope.Error.Code)
	}
}
