package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCLIVersionHuman(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI(version) = %d, stderr = %s", code, stderr.String())
	}
	for _, want := range []string{"levier ", "commit:", "built:", "go:", "platform:"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("version output missing %q: %s", want, stdout.String())
		}
	}
}

func TestRunCLIVersionJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"version", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI(version --json) = %d, stderr = %s", code, stderr.String())
	}
	var info versionInfo
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		t.Fatalf("decode version JSON: %v (%s)", err, stdout.String())
	}
	if info.Version == "" || info.Go == "" || info.Platform == "" {
		t.Fatalf("incomplete version info: %+v", info)
	}
}

func TestRunCLIUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("runCLI(nope) = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unknown command: nope") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestRunCLIHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI(help) = %d", code)
	}
	if !strings.Contains(stdout.String(), "levier up") {
		t.Fatalf("usage = %s", stdout.String())
	}
	if strings.Contains(stdout.String(), "-config") {
		t.Fatalf("root help must not advertise hidden -config compatibility: %s", stdout.String())
	}
}

func TestRunCLIConfigCompatibilityNormalizesSingleDash(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	for _, args := range [][]string{{"-config", missing}, {"-config=" + missing}} {
		var stdout, stderr bytes.Buffer
		code := runCLI(args, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("runCLI(%v) = 0, want failure for missing config", args)
		}
		if strings.Contains(stderr.String(), "flag provided but not defined") {
			t.Fatalf("runCLI(%v) rejected compatibility flag: %s", args, stderr.String())
		}
		if !strings.Contains(stderr.String(), "deprecated") {
			t.Fatalf("runCLI(%v) stderr missing deprecation warning: %s", args, stderr.String())
		}
	}
}

func TestSubcommandHelp(t *testing.T) {
	tests := []struct {
		name string
		run  func([]string, io.Writer, io.Writer) int
	}{
		{name: "doctor", run: runDoctor},
		{name: "describe", run: runDescribe},
		{name: "selfcheck", run: runSelfcheck},
		{name: "status", run: runStatus},
		{name: "console", run: runConsole},
		{name: "runner", run: runRunner},
		{name: "app init", run: runAppInit},
		{name: "app show", run: runAppShow},
		{name: "app check", run: runAppCheck},
		{name: "app list", run: runAppList},
		{name: "app rotate-key", run: runAppRotateKey},
		{name: "run submit", run: runRunSubmit},
		{name: "run watch", run: runRunWatch},
		{name: "run cancel", run: runRunCancel},
		{name: "ops runs list", run: runOpsRunsList},
		{name: "ops runs show", run: runOpsRunsShow},
		{name: "ops runs cancel", run: runOpsRunsCancel},
		{name: "ops daemons", run: runOpsDaemons},
		{name: "ops tasks", run: runOpsTasks},
		{name: "migrate status", run: runMigrateStatus},
		{name: "migrate up", run: runMigrateUp},
		{name: "maintenance status", run: runMaintenanceStatus},
		{name: "maintenance prune", run: runMaintenancePrune},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := test.run([]string{"--help"}, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("%s --help = %d, stderr = %s", test.name, code, stderr.String())
			}
			canonical := test.name
			for _, prefix := range []string{"ops ", "migrate ", "maintenance ", "selfcheck", "describe", "config ", "daemon "} {
				if strings.HasPrefix(test.name, prefix) {
					canonical = "admin " + test.name
					break
				}
			}
			if !strings.Contains(stdout.String(), "usage: levier "+canonical) {
				t.Fatalf("%s --help stdout = %s", test.name, stdout.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("%s --help stderr = %s", test.name, stderr.String())
			}
		})
	}
}

func TestConsoleRequiresAdminToken(t *testing.T) {
	t.Setenv("LEVIER_HOME", t.TempDir())
	t.Setenv("LEVIER_ADMIN_TOKEN", "")
	t.Setenv("LEVIER_HTTP_ADMIN_TOKEN", "")

	var stdout, stderr bytes.Buffer
	code := runConsole([]string{"--upstream", "http://127.0.0.1:1"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("console without token = %d, want 3; stdout = %s, stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "admin token is required") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestConsoleRejectsBadUpstream(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runConsole([]string{"--upstream", "ftp://127.0.0.1:3520", "--admin-token", "token"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("console bad upstream = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "http or https") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestSubcommandBadFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runDoctor([]string{"--nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("doctor --nope = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Fatalf("stderr = %s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "usage: levier doctor") {
		t.Fatalf("stderr usage = %s", stderr.String())
	}
}

func TestRunOpsHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runOps([]string{"help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("ops help = %d", code)
	}
	for _, want := range []string{"ops runs", "ops daemons", "ops tasks"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("ops help missing %q: %s", want, stdout.String())
		}
	}
}

func TestHelpDoesNotLeakTokenDefaults(t *testing.T) {
	t.Setenv("LEVIER_ADMIN_TOKEN", "admin-super-secret")
	t.Setenv("LEVIER_DAEMON_TOKEN", "daemon-super-secret")

	var stdout, stderr bytes.Buffer
	if code := runAppInit([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("app init --help = %d", code)
	}
	if strings.Contains(stdout.String(), "admin-super-secret") {
		t.Fatalf("app init help leaked admin token: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runDaemonCheck([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("daemon check --help = %d", code)
	}
	if strings.Contains(stdout.String(), "daemon-super-secret") || strings.Contains(stdout.String(), "admin-super-secret") {
		t.Fatalf("daemon check help leaked token: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runSelfcheck([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("selfcheck --help = %d", code)
	}
	if strings.Contains(stdout.String(), "daemon-super-secret") || strings.Contains(stdout.String(), "admin-super-secret") {
		t.Fatalf("selfcheck help leaked token: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runRunner([]string{"help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("runner help = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "usage: levier runner") {
		t.Fatalf("runner help stdout = %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runRunner([]string{"help", "extra"}, &stdout, &stderr); code != 2 {
		t.Fatalf("runner help extra = %d, want 2", code)
	}
}
