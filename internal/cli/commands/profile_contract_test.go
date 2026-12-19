package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

type profileFixture struct {
	Version      int `json:"version"`
	ProfileParse []struct {
		Name     string            `json:"name"`
		Text     string            `json:"text"`
		Expected map[string]string `json:"expected"`
		Absent   []string          `json:"absent"`
	} `json:"profile_parse"`
	NameResolution []struct {
		Name     string            `json:"name"`
		Kind     string            `json:"kind"`
		Override string            `json:"override"`
		Environ  map[string]string `json:"environ"`
		Project  map[string]any    `json:"project"`
		Profile  map[string]string `json:"profile"`
		Expected string            `json:"expected"`
	} `json:"name_resolution"`
	ServerResolution []struct {
		Name              string            `json:"name"`
		Override          string            `json:"override"`
		Environ           map[string]string `json:"environ"`
		Project           map[string]any    `json:"project"`
		Profile           map[string]string `json:"profile"`
		CredentialsServer string            `json:"credentials_server"`
		Expected          string            `json:"expected"`
	} `json:"server_resolution"`
	CredentialsResolution []struct {
		Name     string            `json:"name"`
		Override string            `json:"override"`
		Environ  map[string]string `json:"environ"`
		Project  map[string]any    `json:"project"`
		Profile  map[string]string `json:"profile"`
		Expected string            `json:"expected"`
	} `json:"credentials_resolution"`
}

func profileFromFixture(values map[string]string) cliProfile {
	runtimeName := values["runtime_name"]
	if runtimeName == "" {
		runtimeName = values["runtime"]
	}
	return cliProfile{
		Server:            values["server"],
		AdminToken:        values["admin_token"],
		Credentials:       values["credentials"],
		AppName:           values["app_name"],
		MCPRefs:           values["mcp_refs"],
		Runtime:           runtimeName,
		RuntimeToken:      values["runtime_token"],
		MiddlewareAddress: values["middleware_address"],
		RuntimeConfig:     values["runtime_config"],
		MCPSocket:         values["mcp_socket"],
		ControlConfig:     values["control_config"],
		StackFile:         values["stack_file"],
	}
}

func TestProfileContractFixtures(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "cli", "profile-fixtures", "profile_cases.json"))
	if err != nil {
		t.Fatalf("read profile fixtures: %v", err)
	}
	var fixtures profileFixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatalf("decode profile fixtures: %v", err)
	}
	if fixtures.Version != 1 {
		t.Fatalf("fixture version = %d", fixtures.Version)
	}
	if got := parseProfileValues([]byte{0xff, ':', 'x'}); len(got) != 0 {
		t.Fatalf("invalid UTF-8 profile parsed as %v", got)
	}
	for _, test := range fixtures.ProfileParse {
		t.Run("parse/"+test.Name, func(t *testing.T) {
			values := parseProfileValues([]byte(test.Text))
			profile := parseProfile([]byte(test.Text))
			for key, want := range test.Expected {
				switch key {
				case "runtime_name":
					if profile.Runtime != want {
						t.Fatalf("runtime_name = %q, want %q (values=%v)", profile.Runtime, want, values)
					}
				case "server":
					if profile.Server != want {
						t.Fatalf("server = %q, want %q", profile.Server, want)
					}
				default:
					if values[key] != want {
						t.Fatalf("%s = %q, want %q (values=%v)", key, values[key], want, values)
					}
				}
			}
			for _, key := range test.Absent {
				if _, ok := values[key]; ok {
					t.Fatalf("unexpected key %q in %v", key, values)
				}
			}
		})
	}
	for _, test := range fixtures.NameResolution {
		t.Run("name/"+test.Name, func(t *testing.T) {
			home := t.TempDir()
			projectDir := t.TempDir()
			t.Chdir(projectDir)
			t.Setenv("LEVIER_HOME", home)
			t.Setenv("LEVIER_RUNTIME_NAME", test.Environ["LEVIER_RUNTIME_NAME"])
			t.Setenv("LEVIER_APP_NAME", test.Environ["LEVIER_APP_NAME"])
			if _, err := saveProfile(profileFromFixture(test.Profile)); err != nil {
				t.Fatal(err)
			}
			project, err := json.Marshal(test.Project)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), project, 0o600); err != nil {
				t.Fatal(err)
			}
			var got string
			switch test.Kind {
			case "app":
				got = resolveAppName(test.Override)
			default:
				got = resolveRuntimeName(test.Override)
			}
			if got != test.Expected {
				t.Fatalf("%s = %q, want %q", test.Name, got, test.Expected)
			}
		})
	}
	for _, test := range fixtures.ServerResolution {
		t.Run("server/"+test.Name, func(t *testing.T) {
			home := t.TempDir()
			projectDir := t.TempDir()
			t.Chdir(projectDir)
			t.Setenv("LEVIER_HOME", home)
			for _, name := range []string{"LEVIER_SERVER", "LEVIER_APP_URL", "LEVIER_URL"} {
				t.Setenv(name, test.Environ[name])
			}
			if _, err := saveProfile(profileFromFixture(test.Profile)); err != nil {
				t.Fatal(err)
			}
			project, err := json.Marshal(test.Project)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), project, 0o600); err != nil {
				t.Fatal(err)
			}
			got := resolveServer(test.Override, &appCredentials{Server: test.CredentialsServer})
			if got != test.Expected {
				t.Fatalf("%s = %q, want %q", test.Name, got, test.Expected)
			}
		})
	}
	for _, test := range fixtures.CredentialsResolution {
		t.Run("credentials/"+test.Name, func(t *testing.T) {
			home := t.TempDir()
			projectDir := t.TempDir()
			t.Chdir(projectDir)
			t.Setenv("LEVIER_HOME", home)
			t.Setenv("LEVIER_APP_CREDENTIALS", test.Environ["LEVIER_APP_CREDENTIALS"])
			t.Setenv("LEVIER_CREDENTIALS", test.Environ["LEVIER_CREDENTIALS"])
			if _, err := saveProfile(profileFromFixture(test.Profile)); err != nil {
				t.Fatal(err)
			}
			project, err := json.Marshal(test.Project)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(projectDir, ".levier.json"), project, 0o600); err != nil {
				t.Fatal(err)
			}
			got := resolveCredentialsPath(test.Override)
			expected := test.Expected
			if strings.Contains(expected, "$LEVIER_HOME") {
				expected = filepath.FromSlash(strings.ReplaceAll(expected, "$LEVIER_HOME", home))
			}
			if filepath.Clean(got) != filepath.Clean(expected) {
				t.Fatalf("%s = %q, want %q", test.Name, got, expected)
			}
		})
	}
}

func TestProfileEncodeDecodeRoundTrip(t *testing.T) {
	original := cliProfile{
		Server:       "http://127.0.0.1:3520",
		Credentials:  `C:\Users\测试 "quoted"\path`,
		AppName:      "名字",
		MCPRefs:      `a,b#c"d'e`,
		Runtime:      "echo1",
		RuntimeToken: `line\t"quote"`,
		MCPSocket:    "tcp://[::1]:3523",
	}
	data := encodeProfile(original)
	if !utf8.Valid(data) || !strings.Contains(string(data), "runtime_name") {
		t.Fatalf("non-canonical encoding: %q", data)
	}
	decoded := parseProfile(data)
	decoded.LegacyRuntime = ""
	if decoded != original {
		t.Fatalf("round-trip mismatch:\n got=%+v\nwant=%+v\ndata=%s", decoded, original, data)
	}
}
