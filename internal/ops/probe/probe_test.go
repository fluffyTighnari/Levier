package probe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

type fakeApps struct {
	app        runstore.App
	appErr     error
	materials  register.TaskMaterials
	catalogErr error
}

func (f fakeApps) GetApp(context.Context, string) (runstore.App, error) {
	return f.app, f.appErr
}

func (f fakeApps) AssembleTaskMaterials(context.Context, string) (register.TaskMaterials, error) {
	return f.materials, f.catalogErr
}

type fakeBindings struct {
	binding register.AppBinding
	err     error
}

func (f fakeBindings) GetAppBinding(context.Context, string) (register.AppBinding, error) {
	return f.binding, f.err
}

type fakeAppSource struct {
	count int
}

func (f fakeAppSource) Count(string) int { return f.count }

type fakeDaemons struct {
	infos []connection.DaemonInfo
}

func (f fakeDaemons) List() []connection.DaemonInfo { return f.infos }

func testApp() runstore.App {
	return runstore.App{
		AppID:    "app-1",
		TenantID: "default",
		Name:     "test",
		Status:   "active",
	}
}

func testMaterials(localTools int) register.TaskMaterials {
	materials := register.TaskMaterials{}
	for index := 0; index < localTools; index++ {
		materials.Tools = append(materials.Tools, register.ToolMaterial{Scope: "local"})
	}
	return materials
}

func testDaemon(name string, healthy bool) connection.DaemonInfo {
	return connection.DaemonInfo{
		DaemonID:          "daemon-" + name,
		RuntimeName:       name,
		Status:            "online",
		MaxConcurrentRuns: 2,
		Healthy:           healthy,
		Capabilities:      map[string]string{"checkpoint": "true"},
		LastHeartbeat:     time.Now().UTC(),
	}
}

func checkByName(t *testing.T, response Response, name string) Check {
	t.Helper()
	for _, check := range response.Checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("missing check %q in %+v", name, response.Checks)
	return Check{}
}

func TestProbeAppOfflineWithLocalToolsFails(t *testing.T) {
	service := New(Options{
		Apps: fakeApps{app: testApp(), materials: testMaterials(2)},
		Inventory: Inventory{
			LocalApps:    fakeAppSource{count: 0},
			LocalDaemons: fakeDaemons{infos: []connection.DaemonInfo{testDaemon("react1", true)}},
		},
	})
	response := service.Run(context.Background(), Request{AppID: "app-1", RuntimeName: "react1"})
	if response.OK {
		t.Fatal("probe unexpectedly passed")
	}
	check := checkByName(t, response, "app.connected")
	if check.OK || check.Severity != SeverityError {
		t.Fatalf("app.connected = %+v, want error", check)
	}
}

func TestProbeAppOfflineWithoutLocalToolsIsInformational(t *testing.T) {
	service := New(Options{
		Apps: fakeApps{app: testApp(), materials: testMaterials(0)},
		Inventory: Inventory{
			LocalApps:    fakeAppSource{count: 0},
			LocalDaemons: fakeDaemons{infos: []connection.DaemonInfo{testDaemon("react1", true)}},
		},
	})
	response := service.Run(context.Background(), Request{AppID: "app-1", RuntimeName: "react1"})
	if !response.OK {
		t.Fatalf("probe failed: %+v", response.Checks)
	}
	check := checkByName(t, response, "app.connected")
	if !check.OK || check.Severity != SeverityInfo {
		t.Fatalf("app.connected = %+v, want informational", check)
	}
}

