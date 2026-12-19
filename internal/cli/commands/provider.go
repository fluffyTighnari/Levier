package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

func runModel(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, "usage:")
		fmt.Fprintln(stdout, "  levier model connect --url URL --key KEY --model MODEL [--name name] [--temperature N] [--top-p N] [--max-tokens N]")
		fmt.Fprintln(stdout, "  levier model list")
		fmt.Fprintln(stdout, "  levier model check --name name")
		fmt.Fprintln(stdout, "  levier model remove --name name --yes")
		return 0
	}
	switch args[0] {
	case "connect":
		return runProviderConnect(args[1:], stdout, stderr)
	case "list":
		return runModelList(args[1:], stdout, stderr)
	case "check":
		return runProviderCheck(args[1:], stdout, stderr)
	case "remove", "delete":
		return runProviderRemove(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown model command: %s\n\n", args[0])
		fmt.Fprintln(stderr, "usage: levier model connect --url URL --key KEY --model MODEL")
		return 2
	}
}

func runModelList(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := providerFlagSet("model list")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "model list", "unexpected argument: "+flags.Arg(0), "")
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	providers, err := client.listModelProviders(context.Background())
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		views := make([]map[string]any, 0, len(providers))
		for _, provider := range providers {
			views = append(views, map[string]any{
				"name":          provider.Name,
				"base_url":      provider.BaseURL,
				"default_model": provider.DefaultModel,
				"models":        provider.Models,
				"params":        provider.Params,
				"default":       provider.Default,
			})
		}
		return encodeJSON(stdout, map[string]any{"providers": views}, stderr)
	}
	if len(providers) == 0 {
		fmt.Fprintln(stdout, "no models connected")
		fmt.Fprintln(stdout, "next: levier model connect --url URL --key KEY --model MODEL")
		return 0
	}
	fmt.Fprintf(stdout, "%-18s %-20s %-8s %s\n", "name", "model", "default", "base_url")
	for _, provider := range providers {
		fmt.Fprintf(stdout, "%-18s %-20s %-8t %s\n",
			provider.Name, provider.DefaultModel, provider.Default, provider.BaseURL)
	}
	return 0
}

