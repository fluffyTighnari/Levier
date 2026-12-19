package commands

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

// cliProfile is the optional user-level configuration for the client CLI.
// It is 0600 and may contain only the local/explicit token fields allowed by
// docs/specs/CLI_PARADIGM.md CLI-SEC-005 (never App/provider keys).
type cliProfile struct {
	Server            string `yaml:"server,omitempty"`
	AdminToken        string `yaml:"admin_token,omitempty"`
	Credentials       string `yaml:"credentials,omitempty"`
	AppName           string `yaml:"app_name,omitempty"`
	MCPRefs           string `yaml:"mcp_refs,omitempty"`
	Runtime           string `yaml:"runtime_name,omitempty"`
	LegacyRuntime     string `yaml:"runtime,omitempty"`
	RuntimeToken      string `yaml:"runtime_token,omitempty"`
	MiddlewareAddress string `yaml:"middleware_address,omitempty"`
	RuntimeConfig     string `yaml:"runtime_config,omitempty"`
	MCPSocket         string `yaml:"mcp_socket,omitempty"`
	ControlConfig     string `yaml:"control_config,omitempty"`
	StackFile         string `yaml:"stack_file,omitempty"`
}

func profilePath() (string, error) {
	if home := strings.TrimSpace(envValue("LEVIER_HOME")); home != "" {
		return filepath.Join(expandUserPath(home), "config.yaml"), nil
	}
	switch runtime.GOOS {
	case "windows":
		if base := strings.TrimSpace(envValue("APPDATA")); base != "" {
			return filepath.Join(base, "levier", "config.yaml"), nil
		}
		// Windows without APPDATA follows the shared contract fallback
		// ~/.config/levier/config.yaml (no XDG lookup).
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".config", "levier", "config.yaml"), nil
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Application Support", "levier", "config.yaml"), nil
		}
	default:
		if base := strings.TrimSpace(envValue("XDG_CONFIG_HOME")); base != "" {
			return filepath.Join(base, "levier", "config.yaml"), nil
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, ".config", "levier", "config.yaml"), nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "levier", "config.yaml"), nil
}

func loadProfile() cliProfile {
	path, err := profilePath()
	if err != nil {
		return cliProfile{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cliProfile{}
	}
	profile := parseProfile(data)
	normalizeLegacyProfile(&profile)
	return profile
}

// parseProfile implements the shared flat profile format from
// contracts/sdk/profile.md §2 without a YAML dependency so Go and Python
// decode the same bytes identically.
func parseProfile(data []byte) cliProfile {
	values := parseProfileValues(data)
	profile := cliProfile{
		Server:            values["server"],
		AdminToken:        values["admin_token"],
		Credentials:       values["credentials"],
		AppName:           values["app_name"],
		MCPRefs:           values["mcp_refs"],
		RuntimeToken:      values["runtime_token"],
		MiddlewareAddress: values["middleware_address"],
		RuntimeConfig:     values["runtime_config"],
		MCPSocket:         values["mcp_socket"],
		ControlConfig:     values["control_config"],
		StackFile:         values["stack_file"],
	}
	if value := strings.TrimSpace(values["runtime_name"]); value != "" {
		profile.Runtime = value
	} else {
		profile.Runtime = strings.TrimSpace(values["runtime"])
	}
	return profile
}

func parseProfileValues(data []byte) map[string]string {
	values := make(map[string]string)
	if !utf8.Valid(data) {
		return values
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		index := strings.IndexByte(line, ':')
		if index < 0 {
			continue
		}
		key := strings.TrimSpace(line[:index])
		value := strings.TrimSpace(line[index+1:])
		if key == "" {
			continue
		}
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			var decoded string
			if err := json.Unmarshal([]byte(value), &decoded); err != nil {
				continue
			}
			value = decoded
		} else if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			value = strings.ReplaceAll(value[1:len(value)-1], "''", "'")
		} else if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
			continue
		}
		values[key] = value
	}
	return values
}