func TestProbeUsesAppBindingAndChecksCapacity(t *testing.T) {
	service := New(Options{
		Apps:     fakeApps{app: testApp(), materials: testMaterials(1)},
		Bindings: fakeBindings{binding: register.AppBinding{AppID: "app-1", RuntimeName: "react1"}},
		Inventory: Inventory{
			LocalApps: fakeAppSource{count: 1},
			LocalDaemons: fakeDaemons{infos: []connection.DaemonInfo{
				testDaemon("react1", true),
			}},
		},
	})
	response := service.Run(context.Background(), Request{AppID: "app-1"})
	if !response.OK {
		t.Fatalf("probe failed: %+v", response.Checks)
	}
	if response.RuntimeName != "react1" || response.RuntimeSource != "app_binding" {
		t.Fatalf("runtime = %q / %q", response.RuntimeName, response.RuntimeSource)
	}
	if check := checkByName(t, response, "runtime.capacity"); !check.OK {
		t.Fatalf("runtime.capacity = %+v", check)
	}
}

func TestProbeOfflineRuntimeIsWarning(t *testing.T) {
	service := New(Options{
		Apps: fakeApps{app: testApp(), materials: testMaterials(1)},
		Inventory: Inventory{
			LocalApps:    fakeAppSource{count: 1},
			LocalDaemons: fakeDaemons{},
		},
	})
	response := service.Run(context.Background(), Request{AppID: "app-1", RuntimeName: "react1"})
	if response.OK {
		t.Fatal("probe unexpectedly passed")
	}
	check := checkByName(t, response, "runtime.online")
	if check.OK || check.Severity != SeverityWarning {
		t.Fatalf("runtime.online = %+v, want warning", check)
	}
}

func TestProbeCapabilityMismatchIsError(t *testing.T) {
	service := New(Options{
		Apps: fakeApps{app: testApp(), materials: testMaterials(1)},
		Inventory: Inventory{
			LocalApps: fakeAppSource{count: 1},
			LocalDaemons: fakeDaemons{infos: []connection.DaemonInfo{
				testDaemon("react1", true),
			}},
		},
	})
	response := service.Run(context.Background(), Request{
		AppID:        "app-1",
		RuntimeName:  "react1",
		Capabilities: []string{"session"},
	})
	if response.OK {
		t.Fatal("probe unexpectedly passed")
	}
	check := checkByName(t, response, "runtime.capabilities")
	if check.OK || check.Severity != SeverityError {
		t.Fatalf("runtime.capabilities = %+v, want error", check)
	}
}

func TestProbeRuntimeOnlySkipsAppChecks(t *testing.T) {
	service := New(Options{
		Inventory: Inventory{
			LocalDaemons: fakeDaemons{infos: []connection.DaemonInfo{
				testDaemon("echo1", true),
			}},
		},
	})
	response := service.Run(context.Background(), Request{RuntimeName: "echo1"})
	if !response.OK {
		t.Fatalf("probe failed: %+v", response.Checks)
	}
	for _, check := range response.Checks {
		if check.Name == "app.registered" || check.Name == "app.connected" {
			t.Fatalf("runtime-only probe included %q", check.Name)
		}
	}
}

func TestProbeMissingAppIsErrorResponse(t *testing.T) {
	service := New(Options{
		Apps:      fakeApps{appErr: runstore.ErrAppNotFound},
		Inventory: Inventory{LocalApps: fakeAppSource{}},
	})
	response := service.Run(context.Background(), Request{AppID: "missing"})
	if response.OK {
		t.Fatal("probe unexpectedly passed")
	}
	check := checkByName(t, response, "app.registered")
	if check.OK || check.Severity != SeverityError {
		t.Fatalf("app.registered = %+v", check)
	}
}

func TestProbeBindingLookupErrorIsReported(t *testing.T) {
	service := New(Options{
		Apps:     fakeApps{app: testApp(), materials: testMaterials(0)},
		Bindings: fakeBindings{err: errors.New("database unavailable")},
		Inventory: Inventory{
			LocalApps: fakeAppSource{count: 1},
		},
	})
	response := service.Run(context.Background(), Request{AppID: "app-1"})
	if response.OK {
		t.Fatal("probe unexpectedly passed")
	}
	check := checkByName(t, response, "runtime.binding")
	if check.OK || check.Severity != SeverityError {
		t.Fatalf("runtime.binding = %+v", check)
	}
}
