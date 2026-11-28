// Levier — internal/contract/capability
//
// The closed vocabulary of runtime capabilities.
//
// Copyright 2026 The Levier Authors.
package capability

import (
	"fmt"
	"sort"
	"strings"
)

// Names accepted in a runtime manifest or a run request.
//
// providers means "this runtime may ignore the model the platform sends and use
// its own configuration instead". It is descriptive only: the platform always
// sends its resolved model profile, key included, and a runtime that wants a
// different model simply does not use it.
const (
	Checkpoint   = "checkpoint"
	CustomEvents = "custom_events"
	RuntimeTools = "runtime_tools"
	Providers    = "providers"
	Waiting      = "waiting"
	Sandbox      = "sandbox"
	Session      = "session"
)

// All lists every capability name in canonical order.
var All = []string{Checkpoint, CustomEvents, RuntimeTools, Providers, Waiting, Sandbox, Session}

// ErrUnknown reports a capability name outside the vocabulary.
var ErrUnknown = fmt.Errorf("unknown capability")

// legacyTypeCapabilities maps the retired single-value placement type onto the
// capabilities that replaced it.
var legacyTypeCapabilities = map[string][]string{
	"normal":   {},
	"sandbox":  {Sandbox},
	"longterm": {Session},
}

// Valid reports whether name is a known capability.
func Valid(name string) bool {
	for _, known := range All {
		if known == name {
			return true
		}
	}
	return false
}

// Normalize validates names, expands the implied capabilities, and returns them
// sorted and de-duplicated.
//
// Capabilities are additive, so any combination is valid. Waiting implies
// checkpoint: a paused run must persist state before it stops.
func Normalize(names []string) ([]string, error) {
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !Valid(name) {
			return nil, fmt.Errorf("%w: %q", ErrUnknown, name)
		}
		seen[name] = struct{}{}
	}
	if _, ok := seen[Waiting]; ok {
		seen[Checkpoint] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for name := range seen {
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

// FromLegacyType returns the capabilities a retired runtime.type value stands
// for. The boolean is false when the value is not a known legacy type, which
// lets callers reject a typo instead of silently dropping the requirement.
func FromLegacyType(runtimeType string) ([]string, bool) {
	names, ok := legacyTypeCapabilities[strings.ToLower(strings.TrimSpace(runtimeType))]
	if !ok {
		return nil, false
	}
	return append(make([]string, 0, len(names)), names...), true
}

// LegacyTypeFor derives the compatibility runtime.type value for a capability
// set, so an older control plane still reads something sensible.
func LegacyTypeFor(names []string) string {
	if contains(names, Sandbox) {
		return "sandbox"
	}
	if contains(names, Session) {
		return "longterm"
	}
	return "normal"
}

// Enabled reports whether a runtime advertised one capability.
func Enabled(advertised map[string]string, name string) bool {
	value, ok := advertised[name]
	return ok && strings.EqualFold(strings.TrimSpace(value), "true")
}

// Missing returns the first required capability the runtime did not advertise,
// or an empty string when the runtime satisfies every requirement.
func Missing(advertised map[string]string, required []string) string {
	for _, name := range required {
		if !Enabled(advertised, name) {
			return name
		}
	}
	return ""
}

// Encode renders a capability set for storage as a comma-separated list.
func Encode(names []string) string {
	return strings.Join(names, ",")
}

// Decode parses a stored capability set. Blank entries are skipped so an empty
// column means "no requirement".
func Decode(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name != "" {
			result = append(result, name)
		}
	}
	if len(result) == 0 {
		return nil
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
