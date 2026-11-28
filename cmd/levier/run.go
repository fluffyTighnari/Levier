package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	idpkg "github.com/fluffyTighnari/levier/internal/platform/id"
	"io"
	"os"
	"strings"
	"time"
)

type runSubmitResult struct {
	RunID  string `json:"run_id"`
	Status string `json:"status"`
}

type runWatchResult struct {
	RunID        string `json:"run_id"`
	RuntimeName  string `json:"runtime_name,omitempty"`
	Status       string `json:"status"`
	Attempt      int    `json:"attempt"`
	FinalMessage string `json:"final_message,omitempty"`
	Events       int    `json:"events"`
}

// newSessionID returns an id the platform will accept as a session.
func newSessionID() string { return idpkg.New() }

func runRun(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printRunUsage(stderr)
		return 2
	}
	switch args[0] {
	case "submit":
		// Hidden compatibility for automation; the public surface is
		// `levier run "prompt"`.
		return runRunSubmit(args[1:], stdout, stderr)
	case "watch":
		return runRunWatch(args[1:], stdout, stderr)
	case "show":
		return runRunShow(args[1:], stdout, stderr)
	case "cancel":
		return runRunCancel(args[1:], stdout, stderr)
	case "resume":
		return runRunResume(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printRunUsage(stdout)
		return 0
	default:
		// `levier run "prompt"` is the golden path; the subcommands above stay
		// available for scripts and operators.
		return runRunOnce(args, stdout, stderr)
	}
}

func runRunOnce(args []string, stdout, stderr io.Writer) int {
	flagArgs, prompt := splitRunArgs(args)
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", defaultServerValue(), "Levier HTTP address")
	runtimeName := flags.String("runtime", defaultRuntimeValue(), "target runtime name")
	provider := flags.String("provider", "", "provider name (default: control-plane default)")
	model := flags.String("model", "", "model name (default: provider default)")
	maxSteps := flags.Int("max-steps", 8, "maximum ReAct steps")
	// A session is how a chat stays a chat: each turn is its own run, and the
	// runtime continues the conversation from the id it was given.
	sessionID := flags.String("session", "", "continue an existing session (chat) by id")
	newSession := flags.Bool("new-session", false, "start a new session and print its id")
	runMS := flags.Int64("run-ms", 60000, "run timeout in milliseconds")
	toolMS := flags.Int64("tool-ms", 10000, "per-tool timeout in milliseconds")
	noWatch := flags.Bool("no-watch", false, "submit without waiting")
	_ = flags.Bool("watch", false, "watch until terminal (the default)")
	withApp := flags.Bool("with-app", false, "start ./app.py while the Run executes")
	appFile := flags.String("app", "", "App file to start (implies --with-app)")
	python := flags.String("python", "", "Python executable for --with-app")
	interval := flags.Duration("interval", 500*time.Millisecond, "watch poll interval")
	watchTimeout := flags.Duration("watch-timeout", 30*time.Minute, "watch timeout")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if leftovers := strings.TrimSpace(strings.Join(flags.Args(), " ")); leftovers != "" {
		prompt = strings.TrimSpace(prompt + " " + leftovers)
	}
	if prompt == "" {
		fmt.Fprintln(stderr, "prompt is required: levier run \"what should the agent do?\"")
		return 2
	}
	if *credentialsPath == "" {
		fmt.Fprintln(stderr, "no App is initialized in this project")
		fmt.Fprintln(stderr, "run: levier init")
		return 2
	}
	if *withApp || strings.TrimSpace(*appFile) != "" {
		file, err := resolveProjectFile(*appFile, "app.py", "levier_app.py")
		if err != nil {
			fmt.Fprintf(stderr, "run --with-app: %v\n", err)
			return 2
		}
		baseline, _ := appConnections(*server)
		if baseline > 0 {
			fmt.Fprintln(stderr, "using the already-connected App")
		} else {
			process, err := startAppProcess(file, *python, *server, *credentialsPath, defaultMCPRefsValue())
			if err != nil {
				fmt.Fprintf(stderr, "start App: %v\n", err)
				return 1
			}
			defer process.stop()
			if err := waitForAppConnection(*server, baseline, process, 15*time.Second); err != nil {
				fmt.Fprintf(stderr, "wait for App: %v\n", err)
				return 1
			}
		}
	}
	forwarded := []string{
		"--credentials", *credentialsPath,
		"--server", *server,
		"--prompt", prompt,
		"--runtime", *runtimeName,
		"--max-steps", fmt.Sprintf("%d", *maxSteps),
		"--run-ms", fmt.Sprintf("%d", *runMS),
		"--tool-ms", fmt.Sprintf("%d", *toolMS),
		"--interval", interval.String(),
		"--watch-timeout", watchTimeout.String(),
		"--timeout", timeout.String(),
	}
	if *provider != "" {
		forwarded = append(forwarded, "--provider", *provider)
	}
	if *model != "" {
		forwarded = append(forwarded, "--model", *model)
	}
	if *sessionID != "" {
		forwarded = append(forwarded, "--session", *sessionID)
	}
	if *newSession {
		forwarded = append(forwarded, "--new-session")
	}
	if *asJSON {
		forwarded = append(forwarded, "--json")
	}
	if !*noWatch {
		forwarded = append(forwarded, "--watch")
	}
	return runRunSubmit(forwarded, stdout, stderr)
}

