// Levier — internal/controlplane/control
//
// Scheduler table tests.
//
// Copyright 2026 The Levier Authors.
package control

import (
	"slices"
	"testing"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
)

func candidate(id string, runtimeType runtimev1.RuntimeType, running, max int32, labels map[string]string, runtimeName string) Candidate {
	return Candidate{
		DaemonID: id, RuntimeName: runtimeName, RuntimeType: runtimeType, Healthy: true,
		RunningCount: running, MaxConcurrentRuns: max,
		Labels: labels,
	}
}

func capped(id, runtimeName string, capabilities map[string]string) Candidate {
	return Candidate{
		DaemonID: id, RuntimeName: runtimeName, Healthy: true,
		MaxConcurrentRuns: 4,
		Capabilities:      capabilities,
	}
}

// typedCapped builds a daemon with a real runtime type. The type is derived
// from the capabilities, so a session-capable daemon reports LONGTERM — the
// case that a type comparison would wrongly exclude from a plain run.
func typedCapped(
	id, runtimeName string,
	runtimeType runtimev1.RuntimeType,
	capabilities map[string]string,
) Candidate {
	candidate := capped(id, runtimeName, capabilities)
	candidate.RuntimeType = runtimeType
	return candidate
}

func TestSelectIgnoresDerivedRuntimeTypeWhenCapabilitiesAreAdvertised(t *testing.T) {
	candidates := []Candidate{
		typedCapped("echo", "echo1", runtimev1.RuntimeType_NORMAL, nil),
		typedCapped("react", "react1", runtimev1.RuntimeType_LONGTERM, map[string]string{
			"checkpoint": "true", "session": "true",
		}),
	}

	// A plain run derives the NORMAL type but asks for no capability. The
	// session-capable daemon must still be eligible: its LONGTERM label is a
	// consequence of the capabilities, not a restriction.
	id, ok := Select(candidates, PlacementRequest{
		Runtime:              runtimev1.RuntimeType_NORMAL,
		RuntimeName:          "react1",
		RequiredCapabilities: nil,
	})
	if !ok || id != "react" {
		t.Fatalf("plain run on a capability-rich daemon = %q, %v, want react", id, ok)
	}

	// A session run asks for the capability and lands there too.
	id, ok = Select(candidates, PlacementRequest{
		Runtime:              runtimev1.RuntimeType_LONGTERM,
		RuntimeName:          "react1",
		RequiredCapabilities: []string{"session"},
	})
	if !ok || id != "react" {
		t.Fatalf("session run = %q, %v, want react", id, ok)
	}

	// A daemon that advertises nothing keeps the legacy type comparison, so a
	// sandbox run never lands on the plain normal daemon.
	if _, ok := Select(candidates, PlacementRequest{
		Runtime:     runtimev1.RuntimeType_SANDBOX,
		RuntimeName: "echo1",
	}); ok {
		t.Fatal("legacy sandbox run matched a normal daemon")
	}
}

// TestSelectMatchesAdditiveCapabilities covers the reason capabilities replaced
// the single-value runtime type: session, sandbox, and the rest must be able to
// coexist on one daemon and be requested in any combination.
func TestSelectMatchesAdditiveCapabilities(t *testing.T) {
	candidates := []Candidate{
		capped("plain", "echo1", nil),
		capped("session-only", "echo1", map[string]string{"session": "true", "checkpoint": "true"}),
		capped("everything", "echo1", map[string]string{
			"session": "true", "sandbox": "true", "checkpoint": "true",
			"waiting": "true", "runtime_tools": "true",
		}),
	}

	tests := []struct {
		name     string
		required []string
		allowed  []string
		ok       bool
	}{
		{
			name:    "no requirement can use any daemon",
			allowed: []string{"plain", "session-only", "everything"},
			ok:      true,
		},
		{
			name:     "session request",
			required: []string{"session"},
			allowed:  []string{"session-only", "everything"},
			ok:       true,
		},
		{
			name:     "sandbox request",
			required: []string{"sandbox"},
			allowed:  []string{"everything"},
			ok:       true,
		},
		{
			// The whole point: two abilities that used to be mutually exclusive
			// can be requested together.
			name:     "session plus sandbox",
			required: []string{"sandbox", "session"},
			allowed:  []string{"everything"},
			ok:       true,
		},
		{
			name:     "unsatisfiable",
			required: []string{"providers"},
			ok:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, ok := Select(candidates, PlacementRequest{
				RuntimeName:          "echo1",
				RequiredCapabilities: tt.required,
			})
			if ok != tt.ok {
				t.Fatalf("Select() ok = %v, want %v (id %q)", ok, tt.ok, id)
			}
			if !ok {
				return
			}
			if !slices.Contains(tt.allowed, id) {
				t.Fatalf("Select() = %q, want one of %v", id, tt.allowed)
			}
		})
	}
}