func runProviderConnect(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := providerFlagSet("model connect")
	baseURL := flags.String("url", "", "provider base URL, for example https://api.deepseek.com")
	apiKey := flags.String("key", "", "provider API key (or LEVIER_MODEL_API_KEY)")
	model := flags.String("model", "", "default model")
	name := flags.String("name", "", "provider name (inferred from the URL)")
	adapter := flags.String("adapter", "auto", "auto, openai_compatible, or anthropic")
	models := flags.String("models", "", "comma-separated allowed models")
	temperature := flags.String("temperature", "", "response temperature (0-2)")
	topP := flags.String("top-p", "", "response top_p (0-1)")
	maxTokens := flags.String("max-tokens", "", "response max_tokens")
	defaultProvider := flags.Bool("default", true, "make this the default provider")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "model connect", "unexpected argument: "+flags.Arg(0), "")
	}
	key := strings.TrimSpace(*apiKey)
	if key == "" {
		key = strings.TrimSpace(envValue("LEVIER_MODEL_API_KEY"))
	}
	if key == "" {
		key = strings.TrimSpace(envValue("LEVIER_API_KEY"))
	}
	if key == "" {
		return failWith(*asJSON, stdout, stderr,
			clierr.New(clierr.CredentialsError, "API key is required").
				WithFix("pass --key, set LEVIER_MODEL_API_KEY, or set LEVIER_API_KEY"))
	}
	modelName := strings.TrimSpace(*model)
	if modelName == "" {
		return failUsage(*asJSON, stdout, stderr, "model connect", "model is required", "pass --model <name>")
	}
	urlValue := normalizeProviderURL(*baseURL)
	if urlValue == "" {
		return failUsage(*asJSON, stdout, stderr, "model connect", "provider URL is required", "pass --url https://api.example.com")
	}
	providerName := sanitizeProviderName(*name)
	if providerName == "" {
		providerName = inferProviderName(urlValue)
	}
	if providerName == "" {
		return failUsage(*asJSON, stdout, stderr, "model connect", "could not infer provider name", "pass --name <provider>")
	}
	adapterValue := inferAdapter(*adapter, urlValue)
	secretRef := providerSecretRef(providerName)
	modelList := splitCSV(*models)
	if len(modelList) == 0 {
		modelList = []string{modelName}
	}
	if !containsString(modelList, modelName) {
		modelList = append([]string{modelName}, modelList...)
	}
	params := providerParamsFromFlags(*temperature, *topP, *maxTokens)

	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	ctx := context.Background()
	payload := map[string]any{
		"name":          providerName,
		"adapter":       adapterValue,
		"base_url":      urlValue,
		"default_model": modelName,
		"models":        modelList,
		"secret_ref":    secretRef,
		"enabled":       true,
		"default":       *defaultProvider,
	}
	if len(params) > 0 {
		payload["params"] = params
	}
	provider, err := client.upsertModelProvider(ctx, payload)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	provider, err = client.putModelProviderSecret(ctx, providerName, key)
	if err != nil {
		if *asJSON {
			return reportAPIError(err, true, stdout, stderr)
		}
		fmt.Fprintf(stderr, "provider metadata was saved, but the key could not be stored: %v\n", err)
		fmt.Fprintln(stderr, "Upgrade the control plane, or set this key on the server and retry:")
		fmt.Fprintf(stderr, "  LEVIER_SECRET_%s=... (then restart the control plane)\n", strings.ToUpper(secretRef))
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	provider, err = client.checkModelProvider(ctx, providerName)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, provider, stderr)
	}
	fmt.Fprintf(stdout, "model connected: %s\n", provider.Name)
	fmt.Fprintf(stdout, "url:              %s\n", provider.BaseURL)
	fmt.Fprintf(stdout, "model:            %s\n", provider.DefaultModel)
	fmt.Fprintf(stdout, "default:          %t\n", provider.Default)
	fmt.Fprintln(stdout, "next:             levier init")
	return 0
}

func normalizeProviderURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	path := strings.TrimRight(parsed.Path, "/")
	if strings.Contains(host, "anthropic") {
		if path == "" {
			path = "/v1/messages"
		} else if path == "/v1" {
			path += "/messages"
		}
	} else if path == "" && (host == "api.openai.com" || host == "openai.com") {
		path = "/v1"
	}
	parsed.Path = path
	return parsed.String()
}

func sanitizeProviderName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	return strings.Trim(builder.String(), ".-")
}

func inferProviderName(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return "local"
	}
	parts := strings.Split(host, ".")
	for len(parts) > 0 && (parts[0] == "www" || parts[0] == "api" || parts[0] == "chat" || parts[0] == "llm") {
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return ""
	}
	if len(parts) >= 2 {
		return sanitizeProviderName(parts[len(parts)-2])
	}
	return sanitizeProviderName(parts[0])
}

func inferAdapter(value, baseURL string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "anthropic":
		return "anthropic"
	case "openai", "openai_compatible", "openai-compatible":
		return "openai_compatible"
	}
	if strings.Contains(strings.ToLower(baseURL), "anthropic") {
		return "anthropic"
	}
	return "openai_compatible"
}