func printRunUsage(out io.Writer) {
	fmt.Fprintln(out, "usage:")
	fmt.Fprintln(out, "  levier run \"prompt\" [--runtime name] [--provider name] [--model name]")
	fmt.Fprintln(out, "  levier run \"prompt\" --new-session          # start a chat, print the session id")
	fmt.Fprintln(out, "  levier run \"prompt\" --session <id>         # next turn of that chat")
	fmt.Fprintln(out, "  levier run watch <id>")
	fmt.Fprintln(out, "  levier run show <id> [--events]")
	fmt.Fprintln(out, "  levier run cancel <id> --yes")
	fmt.Fprintln(out, "  levier run resume <id> --value \"answer\"")
}

func runRunSubmit(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run submit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	prompt := flags.String("prompt", "", "user prompt")
	runtimeName := flags.String("runtime", "", "target runtime name, e.g. react1")
	provider := flags.String("provider", "", "provider name (default: control-plane default)")
	model := flags.String("model", "", "model name (default: provider default)")
	maxSteps := flags.Int("max-steps", 8, "maximum ReAct steps")
	sessionID := flags.String("session", "", "continue an existing session (chat) by id")
	newSession := flags.Bool("new-session", false, "start a new session and print its id")
	runMS := flags.Int64("run-ms", 60000, "run timeout in milliseconds")
	toolMS := flags.Int64("tool-ms", 10000, "per-tool timeout in milliseconds")
	idempotencyKey := flags.String("idempotency-key", "", "optional Idempotency-Key")
	requestID := flags.String("request-id", "", "optional X-Request-ID / trace correlation")
	watch := flags.Bool("watch", false, "watch until terminal")
	interval := flags.Duration("interval", 500*time.Millisecond, "watch poll interval")
	watchTimeout := flags.Duration("watch-timeout", 30*time.Minute, "watch timeout")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	if ok, code := parseFlagSet(flags, args, stdout, stderr); !ok {
		return code
	}
	if *credentialsPath == "" {
		fmt.Fprintln(stderr, "credentials path is required: pass --credentials, set LEVIER_CREDENTIALS, or run levier setup --credentials <path>")
		return 2
	}
	if strings.TrimSpace(*prompt) == "" {
		fmt.Fprintln(stderr, "prompt is required: --prompt")
		return 2
	}
	if strings.TrimSpace(*runtimeName) == "" {
		fmt.Fprintln(stderr, "runtime name is required: --runtime")
		return 2
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		fmt.Fprintf(stderr, "read credentials: %v\n", err)
		return 2
	}

	request := createRunRequest{
		RuntimeName: *runtimeName,
		Params:      map[string]any{"max_steps": *maxSteps},
		Input:       []chatMessage{{Role: "user", Content: *prompt}},
		Timeouts: timeoutRequest{
			RunMS:  *runMS,
			ToolMS: *toolMS,
		},
	}
	switch {
	case *newSession && *sessionID != "":
		fmt.Fprintln(stderr, "use either --session or --new-session, not both")
		return 2
	case *newSession:
		request.SessionID = newSessionID()
	case *sessionID != "":
		request.SessionID = *sessionID
	}
	if *provider != "" || *model != "" {
		request.Model = &modelRequest{Provider: *provider, Model: *model}
	}
	client := newAPIClient(resolveServer(*server, &credentials), credentials.APIKey, *timeout)
	submitted, err := client.createRun(context.Background(), request, *idempotencyKey, *requestID)
	if err != nil {
		return reportAPIError(err, stderr)
	}

	if *watch {
		if !*asJSON {
			fmt.Fprintf(stdout, "run submitted: %s\n", submitted.RunID)
			// The id is how the next turn finds this conversation again.
			if submitted.SessionID != "" {
				fmt.Fprintf(stdout, "session: %s\n", submitted.SessionID)
			}
		}
		return watchRun(client, submitted.RunID, *interval, *watchTimeout, *asJSON, stdout, stderr)
	}

	if *asJSON {
		return encodeJSON(stdout, runSubmitResult{RunID: submitted.RunID, Status: submitted.Status}, stderr)
	}
	fmt.Fprintf(stdout, "run submitted: %s\n", submitted.RunID)
	if submitted.SessionID != "" {
		fmt.Fprintf(stdout, "session: %s\n", submitted.SessionID)
	}
	fmt.Fprintf(stdout, "status: %s\n", submitted.Status)
	fmt.Fprintf(stdout, "next: levier run watch --run-id %s --credentials %s\n", submitted.RunID, *credentialsPath)
	return 0
}

