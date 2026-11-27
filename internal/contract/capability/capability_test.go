// Levier — internal/contract/capability
//
// Capability vocabulary tests.
//
// Copyright 2026 The Levier Authors.
package capability

import (
	"errors"
	"slices"
	"testing"
)

func TestNormalizeAllowsAnyCombination(t *testing.T) {
	normalized, err := Normalize([]string{Session, Sandbox, RuntimeTools, Providers, CustomEvents})
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if !slices.IsSorted(normalized) {
		t.Fatalf("Normalize() = %v, want sorted", normalized)
	}
	// No capability excludes another.
	for _, name := range []string{Session, Sandbox, RuntimeTools, Providers, CustomEvents} {
		if !slices.Contains(normalized, name) {
			t.Fatalf("Normalize() dropped %q: %v", name, normalized)
		}
	}
}

func TestNormalizeWaitingImpliesCheckpoint(t *testing.T) {
	normalized, err := Normalize([]string{Waiting})
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if !slices.Contains(normalized, Checkpoint) {
		t.Fatalf("Normalize() = %v, want checkpoint implied by waiting", normalized)
	}
}

func TestNormalizeDedupesAndSkipsBlanks(t *testing.T) {
	normalized, err := Normalize([]string{" session ", "", Session, "  "})
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if !slices.Equal(normalized, []string{Session}) {
		t.Fatalf("Normalize() = %v, want [session]", normalized)
	}
}

func TestNormalizeRejectsUnknown(t *testing.T) {
	_, err := Normalize([]string{"longterm"})
	if !errors.Is(err, ErrUnknown) {
		t.Fatalf("Normalize() error = %v, want ErrUnknown", err)
	}
}

func TestNormalizeEmptyIsNoRequirement(t *testing.T) {
	normalized, err := Normalize(nil)
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if len(normalized) != 0 {
		t.Fatalf("Normalize() = %v, want empty", normalized)
	}
}

func TestMissingRequiresEveryCapability(t *testing.T) {
	advertised := map[string]string{Session: "true", Checkpoint: "true"}
	if got := Missing(advertised, []string{Session, Checkpoint}); got != "" {
		t.Fatalf("Missing() = %q, want empty", got)
	}
	if got := Missing(advertised, []string{Session, Sandbox}); got != Sandbox {
		t.Fatalf("Missing() = %q, want %q", got, Sandbox)
	}
	if got := Missing(nil, []string{Session}); got != Session {
		t.Fatalf("Missing(nil) = %q, want %q", got, Session)
	}
}

func TestEnabledIsCaseInsensitiveAndRequiresTrue(t *testing.T) {
	advertised := map[string]string{Session: "TRUE", Sandbox: "false"}
	if !Enabled(advertised, Session) {
		t.Fatal("Enabled() = false for TRUE")
	}
	if Enabled(advertised, Sandbox) {
		t.Fatal("Enabled() = true for false")
	}
	if Enabled(advertised, Providers) {
		t.Fatal("Enabled() = true for an absent capability")
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	if got := Encode(nil); got != "" {
		t.Fatalf("Encode(nil) = %q, want empty", got)
	}
	if got := Decode(""); got != nil {
		t.Fatalf("Decode(\"\") = %v, want nil", got)
	}
	names := []string{Checkpoint, Session}
	if got := Decode(Encode(names)); !slices.Equal(got, names) {
		t.Fatalf("Decode(Encode()) = %v, want %v", got, names)
	}
	if got := Decode(" session , ,sandbox "); !slices.Equal(got, []string{Session, Sandbox}) {
		t.Fatalf("Decode(spaced) = %v", got)
	}
}

func TestLegacyTypeTranslation(t *testing.T) {
	cases := map[string][]string{
		"normal":   {},
		"sandbox":  {Sandbox},
		"longterm": {Session},
		"LONGTERM": {Session},
	}
	for legacy, want := range cases {
		got, ok := FromLegacyType(legacy)
		if !ok {
			t.Fatalf("FromLegacyType(%q) ok = false", legacy)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("FromLegacyType(%q) = %v, want %v", legacy, got, want)
		}
	}
	if _, ok := FromLegacyType("production"); ok {
		t.Fatal("FromLegacyType(unknown) ok = true, want false")
	}
}

func TestLegacyTypeFor(t *testing.T) {
	if got := LegacyTypeFor([]string{Session}); got != "longterm" {
		t.Fatalf("LegacyTypeFor(session) = %q", got)
	}
	if got := LegacyTypeFor([]string{Sandbox, Session}); got != "sandbox" {
		t.Fatalf("LegacyTypeFor(sandbox+session) = %q", got)
	}
	if got := LegacyTypeFor(nil); got != "normal" {
		t.Fatalf("LegacyTypeFor(nil) = %q", got)
	}
}