func providerSecretRef(name string) string {
	replacer := strings.NewReplacer(".", "_", "-", "_")
	return replacer.Replace(name) + "_api_key"
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func providerFlagSet(name string) (*flag.FlagSet, *string, *string, *time.Duration, *bool) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	server := flags.String("server", "", "Levier HTTP address")
	adminToken := flags.String("admin-token", "", "Admin token (or LEVIER_ADMIN_TOKEN)")
	timeout := flags.Duration("timeout", 35*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	return flags, server, adminToken, timeout, asJSON
}

func providerParamsFromFlags(temperature, topP, maxTokens string) map[string]string {
	params := make(map[string]string)
	if value := strings.TrimSpace(temperature); value != "" {
		params["temperature"] = value
	}
	if value := strings.TrimSpace(topP); value != "" {
		params["top_p"] = value
	}
	if value := strings.TrimSpace(maxTokens); value != "" {
		params["max_tokens"] = value
	}
	return params
}

func providerAdminClient(server, token string, timeout time.Duration) (*apiClient, *clierr.Error) {
	if strings.TrimSpace(server) == "" {
		server = defaultServerValue()
	}
	return opsAdminClient(server, token, timeout)
}

func runProviderRemove(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := providerFlagSet("model remove")
	name := flags.String("name", "", "provider name")
	yes := flags.Bool("yes", false, "confirm removal")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "model remove", "unexpected argument: "+flags.Arg(0), "")
	}
	if *name == "" {
		return failUsage(*asJSON, stdout, stderr, "model remove", "model name is required", "pass --name <provider>")
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	if ok, confirmationCode := requireConfirmation(*yes, *asJSON, fmt.Sprintf("Remove model provider %s?", *name), stdout, stderr); !ok {
		return confirmationCode
	}
	if err := client.deleteModelProvider(context.Background(), *name); err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, map[string]string{"status": "deleted", "name": *name}, stderr)
	}
	fmt.Fprintf(stdout, "provider removed: %s\n", *name)
	return 0
}

func runProviderCheck(args []string, stdout, stderr io.Writer) int {
	flags, server, adminToken, timeout, asJSON := providerFlagSet("model check")
	name := flags.String("name", "", "provider name")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if flags.NArg() > 0 {
		return failUsage(*asJSON, stdout, stderr, "model check", "unexpected argument: "+flags.Arg(0), "")
	}
	if *name == "" {
		return failUsage(*asJSON, stdout, stderr, "model check", "model name is required", "pass --name <provider>")
	}
	client, cliErr := providerAdminClient(*server, *adminToken, *timeout)
	if cliErr != nil {
		return failWith(*asJSON, stdout, stderr, cliErr)
	}
	provider, err := client.checkModelProvider(context.Background(), *name)
	if err != nil {
		return reportAPIError(err, *asJSON, stdout, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, provider, stderr)
	}
	fmt.Fprintf(stdout, "model check: PASS %s\n", provider.Name)
	if provider.Check != nil {
		fmt.Fprintf(stdout, "live_model        %s\n", provider.Check.Model)
		fmt.Fprintf(stdout, "latency_ms        %d\n", provider.Check.LatencyMS)
		if provider.Check.Reply != "" {
			fmt.Fprintf(stdout, "reply             %s\n", provider.Check.Reply)
		}
	}
	printProvider(stdout, provider)
	return 0
}

func printProvider(stdout io.Writer, provider modelProviderView) {
	fmt.Fprintf(stdout, "name              %s\n", provider.Name)
	fmt.Fprintf(stdout, "adapter           %s\n", provider.Adapter)
	fmt.Fprintf(stdout, "base_url          %s\n", provider.BaseURL)
	fmt.Fprintf(stdout, "default_model     %s\n", provider.DefaultModel)
	fmt.Fprintf(stdout, "models            %s\n", strings.Join(provider.Models, ", "))
	if len(provider.Params) > 0 {
		keys := make([]string, 0, len(provider.Params))
		for key := range provider.Params {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, key+"="+provider.Params[key])
		}
		fmt.Fprintf(stdout, "params            %s\n", strings.Join(parts, ", "))
	}
	fmt.Fprintf(stdout, "secret_ref        %s\n", provider.SecretRef)
	fmt.Fprintf(stdout, "secret_configured %t\n", provider.SecretConfigured)
	fmt.Fprintf(stdout, "enabled           %t\n", provider.Enabled)
	fmt.Fprintf(stdout, "default           %t\n", provider.Default)
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			result = append(result, item)
		}
	}
	return result
}