// normalizeLegacyProfile upgrades the loopback defaults from the pre-3520
// stack. Explicit non-loopback values are preserved so custom deployments keep
// working.
func normalizeLegacyProfile(profile *cliProfile) {
	profile.Server = normalizeLegacyServer(profile.Server)
	switch profile.MiddlewareAddress {
	case "127.0.0.1:9090", "localhost:9090":
		profile.MiddlewareAddress = "127.0.0.1:3522"
	}
	switch profile.MCPSocket {
	case "tcp://127.0.0.1:9091", "tcp://localhost:9091":
		profile.MCPSocket = "tcp://127.0.0.1:3523"
	}
}

func saveProfile(profile cliProfile) (string, error) {
	path, err := profilePath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	profile.LegacyRuntime = ""
	data := encodeProfile(profile)
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".config-*.tmp")
	if err != nil {
		return "", err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return "", err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return "", err
	}
	_ = os.Chmod(directory, 0o700)
	return path, nil
}

// encodeProfile writes the canonical flat YAML subset from
// contracts/sdk/profile.md §2: UTF-8, LF, one key: value per line, string
// values double-quoted with JSON escapes so Go produces the same bytes that the
// Python flat reader decodes.
func encodeProfile(profile cliProfile) []byte {
	fields := []struct {
		key   string
		value string
	}{
		{"server", profile.Server},
		{"admin_token", profile.AdminToken},
		{"credentials", profile.Credentials},
		{"app_name", profile.AppName},
		{"mcp_refs", profile.MCPRefs},
		{"runtime_name", profile.Runtime},
		{"runtime_token", profile.RuntimeToken},
		{"middleware_address", profile.MiddlewareAddress},
		{"runtime_config", profile.RuntimeConfig},
		{"mcp_socket", profile.MCPSocket},
		{"control_config", profile.ControlConfig},
		{"stack_file", profile.StackFile},
	}
	var builder strings.Builder
	for _, field := range fields {
		if field.value == "" {
			continue
		}
		encoded, err := json.Marshal(field.value)
		if err != nil {
			encoded = []byte(`""`)
		}
		builder.WriteString(field.key)
		builder.WriteString(": ")
		builder.Write(encoded)
		builder.WriteByte('\n')
	}
	return []byte(builder.String())
}

func defaultServerValue() string {
	return resolveServer("", nil)
}

func expandUserPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return value
	}
	if strings.HasPrefix(value, "~/") || strings.HasPrefix(value, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, value[2:])
		}
	}
	return value
}

func resolveCredentialsPath(override string) string {
	if value := strings.TrimSpace(override); value != "" {
		return expandUserPath(value)
	}
	return defaultCredentialsValue()
}

func credentialsValueFor(name string) string {
	if value := strings.TrimSpace(envValue("LEVIER_APP_CREDENTIALS")); value != "" {
		return expandUserPath(value)
	}
	if value := strings.TrimSpace(envValue("LEVIER_CREDENTIALS")); value != "" {
		return expandUserPath(value)
	}
	if value := strings.TrimSpace(loadProjectConfig().Credentials); value != "" {
		return expandUserPath(value)
	}
	if value := strings.TrimSpace(loadProfile().Credentials); value != "" {
		return expandUserPath(value)
	}
	profile, err := profilePath()
	if err != nil {
		return ""
	}
	appName := safeAppName(name)
	if appName == "" || appName == "." {
		appName = "app"
	}
	return filepath.Join(filepath.Dir(profile), appName+".json")
}

func defaultCredentialsValue() string {
	return credentialsValueFor(resolveAppName(""))
}

func defaultRuntimeValue() string {
	return resolveRuntimeName("")
}

func defaultAppNameValue() string {
	return resolveAppName("")
}

