// Levier — internal/controlplane/control
//
// Run placement scheduler.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"slices"
	"sort"
	"strings"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
	"github.com/fluffyTighnari/levier/internal/contract/capability"
	"github.com/fluffyTighnari/levier/internal/runtime/connection"
)

// PlacementRequest describes one scheduling decision.
//
// RequiredCapabilities are additive: a daemon is eligible when it advertises
// every one of them, and any combination is valid.
type PlacementRequest struct {
	Runtime              runtimev1.RuntimeType
	RuntimeName          string
	RequiredCapabilities []string
	Labels               map[string]string
	StickyDaemonID       string
	// RequireSticky forbids any daemon other than StickyDaemonID. A session run
	// needs it: the conversation is on that daemon, and another one would answer
	// from an empty history.
	RequireSticky    bool
	ExcludeDaemonIDs map[string]struct{}
}

// Candidate is one schedulable daemon snapshot.
type Candidate struct {
	DaemonID          string
	RuntimeName       string
	RuntimeType       runtimev1.RuntimeType
	Capabilities      map[string]string
	Labels            map[string]string
	MaxConcurrentRuns int32
	RunningCount      int32
	Healthy           bool
}

// Scheduler chooses a daemon for one placement request.
type Scheduler interface {
	Pick(request PlacementRequest) (daemonID string, ok bool)
}

// Select implements filtering, longterm stickiness, and least-loaded choice.
func Select(candidates []Candidate, request PlacementRequest) (string, bool) {
	eligible := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !candidateEligible(candidate, request) {
			continue
		}
		eligible = append(eligible, candidate)
	}
	if len(eligible) == 0 {
		return "", false
	}
	for _, candidate := range eligible {
		if candidate.DaemonID == request.StickyDaemonID {
			return candidate.DaemonID, true
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		left := loadRatio(eligible[i])
		right := loadRatio(eligible[j])
		if left == right {
			return eligible[i].DaemonID < eligible[j].DaemonID
		}
		return left < right
	})
	return eligible[0].DaemonID, true
}

// HubScheduler uses a live DaemonHub snapshot.
type HubScheduler struct {
	hub *connection.Hub
}

// NewHubScheduler returns a scheduler backed by the hub.
func NewHubScheduler(hub *connection.Hub) *HubScheduler {
	return &HubScheduler{hub: hub}
}

// Pick implements Scheduler.
func (s *HubScheduler) Pick(request PlacementRequest) (string, bool) {
	if s == nil || s.hub == nil {
		return "", false
	}
	infos := s.hub.List()
	candidates := make([]Candidate, 0, len(infos))
	for _, info := range infos {
		candidates = append(candidates, Candidate{
			DaemonID:          info.DaemonID,
			RuntimeName:       info.RuntimeName,
			RuntimeType:       info.RuntimeType,
			Capabilities:      info.Capabilities,
			Labels:            info.Labels,
			MaxConcurrentRuns: info.MaxConcurrentRuns,
			RunningCount:      maxInt32(info.RunningCount, info.Reserved),
			Healthy:           info.Healthy,
		})
	}
	return Select(candidates, request)
}

func candidateEligible(candidate Candidate, request PlacementRequest) bool {
	if !candidate.Healthy {
		return false
	}
	if _, excluded := request.ExcludeDaemonIDs[candidate.DaemonID]; excluded {
		return false
	}
	if request.RequireSticky && candidate.DaemonID != request.StickyDaemonID {
		return false
	}
	if !matchesCapabilities(candidate, request) {
		return false
	}
	if request.RuntimeName != "" && candidate.RuntimeName != request.RuntimeName {
		return false
	}
	for key, value := range request.Labels {
		if candidate.Labels[key] != value {
			return false
		}
	}
	maxRuns := candidate.MaxConcurrentRuns
	if maxRuns <= 0 {
		maxRuns = 1
	}
	return candidate.RunningCount < maxRuns
}

// matchesCapabilities decides eligibility from the advertised capability set.
//
// Capabilities are the only hard filter: the runtime type is a label derived
// from them, so comparing it as well would exclude a capability-rich daemon
// from a plain run it can obviously serve.
func matchesCapabilities(candidate Candidate, request PlacementRequest) bool {
	return capability.Missing(
		advertisedCapabilities(candidate),
		requiredCapabilities(request),
	) == ""
}

// advertisedCapabilities reads what a daemon can serve. Daemons older than
// capabilities only declare a single placement type, which stands for the same
// thing, so it is translated rather than special-cased.
func advertisedCapabilities(candidate Candidate) map[string]string {
	if len(candidate.Capabilities) > 0 {
		return candidate.Capabilities
	}
	return capabilitySet(legacyTypeName(candidate.RuntimeType))
}

// requiredCapabilities reads what a run needs. A request that names no
// capability but does name a legacy type is asking for that type's set.
func requiredCapabilities(request PlacementRequest) []string {
	if len(request.RequiredCapabilities) > 0 {
		return request.RequiredCapabilities
	}
	if request.Runtime == runtimev1.RuntimeType_RUNTIME_TYPE_UNSPECIFIED {
		return nil
	}
	names, ok := capability.FromLegacyType(legacyTypeName(request.Runtime))
	if !ok {
		return nil
	}
	return names
}

// legacyTypeName turns RUNTIME_TYPE_LONGTERM into "longterm".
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

func maxInt32(left, right int32) int32 {
	if left > right {
		return left
	}
	return right
}

func loadRatio(candidate Candidate) float64 {
	maxRuns := candidate.MaxConcurrentRuns
	if maxRuns <= 0 {
		maxRuns = 1
	}
	return float64(candidate.RunningCount) / float64(maxRuns)
}

func contains(values []string, target string) bool {
	return slices.Contains(values, target)
}
