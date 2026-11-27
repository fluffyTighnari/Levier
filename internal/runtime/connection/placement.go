// Levier — connection
//
// Split from daemonhub.go (P8R.3).
// Copyright 2026 The Levier Authors.
package connection

import (
	"sort"
	"strings"
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/capability"
)

// Reserve reserves one run slot on a daemon.
func (h *Hub) Reserve(daemonID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	conn := h.daemons[daemonID]
	if conn == nil {
		return false
	}
	maxRuns := conn.info.MaxConcurrentRuns
	if maxRuns <= 0 {
		maxRuns = 1
	}
	if effectiveRunning(conn.info) >= maxRuns {
		return false
	}
	conn.info.Reserved++
	return true
}

// Release releases one reserved run slot.
func (h *Hub) Release(daemonID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	conn := h.daemons[daemonID]
	if conn != nil && conn.info.Reserved > 0 {
		conn.info.Reserved--
	}
}

// Get returns a daemon registration snapshot.
func (h *Hub) Get(daemonID string) (DaemonInfo, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	conn := h.daemons[daemonID]
	if conn == nil {
		return DaemonInfo{}, false
	}
	info := cloneInfo(conn.info)
	info.Healthy = h.healthy(conn.info, h.cfg.Now())
	return info, true
}

// List returns registrations sorted by daemon_id.
func (h *Hub) List() []DaemonInfo {
	h.mu.RLock()
	defer h.mu.RUnlock()
	now := h.cfg.Now()
	result := make([]DaemonInfo, 0, len(h.daemons))
	for _, conn := range h.daemons {
		info := cloneInfo(conn.info)
		info.Healthy = h.healthy(conn.info, now)
		result = append(result, info)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].DaemonID < result[j].DaemonID
	})
	return result
}

// Count returns the number of active daemon streams.
func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.daemons)
}

// PickHealthy returns the least-loaded matching daemon.
//
// A daemon matches when it is healthy, carries the requested name and labels,
// and advertises every required capability. Capabilities are additive, so a
// daemon that supports several of them can serve any request for a subset.
func (h *Hub) PickHealthy(
	runtimeType runtimev1.RuntimeType,
	runtimeName string,
	labels map[string]string,
	requiredCapabilities []string,
) (string, bool) {
	now := h.cfg.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()

	bestID := ""
	bestScore := 0.0
	for _, conn := range h.daemons {
		info := conn.info
		if !h.healthy(info, now) {
			continue
		}
		// Capabilities are the hard filter; the runtime type stands for a
		// capability set on daemons and requests that predate them. Keep this
		// in step with control.matchesCapabilities.
		if capability.Missing(
			advertisedCapabilities(info),
			requiredCapabilityNames(runtimeType, requiredCapabilities),
		) != "" {
			continue
		}
		if runtimeName != "" && info.RuntimeName != runtimeName {
			continue
		}
		if !labelsMatch(info.Labels, labels) {
			continue
		}
		maxRuns := info.MaxConcurrentRuns
		if maxRuns <= 0 {
			maxRuns = 1
		}
		if effectiveRunning(info) >= maxRuns {
			continue
		}
		score := float64(effectiveRunning(info)) / float64(maxRuns)
		if bestID == "" || score < bestScore {
			bestID = info.DaemonID
			bestScore = score
		}
	}
	return bestID, bestID != ""
}

// Capabilities returns what one daemon advertised in its Hello, or nil when the
// daemon is not connected here.
func (h *Hub) Capabilities(daemonID string) map[string]string {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	conn, ok := h.daemons[daemonID]
	if !ok {
		return nil
	}
	return cloneStringMap(conn.info.Capabilities)
}

// Sweep removes daemons whose last heartbeat exceeds HeartbeatTimeout.
func (h *Hub) Sweep(now time.Time) {
	h.mu.Lock()
	stale := make([]*daemonConn, 0)
	for daemonID, conn := range h.daemons {
		last := conn.info.LastHeartbeat
		if last.IsZero() {
			last = conn.info.ConnectedAt
		}
		if now.Sub(last) > h.cfg.HeartbeatTimeout {
			delete(h.daemons, daemonID)
			stale = append(stale, conn)
		}
	}
	h.mu.Unlock()
	for _, conn := range stale {
		conn.close()
		h.notifyOfflineInfo(conn.info)
	}
}

func (h *Hub) reaper() {
	ticker := time.NewTicker(h.cfg.HeartbeatCheckPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case <-ticker.C:
			h.Sweep(h.cfg.Now())
		}
	}
}

// advertisedCapabilities reads what a daemon can serve. Daemons older than
// capabilities only declare a single placement type, which stands for the same
// thing, so it is translated rather than special-cased.
func advertisedCapabilities(info DaemonInfo) map[string]string {
	if len(info.Capabilities) > 0 {
		return info.Capabilities
	}
	return capabilitySet(legacyTypeName(info.RuntimeType))
}

// requiredCapabilityNames reads what a run needs. A request that names no
// capability but does name a legacy type is asking for that type's set.
func requiredCapabilityNames(
	runtimeType runtimev1.RuntimeType,
	required []string,
) []string {
	if len(required) > 0 {
		return required
	}
	if runtimeType == runtimev1.RuntimeType_RUNTIME_TYPE_UNSPECIFIED {
		return nil
	}
	return nilIfEmpty(capabilitySet(legacyTypeName(runtimeType)))
}

// nilIfEmpty keeps the "no requirement" signal a nil slice, not an empty map.
func nilIfEmpty(advertised map[string]string) []string {
	if len(advertised) == 0 {
		return nil
	}
	names := make([]string, 0, len(advertised))
	for name := range advertised {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func legacyTypeName(value runtimev1.RuntimeType) string {
	return strings.ToLower(strings.TrimPrefix(value.String(), "RUNTIME_TYPE_"))
}

func capabilitySet(legacyType string) map[string]string {
	names, ok := capability.FromLegacyType(legacyType)
	if !ok || len(names) == 0 {
		return nil
	}
	advertised := make(map[string]string, len(names))
	for _, name := range names {
		advertised[name] = "true"
	}
	return advertised
}

func cloneInfo(info DaemonInfo) DaemonInfo {
	info.Labels = cloneStringMap(info.Labels)
	info.Capabilities = cloneStringMap(info.Capabilities)
	info.RunningRuns = append([]RunRef(nil), info.RunningRuns...)
	return info
}

func cloneStringMap(value map[string]string) map[string]string {
	if value == nil {
		return map[string]string{}
	}
	result := make(map[string]string, len(value))
	for key, item := range value {
		result[key] = item
	}
	return result
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func labelsMatch(have, want map[string]string) bool {
	for key, value := range want {
		if have[key] != value {
			return false
		}
	}
	return true
}