func TestSelectFiltersAndLeastLoaded(t *testing.T) {
	candidates := []Candidate{
		candidate("d1", runtimev1.RuntimeType_NORMAL, 3, 4, map[string]string{"pool": "a"}, "echo1"),
		candidate("d2", runtimev1.RuntimeType_NORMAL, 0, 4, map[string]string{"pool": "a"}, "echo1"),
		candidate("d3", runtimev1.RuntimeType_SANDBOX, 0, 4, map[string]string{"pool": "b"}, "echo1"),
		candidate("d4", runtimev1.RuntimeType_NORMAL, 0, 4, map[string]string{"pool": "b"}, "react1"),
	}

	tests := []struct {
		name    string
		request PlacementRequest
		wantID  string
		wantOK  bool
	}{
		{
			name:    "least loaded normal echo pool a",
			request: PlacementRequest{Runtime: runtimev1.RuntimeType_NORMAL, RuntimeName: "echo1", Labels: map[string]string{"pool": "a"}},
			wantID:  "d2", wantOK: true,
		},
		{
			name:    "runtime filter",
			request: PlacementRequest{Runtime: runtimev1.RuntimeType_SANDBOX, RuntimeName: "echo1"},
			wantID:  "d3", wantOK: true,
		},
		{
			name:    "runtime name filter",
			request: PlacementRequest{Runtime: runtimev1.RuntimeType_NORMAL, RuntimeName: "react1"},
			wantID:  "d4", wantOK: true,
		},
		{
			// A plain run requires nothing, and capabilities never exclude one
			// another, so a daemon that *can* sandbox may still run it.
			name:    "plain request may use a sandbox daemon",
			request: PlacementRequest{Runtime: runtimev1.RuntimeType_NORMAL, RuntimeName: "echo1", Labels: map[string]string{"pool": "b"}},
			wantID:  "d3", wantOK: true,
		},
		{
			name:    "no daemon matches the labels",
			request: PlacementRequest{Runtime: runtimev1.RuntimeType_NORMAL, RuntimeName: "echo1", Labels: map[string]string{"pool": "missing"}},
			wantID:  "", wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, ok := Select(candidates, tt.request)
			if id != tt.wantID || ok != tt.wantOK {
				t.Fatalf("Select() = %q, %v; want %q, %v", id, ok, tt.wantID, tt.wantOK)
			}
		})
	}
}

func TestSelectRefusesToFallBackOffAStickyDaemon(t *testing.T) {
	candidates := []Candidate{
		capped("holder", "react1", map[string]string{"session": "true"}),
		capped("stranger", "react1", map[string]string{"session": "true"}),
	}

	// The daemon that holds the conversation is gone: no other daemon may take
	// the run, or it would answer from an empty history.
	if _, ok := Select(candidates, PlacementRequest{
		RuntimeName:          "react1",
		RequiredCapabilities: []string{"session"},
		StickyDaemonID:       "gone",
		RequireSticky:        true,
	}); ok {
		t.Fatal("a stranger was picked for a sticky-required run")
	}

	// When the holder is present it is chosen even though it is not the least
	// loaded, because nobody else may take the run.
	if id, ok := Select(candidates, PlacementRequest{
		RuntimeName:          "react1",
		RequiredCapabilities: []string{"session"},
		StickyDaemonID:       "holder",
		RequireSticky:        true,
	}); !ok || id != "holder" {
		t.Fatalf("sticky pick = %q, %v, want holder", id, ok)
	}
}

func TestSelectFullCapacity(t *testing.T) {
	candidates := []Candidate{
		candidate("d1", runtimev1.RuntimeType_NORMAL, 4, 4, nil, "echo1"),
		candidate("d2", runtimev1.RuntimeType_NORMAL, 2, 2, nil, "echo1"),
	}
	if id, ok := Select(candidates, PlacementRequest{
		Runtime: runtimev1.RuntimeType_NORMAL, RuntimeName: "echo1",
	}); ok {
		t.Fatalf("Select() = %q, true; want no daemon", id)
	}
}

func TestSelectStickyAndFallback(t *testing.T) {
	candidates := []Candidate{
		candidate("d1", runtimev1.RuntimeType_LONGTERM, 3, 4, nil, "react1"),
		candidate("d2", runtimev1.RuntimeType_LONGTERM, 0, 4, nil, "react1"),
	}

	id, ok := Select(candidates, PlacementRequest{
		Runtime: runtimev1.RuntimeType_LONGTERM, RuntimeName: "react1", StickyDaemonID: "d1",
	})
	if !ok || id != "d1" {
		t.Fatalf("sticky Select() = %q, %v; want d1", id, ok)
	}

	full := []Candidate{
		candidate("d1", runtimev1.RuntimeType_LONGTERM, 4, 4, nil, "react1"),
		candidate("d2", runtimev1.RuntimeType_LONGTERM, 0, 4, nil, "react1"),
	}
	id, ok = Select(full, PlacementRequest{
		Runtime: runtimev1.RuntimeType_LONGTERM, RuntimeName: "react1", StickyDaemonID: "d1",
	})
	if !ok || id != "d2" {
		t.Fatalf("sticky fallback = %q, %v; want d2", id, ok)
	}

	unhealthy := []Candidate{
		{DaemonID: "d1", RuntimeType: runtimev1.RuntimeType_LONGTERM, RuntimeName: "react1", MaxConcurrentRuns: 4, Healthy: false},
		candidate("d2", runtimev1.RuntimeType_LONGTERM, 0, 4, nil, "react1"),
	}
	id, ok = Select(unhealthy, PlacementRequest{
		Runtime: runtimev1.RuntimeType_LONGTERM, RuntimeName: "react1", StickyDaemonID: "d1",
	})
	if !ok || id != "d2" {
		t.Fatalf("unhealthy sticky fallback = %q, %v; want d2", id, ok)
	}
}