// resolveRuntimeName follows contracts/sdk/profile.md §7:
// override > LEVIER_RUNTIME_NAME > project .levier.json.runtime > profile
// runtime_name (legacy runtime is folded into profile.Runtime on load).
func resolveRuntimeName(override string) string {
	if value := strings.TrimSpace(override); value != "" {
		return value
	}
	if value := strings.TrimSpace(envValue("LEVIER_RUNTIME_NAME")); value != "" {
		return value
	}
	if value := strings.TrimSpace(loadProjectConfig().Runtime); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().Runtime)
}

// resolveAppName follows contracts/sdk/profile.md §7 shared order without the
// CLI-only cwd/my-app fallback: override > LEVIER_APP_NAME > project app_name
// > profile app_name.
func resolveAppName(override string) string {
	if value := strings.TrimSpace(override); value != "" {
		return value
	}
	if value := strings.TrimSpace(envValue("LEVIER_APP_NAME")); value != "" {
		return value
	}
	if value := strings.TrimSpace(loadProjectConfig().AppName); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().AppName)
}

func defaultMCPRefsValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_APP_MCP_REFS")); value != "" {
		return value
	}
	if value := strings.TrimSpace(loadProjectConfig().MCPRefs); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().MCPRefs)
}

func defaultRuntimeTokenValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_RUNTIME_TOKEN")); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().RuntimeToken)
}

func defaultMiddlewareAddressValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_MIDDLEWARE_ADDRESS")); value != "" {
		return value
	}
	if value := strings.TrimSpace(loadProfile().MiddlewareAddress); value != "" {
		return value
	}
	server := defaultServerValue()
	parsed, err := url.Parse(server)
	if err != nil || parsed.Hostname() == "" {
		return "127.0.0.1:3522"
	}
	return net.JoinHostPort(parsed.Hostname(), "3522")
}

func defaultAdminTokenValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_ADMIN_TOKEN")); value != "" {
		return value
	}
	if value := strings.TrimSpace(envValue("LEVIER_HTTP_ADMIN_TOKEN")); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().AdminToken)
}

func readTokenFile(path string) (string, error) {
	path = expandUserPath(path)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("read token file %s: %w", path, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("token file is a directory: %s", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("token file permissions are %04o; want 0600: %s", info.Mode().Perm(), path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read token file %s: %w", path, err)
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("token file %s is empty", path)
	}
	return value, nil
}

// resolveAdminTokenSource returns an admin token and its source label.
// Explicit flags/files are handled by callers or passed here, then shared
// environment/profile fallback order is applied once for every command.
func resolveAdminTokenSource(flagValue, filePath, server string) (string, string, *clierr.Error) {
	flagValue = strings.TrimSpace(flagValue)
	filePath = strings.TrimSpace(filePath)
	if flagValue != "" && filePath != "" {
		return "", "", clierr.New(clierr.InvalidArgument, "--admin-token and --admin-token-file are mutually exclusive").
			WithFix("pass either --admin-token or --admin-token-file")
	}
	if flagValue != "" {
		return flagValue, "flag", nil
	}
	if filePath != "" {
		value, err := readTokenFile(filePath)
		if err != nil {
			return "", "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check --admin-token-file path and permissions (0600 on POSIX)")
		}
		return value, "file", nil
	}
	if value := strings.TrimSpace(envValue("LEVIER_ADMIN_TOKEN")); value != "" {
		return value, "LEVIER_ADMIN_TOKEN", nil
	}
	if value := strings.TrimSpace(envValue("LEVIER_HTTP_ADMIN_TOKEN")); value != "" {
		return value, "LEVIER_HTTP_ADMIN_TOKEN", nil
	}
	if envFile := strings.TrimSpace(envValue("LEVIER_HTTP_ADMIN_TOKEN_FILE")); envFile != "" {
		value, err := readTokenFile(envFile)
		if err != nil {
			return "", "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check LEVIER_HTTP_ADMIN_TOKEN_FILE path and permissions (0600 on POSIX)")
		}
		return value, "LEVIER_HTTP_ADMIN_TOKEN_FILE", nil
	}
	profile := loadProfile()
	if token := strings.TrimSpace(profile.AdminToken); token != "" && sameServerOrigin(server, profile.Server) {
		return token, "profile", nil
	}
	return "", "", nil
}