func runRunWatch(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run watch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	runID := flags.String("run-id", "", "run id")
	interval := flags.Duration("interval", 500*time.Millisecond, "poll interval")
	watchTimeout := flags.Duration("timeout", 30*time.Minute, "watch timeout")
	requestTimeout := flags.Duration("request-timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	flagArgs, positionals := splitArgs(args, map[string]bool{
		"credentials": true, "server": true, "run-id": true,
		"interval": true, "timeout": true, "request-timeout": true,
	})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if *runID == "" && len(positionals) > 0 {
		*runID = positionals[0]
	}
	if *credentialsPath == "" {
		fmt.Fprintln(stderr, "credentials path is required: pass --credentials, set LEVIER_CREDENTIALS, or run levier init")
		return 2
	}
	if *runID == "" {
		fmt.Fprintln(stderr, "run id is required: levier run watch <run_id>")
		return 2
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		fmt.Fprintf(stderr, "read credentials: %v\n", err)
		return 2
	}
	client := newAPIClient(resolveServer(*server, &credentials), credentials.APIKey, *requestTimeout)
	return watchRun(client, *runID, *interval, *watchTimeout, *asJSON, stdout, stderr)
}

func watchRun(client *apiClient, runID string, interval, timeout time.Duration, asJSON bool, stdout, stderr io.Writer) int {
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	lastStatus := ""
	lastAttempt := 0
	lastSeq := int64(0)
	for {
		run, err := client.getRun(ctx, runID)
		if err != nil {
			if ctx.Err() != nil {
				fmt.Fprintf(stderr, "run watch timed out; run_id=%s last_status=%s\n", runID, lastStatus)
				return 5
			}
			return reportAPIError(err, stderr)
		}
		if !asJSON {
			printRunProgress(client, runID, &lastAttempt, &lastSeq, stdout)
		}
		if !asJSON && run.Status != lastStatus {
			fmt.Fprintf(stdout, "status: %s\n", run.Status)
			lastStatus = run.Status
		}
		if run.Status == "waiting" {
			resumed, code := askAndResume(client, runID, asJSON, stdout, stderr)
			if !resumed {
				return code
			}
			lastStatus = ""
			continue
		}
		if isTerminalStatus(run.Status) {
			return finishWatch(client, run, asJSON, stdout, stderr)
		}

		select {
		case <-ctx.Done():
			fmt.Fprintf(stderr, "run watch timed out; run_id=%s last_status=%s\n", runID, run.Status)
			return 5
		case <-time.After(interval):
		}
	}
}

// exitWaiting tells a script that the run paused and someone has to answer it.
// It is deliberately distinct from the timeout code: nothing is wrong.
const exitWaiting = 8

// pendingCall is the tool call a paused run is waiting on.
type pendingCall struct {
	InvocationID  string `json:"invocation_id"`
	ToolName      string `json:"tool"`
	ArgumentsJSON string `json:"arguments_json"`
	Question      string `json:"question,omitempty"`
	// Kind is "permission" when the call needs approval instead of an answer.
	Kind string `json:"kind"`
}

