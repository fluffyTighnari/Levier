// Levier — internal/runner
//
// Systemd unit rendering tests.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"strings"
	"testing"
)

func TestSystemdUnitRendering(t *testing.T) {
	unit := systemdUnit(ServiceOptions{
		Name:       "levier-runner",
		ConfigPath: "/srv/levier runner/runner.yaml",
		LogFile:    "/var/log/levier runner.log",
		UserMode:   true,
	}, "/opt/levier/bin/levier")
	for _, want := range []string{
		`Description=Levier host runner (levier-runner)`,
		`WorkingDirectory="/srv/levier runner"`,
		`ExecStart="/opt/levier/bin/levier" runner --config "/srv/levier runner/runner.yaml" --service-name "levier-runner" --log-file "/var/log/levier runner.log"`,
		`Restart=on-failure`,
		`WantedBy=default.target`,
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit is missing %q:\n%s", want, unit)
		}
	}
	system := systemdUnit(ServiceOptions{
		Name:       "levier-runner",
		ConfigPath: "/etc/levier/runner.yaml",
	}, "/usr/local/bin/levier")
	if !strings.Contains(system, "WantedBy=multi-user.target") {
		t.Fatalf("system unit has wrong target:\n%s", system)
	}
}

func TestSystemdQuoteEscapesSpecifiers(t *testing.T) {
	got := systemdQuote(`/tmp/100%/a"b\c`)
	want := `"/tmp/100%%/a\"b\\c"`
	if got != want {
		t.Fatalf("systemdQuote() = %s, want %s", got, want)
	}
}

func TestServiceNameValidation(t *testing.T) {
	for _, name := range []string{"levier-runner", "Levier_1", "a.b"} {
		if !validServiceName(name) {
			t.Fatalf("validServiceName(%q) = false", name)
		}
	}
	for _, name := range []string{"", "-bad", "a b", "a/b", strings.Repeat("a", 65)} {
		if validServiceName(name) {
			t.Fatalf("validServiceName(%q) = true", name)
		}
	}
}
