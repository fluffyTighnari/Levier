// Levier — read-only connectivity probes.
//
// A probe never starts a process, creates a Run, calls a model, or executes a
// tool. It answers three questions from the control plane's point of view:
// is the App connected, is the selected Runtime healthy, and does the
// configuration match the capabilities the caller asked for.
//
// Copyright 2026 The Levier Authors.
package probe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
	"github.com/fluffyTighnari/levier/internal/state/cluster"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// Check severities distinguish a broken configuration from a resource that is
// simply not online yet.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Request is the POST /admin/probes body.
type Request struct {
	AppID        string   `json:"app_id,omitempty"`
	RuntimeName  string   `json:"runtime_name,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Check is one named probe result. Fix is an operator-facing next step.
type Check struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Severity string `json:"severity"`
	Detail   string `json:"detail,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

// Response is the POST /admin/probes result.
type Response struct {
	OK            bool    `json:"ok"`
	AppID         string  `json:"app_id,omitempty"`
	RuntimeName   string  `json:"runtime_name,omitempty"`
	RuntimeSource string  `json:"runtime_source,omitempty"`
	Checks        []Check `json:"checks"`
	DurationMS    int64   `json:"duration_ms"`
}

// AppLookup is the App/catalog subset used by a probe.
type AppLookup interface {
	GetApp(ctx context.Context, appID string) (runstore.App, error)
	AssembleTaskMaterials(ctx context.Context, appID string) (register.TaskMaterials, error)
}

// BindingLookup resolves an App's default Runtime binding.
type BindingLookup interface {
	GetAppBinding(ctx context.Context, appID string) (register.AppBinding, error)
}

// AppConnectionSource is the in-process App presence source (roles: [all]).
type AppConnectionSource interface {
	Count(appID string) int
}

// DaemonSource is the in-process Runtime presence source (roles: [all]).
type DaemonSource interface {
	List() []connection.DaemonInfo
}

// ClusterSource is the shared PostgreSQL presence source used when the API
// process does not own the WebSocket or daemon connections.
type ClusterSource interface {
	ListAppConnections(ctx context.Context, appID, tenantID string) ([]cluster.AppConnection, error)
	ListOnlineRuntimes(ctx context.Context) ([]cluster.RuntimeConnection, error)
}

// ErrNoInventory reports that this process has neither a local connection hub
// nor a shared connection registry.
var ErrNoInventory = errors.New("probe: connection inventory is not configured")

// Inventory is the adapter over local hubs or PostgreSQL connection leases.
// Local sources are used in the single-process deployment; Cluster is used by
// the split control/api role, which does not own either connection type.
type Inventory struct {
	LocalApps    AppConnectionSource
	LocalDaemons DaemonSource
	Cluster      ClusterSource
}

// AppConnections returns the number of live App WebSocket connections.
func (i Inventory) AppConnections(ctx context.Context, appID, tenantID string) (int, error) {
	switch {
	case i.LocalApps != nil:
		return i.LocalApps.Count(appID), nil
	case i.Cluster != nil:
		connections, err := i.Cluster.ListAppConnections(ctx, appID, tenantID)
		if err != nil {
			return 0, err
		}
		return len(connections), nil
	default:
		return 0, ErrNoInventory
	}
}

// AppConnectionDetail is one live App connection without secret material.
type AppConnectionDetail struct {
	ConnectionID string    `json:"connection_id"`
	RunnerID     string    `json:"runner_id,omitempty"`
	SpecName     string    `json:"spec_name,omitempty"`
	ConnectedAt  time.Time `json:"connected_at"`
}

// AppConnectionDetails returns live connection source metadata for one App.
func (i Inventory) AppConnectionDetails(ctx context.Context, appID, tenantID string) ([]AppConnectionDetail, error) {
	switch {
	case i.LocalApps != nil:
		source, ok := i.LocalApps.(interface {
			ListAppConnectionDetails(string) []connection.AppConnectionInfo
		})
		if !ok {
			return nil, nil
		}
		infos := source.ListAppConnectionDetails(appID)
		details := make([]AppConnectionDetail, 0, len(infos))
		for _, info := range infos {
			details = append(details, AppConnectionDetail{
				ConnectionID: info.ConnectionID,
				RunnerID:     info.RunnerID,
				SpecName:     info.SpecName,
				ConnectedAt:  info.ConnectedAt,
			})
		}
		return details, nil
	case i.Cluster != nil:
		connections, err := i.Cluster.ListAppConnections(ctx, appID, tenantID)
		if err != nil {
			return nil, err
		}
		details := make([]AppConnectionDetail, 0, len(connections))
		for _, item := range connections {
			details = append(details, AppConnectionDetail{
				ConnectionID: item.ConnectionID,
				RunnerID:     item.RunnerID,
				SpecName:     item.SpecName,
				ConnectedAt:  item.ConnectedAt,
			})
		}
		return details, nil
	default:
		return nil, ErrNoInventory
	}
}

// Runtime is one connected Runtime instance in a deployment-neutral shape.
type Runtime struct {
	DaemonID          string
	RuntimeName       string
	RuntimeType       string
	Status            string
	Healthy           bool
	MaxConcurrentRuns int
	Running           int
	Reserved          int
	Available         int
	Capabilities      map[string]string
	ConnectedAt       time.Time
	LastHeartbeat     time.Time
}

// Runtimes returns the currently connected Runtime instances.
func (i Inventory) Runtimes(ctx context.Context) ([]Runtime, error) {
	switch {
	case i.LocalDaemons != nil:
		infos := i.LocalDaemons.List()
		result := make([]Runtime, 0, len(infos))
		for _, info := range infos {
			maxRuns := info.MaxConcurrentRuns
			if maxRuns <= 0 {
				maxRuns = 1
			}
			used := info.RunningCount
			if info.Reserved > used {
				used = info.Reserved
			}
			available := maxRuns - used
			if available < 0 {
				available = 0
			}
			result = append(result, Runtime{
				DaemonID:          info.DaemonID,
				RuntimeName:       info.RuntimeName,
				RuntimeType:       info.RuntimeType.String(),
				Status:            info.Status,
				Healthy:           info.Healthy,
				MaxConcurrentRuns: int(maxRuns),
				Running:           int(info.RunningCount),
				Reserved:          int(info.Reserved),
				Available:         int(available),
				Capabilities:      info.Capabilities,
				ConnectedAt:       info.ConnectedAt,
				LastHeartbeat:     info.LastHeartbeat,
			})
		}
		return result, nil
	case i.Cluster != nil:
		connections, err := i.Cluster.ListOnlineRuntimes(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]Runtime, 0, len(connections))
		for _, conn := range connections {
			maxRuns := conn.MaxConcurrentRuns
			if maxRuns <= 0 {
				maxRuns = 1
			}
			used := conn.RunningCount
			if conn.Reserved > used {
				used = conn.Reserved
			}
			available := maxRuns - used
			if available < 0 {
				available = 0
			}
			result = append(result, Runtime{
				DaemonID:          conn.DaemonID,
				RuntimeName:       conn.RuntimeName,
				RuntimeType:       conn.RuntimeType,
				Status:            conn.Status,
				Healthy:           conn.Status == cluster.StatusOnline,
				MaxConcurrentRuns: maxRuns,
				Running:           conn.RunningCount,
				Reserved:          conn.Reserved,
				Available:         available,
				Capabilities:      conn.Capabilities,
				ConnectedAt:       conn.ConnectedAt,
				LastHeartbeat:     conn.LastHeartbeatAt,
			})
		}
		return result, nil
	default:
		return nil, ErrNoInventory
	}
}