// askAndResume answers a waiting run. Interactive terminals ask directly; a
// script gets the pending request printed and the exitWaiting code so it can
// answer with `levier run resume`.
func askAndResume(
	client *apiClient,
	runID string,
	asJSON bool,
	stdout, stderr io.Writer,
) (bool, int) {
	pending := findPendingCall(client, runID)

	if asJSON {
		_ = encodeJSON(stdout, map[string]any{
			"run_id":  runID,
			"status":  "waiting",
			"pending": pending,
		}, stderr)
		return false, exitWaiting
	}

	if !interactiveStdin() {
		printWaitingHint(runID, stdout)
		return false, exitWaiting
	}

	printPending(pending, stdout)
	// The prompt goes to stderr so a piped stdout stays clean for scripts.
	fmt.Fprint(stderr, "  > ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	answer := strings.TrimSpace(line)
	if err != nil || answer == "" {
		// Nobody here can answer: leave the run for whoever can.
		printWaitingHint(runID, stdout)
		return false, exitWaiting
	}
	var value any = answer
	if pending != nil && pending.Kind == "permission" {
		value = map[string]any{"approve": isYes(answer)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := client.resumeRun(ctx, runID, value); err != nil {
		return false, reportAPIError(err, stderr)
	}
	fmt.Fprintf(stdout, "answered: %s\n", answer)
	return true, 0
}

func isYes(answer string) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes", "true", "1", "ok", "allow":
		return true
	default:
		return false
	}
}

func printWaitingHint(runID string, stdout io.Writer) {
	fmt.Fprintln(stdout, "run is waiting for an answer")
	fmt.Fprintf(stdout, "answer: levier run resume %s --value \"...\"\n", runID)
}

// findPendingCall returns the tool call the run stopped on: the last start that
// has no matching end.
func findPendingCall(client *apiClient, runID string) *pendingCall {
	page, err := client.listRunEvents(context.Background(), runID, 0, 0, 1000)
	if err != nil {
		return nil
	}
	open := make(map[string]*pendingCall)
	order := make([]string, 0, 4)
	var approval *pendingCall
	for _, event := range page.Events {
		invocationID, _ := event.Data["invocation_id"].(string)
		switch event.EventType {
		case "TOOL_CALL_BEGIN":
			call := &pendingCall{InvocationID: invocationID, Kind: "question"}
			call.ToolName, _ = event.Data["tool_name"].(string)
			call.ArgumentsJSON, _ = event.Data["arguments_json"].(string)
			if invocationID != "" {
				open[invocationID] = call
				order = append(order, invocationID)
			}
		case "TOOL_CALL_END":
			call, seen := open[invocationID]
			delete(open, invocationID)
			// An approval pause closes the call with "needs a person" instead of
			// a result, so this is the second shape a pause can take.
			if seen && event.Data["error_code"] == "TOOL_APPROVAL_REQUIRED" {
				call.Kind = "permission"
				approval = call
			}
		}
	}
	if approval != nil {
		return approval
	}
	for index := len(order) - 1; index >= 0; index-- {
		if call, ok := open[order[index]]; ok {
			call.Question = questionFromArguments(call.ArgumentsJSON)
			return call
		}
	}
	return nil
}

// questionFromArguments lifts the human-readable question out of the pending
// arguments so the terminal prompt does not show raw JSON.
func questionFromArguments(argumentsJSON string) string {
	var arguments map[string]any
	if err := json.Unmarshal([]byte(argumentsJSON), &arguments); err != nil {
		return ""
	}
	for _, key := range []string{"question", "prompt", "reason", "message"} {
		if text, ok := arguments[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func printPending(pending *pendingCall, stdout io.Writer) {
	if pending == nil {
		fmt.Fprintf(stdout, "  run is waiting for an external answer\n")
		return
	}
	if pending.Kind == "permission" {
		fmt.Fprintf(stdout, "  %s asks for permission to run\n", pending.ToolName)
		if arguments := strings.TrimSpace(pending.ArgumentsJSON); arguments != "" && arguments != "{}" {
			fmt.Fprintf(stdout, "  arguments: %s\n", arguments)
		}
		fmt.Fprintf(stdout, "  allow? [y/N]\n")
		return
	}
	if pending.Question != "" {
		fmt.Fprintf(stdout, "  %s asks: %s\n", pending.ToolName, pending.Question)
		return
	}
	fmt.Fprintf(stdout, "  %s is waiting for an answer\n", pending.ToolName)
}

// interactiveStdin reports whether a person is at the terminal.
func interactiveStdin() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func printRunProgress(client *apiClient, runID string, lastAttempt *int, lastSeq *int64, stdout io.Writer) {
	page, err := client.listRunEvents(context.Background(), runID, *lastAttempt, *lastSeq, 100)
	if err != nil {
		return
	}
	for _, event := range page.Events {
		switch event.EventType {
		case "TOOL_CALL_BEGIN":
			name, _ := event.Data["tool_name"].(string)
			fmt.Fprintf(stdout, "tool -> %s\n", name)
		case "TOOL_CALL_END":
			name, _ := event.Data["tool_name"].(string)
			if ok, _ := event.Data["ok"].(bool); ok {
				fmt.Fprintf(stdout, "tool <- %s ok\n", name)
			} else {
				code, _ := event.Data["error_code"].(string)
				fmt.Fprintf(stdout, "tool <- %s %s\n", name, code)
			}
		case "ERROR":
			code, _ := event.Data["code"].(string)
			message, _ := event.Data["message"].(string)
			fmt.Fprintf(stdout, "error: %s %s\n", code, message)
		}
	}
	if page.NextAttempt > 0 {
		*lastAttempt = page.NextAttempt
	}
	if page.NextSeq > 0 {
		*lastSeq = page.NextSeq
	}
}

func finishWatch(client *apiClient, run runView, asJSON bool, stdout, stderr io.Writer) int {
	events, err := client.listRunEvents(context.Background(), run.RunID, 0, 0, 1000)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	result := runWatchResult{
		RunID:       run.RunID,
		RuntimeName: run.RuntimeName,
		Status:      run.Status,
		Attempt:     run.Attempt,
		Events:      len(events.Events),
	}
	for _, event := range events.Events {
		if event.EventType != "MESSAGE_COMPLETED" {
			continue
		}
		if content, ok := event.Data["content"].(string); ok {
			result.FinalMessage = content
		}
	}

	if asJSON {
		return encodeJSON(stdout, result, stderr)
	}
	if result.RuntimeName != "" {
		fmt.Fprintf(stdout, "runtime_name: %s\n", result.RuntimeName)
	}
	if result.FinalMessage != "" {
		fmt.Fprintf(stdout, "final: %s\n", result.FinalMessage)
	}
	if run.Status == "failed" {
		fmt.Fprintln(stdout, "hint: start the App tools with `levier dev`, or inspect `levier run show <id> --events`")
	}
	return terminalExitCode(run.Status)
}

func runRunShow(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	runID := flags.String("run-id", "", "run id")
	events := flags.Bool("events", false, "include run events")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	flagArgs, positionals := splitArgs(args, map[string]bool{
		"credentials": true, "server": true, "run-id": true, "timeout": true,
	})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if *runID == "" && len(positionals) > 0 {
		*runID = positionals[0]
	}
	if *credentialsPath == "" {
		fmt.Fprintln(stderr, "credentials path is required: pass --credentials, set LEVIER_CREDENTIALS, or run levier init")
		return 2
	}
	if *runID == "" {
		fmt.Fprintln(stderr, "run id is required: levier run show <run_id>")
		return 2
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		fmt.Fprintf(stderr, "read credentials: %v\n", err)
		return 2
	}
	client := newAPIClient(resolveServer(*server, &credentials), credentials.APIKey, *timeout)
	run, err := client.getRun(context.Background(), *runID)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	if !*events {
		if *asJSON {
			return encodeJSON(stdout, run, stderr)
		}
		fmt.Fprintf(stdout, "run_id       %s\n", run.RunID)
		fmt.Fprintf(stdout, "status       %s\n", run.Status)
		fmt.Fprintf(stdout, "runtime      %s\n", run.RuntimeName)
		fmt.Fprintf(stdout, "attempt      %d\n", run.Attempt)
		fmt.Fprintf(stdout, "session_id   %s\n", run.SessionID)
		fmt.Fprintf(stdout, "trace_id     %s\n", run.TraceID)
		fmt.Fprintf(stdout, "created_at   %s\n", run.CreatedAt)
		fmt.Fprintf(stdout, "updated_at   %s\n", run.UpdatedAt)
		return 0
	}
	eventPage, err := client.listRunEvents(context.Background(), *runID, 0, 0, 1000)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, map[string]any{"run": run, "events": eventPage.Events}, stderr)
	}
	fmt.Fprintf(stdout, "run_id       %s\n", run.RunID)
	fmt.Fprintf(stdout, "status       %s\n", run.Status)
	fmt.Fprintf(stdout, "runtime      %s\n", run.RuntimeName)
	for _, event := range eventPage.Events {
		fmt.Fprintf(stdout, "[%d] %-22s %s\n", event.Seq, event.EventType, event.Source)
	}
	return 0
}

func runRunCancel(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run cancel", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	runID := flags.String("run-id", "", "run id")
	yes := flags.Bool("yes", false, "confirm cancellation")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	flagArgs, positionals := splitArgs(args, map[string]bool{
		"credentials": true, "server": true, "run-id": true, "timeout": true,
	})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if *runID == "" && len(positionals) > 0 {
		*runID = positionals[0]
	}
	if *credentialsPath == "" {
		fmt.Fprintln(stderr, "credentials path is required: pass --credentials, set LEVIER_CREDENTIALS, or run levier init")
		return 2
	}
	if *runID == "" {
		fmt.Fprintln(stderr, "run id is required: levier run cancel <run_id>")
		return 2
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		fmt.Fprintf(stderr, "read credentials: %v\n", err)
		return 2
	}
	client := newAPIClient(resolveServer(*server, &credentials), credentials.APIKey, *timeout)
	run, err := client.getRun(context.Background(), *runID)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	if isTerminalStatus(run.Status) {
		fmt.Fprintf(stderr, "run %s is already %s\n", run.RunID, run.Status)
		return 5
	}
	if !requireConfirmation(*yes, fmt.Sprintf("Cancel run %s (current status %s)?", run.RunID, run.Status), stdout, stderr) {
		return 5
	}
	cancelled, err := client.cancelRun(context.Background(), *runID)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, runSubmitResult{RunID: cancelled.RunID, Status: cancelled.Status}, stderr)
	}
	fmt.Fprintf(stdout, "run cancelled: %s\n", cancelled.RunID)
	fmt.Fprintf(stdout, "status: %s\n", cancelled.Status)
	return 0
}