// resolveAdminToken enforces CLI-RES-021 ordering and error classes. The
// profile token is used only when the target origin matches the profile server.
func resolveAdminToken(server string) (string, *clierr.Error) {
	value, _, err := resolveAdminTokenSource("", "", server)
	return value, err
}

// adminTokenForServer is the historical string-only view of resolveAdminToken;
// command handlers use resolveAdminToken to surface token-file errors.
func adminTokenForServer(server string) string {
	value, _ := resolveAdminToken(server)
	return value
}

// profileRuntimeBinding returns the gRPC target a profile runtime_token is
// bound to. With no middleware_address it follows profile.server host:3522.
func profileRuntimeBinding(profile cliProfile) string {
	if value := strings.TrimSpace(profile.MiddlewareAddress); value != "" {
		return value
	}
	if value := strings.TrimSpace(profile.Server); value != "" {
		return middlewareAddressFor(value)
	}
	return ""
}

// reconcileProfileTokens drops stored tokens when their bound target changed.
// Tokens explicitly supplied by the current invocation are kept by callers.
func reconcileProfileTokens(previous, next cliProfile, keepAdmin, keepRuntime bool) cliProfile {
	if !keepAdmin && strings.TrimSpace(next.AdminToken) != "" &&
		!sameServerOrigin(next.Server, previous.Server) {
		next.AdminToken = ""
	}
	if !keepRuntime && strings.TrimSpace(next.RuntimeToken) != "" {
		oldBinding := profileRuntimeBinding(previous)
		newBinding := profileRuntimeBinding(next)
		if oldBinding == "" || newBinding == "" || !sameGRPCEndpoint(oldBinding, newBinding) {
			next.RuntimeToken = ""
		}
	}
	return next
}

func sameServerOrigin(a, b string) bool {
	left, okA := serverOrigin(a)
	right, okB := serverOrigin(b)
	return okA && okB && left == right
}

func serverOrigin(value string) (string, bool) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme == "" {
		scheme = "http"
	}
	port := parsed.Port()
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	host := strings.ToLower(parsed.Hostname())
	if isLoopbackHost(host) {
		host = "loopback"
	}
	return scheme + "://" + net.JoinHostPort(host, port), true
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

func controlConfigValue() string {
	if value := defaultControlConfigValue(); value != "" {
		return value
	}
	return "levier.example.yaml"
}

func defaultStackFileValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_STACK_FILE")); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().StackFile)
}

func levierDataDir() (string, error) {
	if home := strings.TrimSpace(envValue("LEVIER_HOME")); home != "" {
		return home, nil
	}
	switch runtime.GOOS {
	case "windows":
		if dir, err := os.UserCacheDir(); err == nil {
			return filepath.Join(dir, "levier"), nil
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "Application Support", "levier"), nil
		}
	default:
		if dir := strings.TrimSpace(envValue("XDG_DATA_HOME")); dir != "" {
			return filepath.Join(dir, "levier"), nil
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".local", "share", "levier"), nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "levier"), nil
}

func installedStackFileValue() string {
	dir, err := levierDataDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, "stack", "docker-compose.yml")
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return path
	}
	return ""
}

func defaultMCPSocketValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_MCP_RUNTIME_SOCKET")); value != "" {
		return value
	}
	return strings.TrimSpace(loadProfile().MCPSocket)
}

func defaultControlConfigValue() string {
	if value := strings.TrimSpace(envValue("LEVIER_CONFIG")); value != "" {
		return value
	}
	if value := strings.TrimSpace(loadProfile().ControlConfig); value != "" {
		return value
	}
	return ""
}