// Options wires a probe service.
type Options struct {
	Apps      AppLookup
	Bindings  BindingLookup
	Inventory Inventory
	Now       func() time.Time
}

// Service runs read-only probes.
type Service struct {
	apps      AppLookup
	bindings  BindingLookup
	inventory Inventory
	now       func() time.Time
}

// New returns a probe service. A nil Now uses the wall clock.
func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		apps:      opts.Apps,
		bindings:  opts.Bindings,
		inventory: opts.Inventory,
		now:       opts.Now,
	}
}

// Run executes one probe. It returns a diagnostic response for both healthy
// and broken configurations; only malformed requests are rejected by the HTTP
// layer before this point.
func (s *Service) Run(ctx context.Context, request Request) Response {
	started := s.now()
	response := Response{
		AppID:         strings.TrimSpace(request.AppID),
		RuntimeSource: "none",
		Checks:        make([]Check, 0, 10),
	}
	add := func(name string, ok bool, severity, detail, fix string) {
		response.Checks = append(response.Checks, Check{
			Name:     name,
			OK:       ok,
			Severity: severity,
			Detail:   detail,
			Fix:      fix,
		})
	}

	var app runstore.App
	appLoaded := false
	localTools := 0
	if response.AppID != "" {
		if s.apps == nil {
			add("app.registered", false, SeverityError,
				"App inventory is not configured", "upgrade the control plane")
		} else {
			loaded, err := s.apps.GetApp(ctx, response.AppID)
			switch {
			case errors.Is(err, runstore.ErrAppNotFound):
				add("app.registered", false, SeverityError,
					"App not found", "check app_id, or create the App first")
			case err != nil:
				add("app.registered", false, SeverityError,
					"read App failed: "+err.Error(), "retry")
			case loaded.Status != "active":
				add("app.registered", false, SeverityError,
					fmt.Sprintf("App status is %q, want active", loaded.Status), "activate the App")
			default:
				app = loaded
				appLoaded = true
				add("app.registered", true, SeverityInfo,
					"App is registered and active", "")
			}
		}

		if s.apps != nil && appLoaded {
			materials, err := s.apps.AssembleTaskMaterials(ctx, response.AppID)
			if err != nil {
				add("app.catalog", false, SeverityWarning,
					"read App catalog failed: "+err.Error(), "retry")
			} else {
				for _, tool := range materials.Tools {
					if tool.Scope == "local" {
						localTools++
					}
				}
				add("app.catalog", true, SeverityInfo,
					fmt.Sprintf("%d local tool(s), %d MCP ref(s)", localTools, len(materials.MCPBindings)), "")
			}

			tenantID := runstore.DefaultTenantID
			if app.TenantID != "" {
				tenantID = app.TenantID
			}
			count, err := s.inventory.AppConnections(ctx, response.AppID, tenantID)
			switch {
			case errors.Is(err, ErrNoInventory):
				add("app.connected", false, SeverityWarning,
					"App connection inventory is not configured",
					"run the control plane with roles: [all], or use a shared connection registry")
			case err != nil:
				add("app.connected", false, SeverityWarning,
					"read App connections failed: "+err.Error(), "retry")
			case count > 0:
				add("app.connected", true, SeverityInfo,
					fmt.Sprintf("%d live WebSocket connection(s)", count), "")
			case localTools > 0:
				add("app.connected", false, SeverityError,
					"0 live WebSocket connections; this App declares local tools",
					"run `levier dev` in the App project, or start the App with `--with-app`")
			default:
				add("app.connected", false, SeverityWarning,
					"0 live WebSocket connections; the App is offline (local tools are learned when it connects)",
					"start the App with `levier dev` before running or testing a Pair")
			}
		}
	}

	runtimeName := strings.TrimSpace(request.RuntimeName)
	runtimeSource := "request"
	if runtimeName == "" && response.AppID != "" && s.bindings != nil {
		binding, err := s.bindings.GetAppBinding(ctx, response.AppID)
		switch {
		case err == nil:
			runtimeName = strings.TrimSpace(binding.RuntimeName)
			runtimeSource = "app_binding"
		case errors.Is(err, register.ErrAppBindingNotFound), errors.Is(err, runstore.ErrAppNotFound):
			// No binding: the check below reports the missing target.
		default:
			add("runtime.binding", false, SeverityError,
				"read App binding failed: "+err.Error(), "retry")
		}
	}
	if runtimeName == "" {
		add("runtime.requested", false, SeverityError,
			"no runtime_name and no App default Runtime binding",
			"set a default Runtime in Apps, or pass runtime_name")
	} else {
		response.RuntimeName = runtimeName
		response.RuntimeSource = runtimeSource
		add("runtime.requested", true, SeverityInfo,
			fmt.Sprintf("%s (%s)", runtimeName, runtimeSource), "")
		s.checkRuntime(ctx, runtimeName, request.Capabilities, add)
	}

	response.OK = true
	for _, check := range response.Checks {
		if !check.OK {
			response.OK = false
			break
		}
	}
	response.DurationMS = s.now().Sub(started).Milliseconds()
	if response.DurationMS < 0 {
		response.DurationMS = 0
	}
	return response
}