// runRunResume answers a waiting run from a script or a terminal.
func runRunResume(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run resume", flag.ContinueOnError)
	flags.SetOutput(stderr)
	credentialsPath := flags.String("credentials", defaultCredentialsValue(), "credentials file")
	server := flags.String("server", "", "Levier HTTP address")
	runID := flags.String("run-id", "", "run id")
	value := flags.String("value", "", "answer to give the waiting run")
	approve := flags.Bool("approve", false, "approve the pending tool call")
	deny := flags.Bool("deny", false, "deny the pending tool call")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flags.Bool("json", false, "print JSON")
	flagArgs, positionals := splitArgs(args, map[string]bool{
		"credentials": true, "server": true, "run-id": true,
		"value": true, "timeout": true,
	})
	if ok, code := parseFlagSet(flags, flagArgs, stdout, stderr); !ok {
		return code
	}
	if *runID == "" && len(positionals) > 0 {
		*runID = positionals[0]
	}
	if *runID == "" {
		fmt.Fprintln(stderr, "run id is required: levier run resume <run_id> --value \"...\"")
		return 2
	}
	credentials, err := readCredentials(*credentialsPath)
	if err != nil {
		fmt.Fprintf(stderr, "read credentials: %v\n", err)
		return 2
	}
	client := newAPIClient(resolveServer(*server, &credentials), credentials.APIKey, *timeout)
	var payload any = *value
	if *approve || *deny {
		payload = map[string]any{"approve": *approve && !*deny}
	}
	resumed, err := client.resumeRun(context.Background(), *runID, payload)
	if err != nil {
		return reportAPIError(err, stderr)
	}
	if *asJSON {
		return encodeJSON(stdout, runSubmitResult{RunID: resumed.RunID, Status: resumed.Status}, stderr)
	}
	fmt.Fprintf(stdout, "run resumed: %s\n", resumed.RunID)
	fmt.Fprintf(stdout, "status: %s\n", resumed.Status)
	return 0
}

// splitRunArgs allows the prompt to appear before or between flags, which is
// how people naturally type `levier run "hello" --runtime echo1`.
func splitRunArgs(args []string) ([]string, string) {
	flagArgs, promptParts := splitArgs(args, map[string]bool{
		"credentials": true, "server": true, "runtime": true,
		"provider": true, "model": true, "max-steps": true,
		"run-ms": true, "tool-ms": true, "interval": true,
		"watch-timeout": true, "timeout": true, "app": true,
		"python": true, "session": true,
	})
	return flagArgs, strings.TrimSpace(strings.Join(promptParts, " "))
}

func isTerminalStatus(status string) bool {
	switch status {
	case "completed", "failed", "cancelled", "timeout":
		return true
	default:
		return false
	}
}

func terminalExitCode(status string) int {
	switch status {
	case "completed":
		return 0
	case "cancelled", "timeout":
		return 5
	default:
		return 1
	}
}

func encodeJSON(out io.Writer, value any, stderr io.Writer) int {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		fmt.Fprintf(stderr, "encode JSON: %v\n", err)
		return 1
	}
	return 0
}