func (s *Service) checkRuntime(
	ctx context.Context,
	runtimeName string,
	requestedCapabilities []string,
	add func(name string, ok bool, severity, detail, fix string),
) {
	required, err := capability.Normalize(requestedCapabilities)
	if err != nil {
		add("runtime.capabilities", false, SeverityError,
			err.Error(), "use capability names from the published vocabulary")
		return
	}

	runtimes, err := s.inventory.Runtimes(ctx)
	if errors.Is(err, ErrNoInventory) {
		add("runtime.online", false, SeverityWarning,
			"Runtime inventory is not configured",
			"run the control plane with roles: [all], or use a shared connection registry")
		return
	}
	if err != nil {
		add("runtime.online", false, SeverityWarning,
			"read Runtime connections failed: "+err.Error(), "retry")
		return
	}

	matching := make([]Runtime, 0, len(runtimes))
	for _, runtime := range runtimes {
		if runtime.RuntimeName == runtimeName {
			matching = append(matching, runtime)
		}
	}
	if len(matching) == 0 {
		add("runtime.online", false, SeverityWarning,
			fmt.Sprintf("0 live instance(s) for runtime %q", runtimeName),
			"start the Runtime (`docker compose up -d react-runtime` or `levier runtime start`)")
		add("runtime.healthy", false, SeverityWarning,
			"not checked: no live instance", "")
		s.addUncheckedCapabilities(required, add)
		add("runtime.capacity", false, SeverityWarning,
			"not checked: no live instance", "")
		return
	}
	add("runtime.online", true, SeverityInfo,
		fmt.Sprintf("%d live instance(s) for runtime %q", len(matching), runtimeName), "")

	healthy := make([]Runtime, 0, len(matching))
	for _, runtime := range matching {
		if runtime.Healthy {
			healthy = append(healthy, runtime)
		}
	}
	if len(healthy) == 0 {
		add("runtime.healthy", false, SeverityWarning,
			fmt.Sprintf("0 healthy instance(s) for runtime %q", runtimeName),
			"check the Runtime heartbeat and logs")
		s.addUncheckedCapabilities(required, add)
		add("runtime.capacity", false, SeverityWarning,
			"not checked: no healthy instance", "")
		return
	}
	add("runtime.healthy", true, SeverityInfo,
		fmt.Sprintf("%d healthy instance(s) for runtime %q", len(healthy), runtimeName), "")

	capable := healthy
	if len(required) > 0 {
		capable = make([]Runtime, 0, len(healthy))
		for _, runtime := range healthy {
			if capability.Missing(runtime.Capabilities, required) == "" {
				capable = append(capable, runtime)
			}
		}
		if len(capable) == 0 {
			add("runtime.capabilities", false, SeverityError,
				fmt.Sprintf("no healthy instance advertises %s", strings.Join(required, ", ")),
				"start a Runtime with the required capabilities, or choose another runtime")
			add("runtime.capacity", false, SeverityWarning,
				"not checked: no capable instance", "")
			return
		}
		add("runtime.capabilities", true, SeverityInfo,
			fmt.Sprintf("%d capable instance(s): %s", len(capable), strings.Join(required, ", ")), "")
	} else {
		add("runtime.capabilities", true, SeverityInfo,
			"no capabilities requested", "")
	}

	available := 0
	for _, runtime := range capable {
		available += runtime.Available
	}
	if available == 0 {
		add("runtime.capacity", false, SeverityWarning,
			"0 available slots",
			"wait for a Run to finish, or add another Runtime instance")
		return
	}
	add("runtime.capacity", true, SeverityInfo,
		fmt.Sprintf("%d available slot(s)", available), "")
}

func (s *Service) addUncheckedCapabilities(
	required []string,
	add func(name string, ok bool, severity, detail, fix string),
) {
	if len(required) == 0 {
		add("runtime.capabilities", true, SeverityInfo,
			"no capabilities requested", "")
		return
	}
	add("runtime.capabilities", false, SeverityWarning,
		"not checked: runtime offline", "")
}
