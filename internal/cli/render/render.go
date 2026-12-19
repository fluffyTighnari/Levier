// Package render owns CLI output formats: human and JSON success, waiting
// objects, the unified error envelope, confirmation and dry-run rules
// (docs/specs/CLI_PARADIGM.md §9).
//
// Levier — internal/cli/render
// Copyright 2026 The Levier Authors.
package render

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

// Streams groups the process output streams used by the CLI kernel.
type Streams struct {
	Out io.Writer
	Err io.Writer
}

// ErrorBody is the error object inside the unified error envelope
// (CLI-OUT-003).
type ErrorBody struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Retryable bool           `json:"retryable"`
	Fix       string         `json:"fix,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

// ErrorEnvelope is the single JSON document emitted on stdout for failures.
type ErrorEnvelope struct {
	OK    bool      `json:"ok"`
	Error ErrorBody `json:"error"`
}

// Waiting is the third JSON shape (CLI-OUT-004) for runs that need external
// input; it is only used with exit code 8.
type Waiting struct {
	OK      bool   `json:"ok"`
	Status  string `json:"status"`
	RunID   string `json:"run_id"`
	Pending any    `json:"pending,omitempty"`
	Message string `json:"message,omitempty"`
}

// NewWaiting builds a waiting object with the required status.
func NewWaiting(runID string, pending any, message string) Waiting {
	return Waiting{OK: true, Status: "waiting", RunID: runID, Pending: pending, Message: message}
}

// JSONSuccess writes a single success JSON object with "ok": true on out.
// value must encode to a JSON object (map or struct).
func JSONSuccess(out io.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		return fmt.Errorf("success payload must be a JSON object: %w", err)
	}
	object["ok"] = true
	return writeJSON(out, object)
}

// JSONObject writes an arbitrary object without forcing "ok" (used only for
// protocol/stream payloads explicitly outside the --json contract).
func JSONObject(out io.Writer, value any) error {
	return writeJSON(out, value)
}

// JSONWaiting writes a waiting object (CLI-OUT-004).
func JSONWaiting(out io.Writer, waiting Waiting) error {
	waiting.OK = true
	waiting.Status = "waiting"
	return writeJSON(out, waiting)
}

// JSONError writes the unified error envelope to out.
func JSONError(out io.Writer, err *clierr.Error) error {
	if err == nil {
		err = clierr.New(clierr.Internal, "unknown error")
	}
	body := ErrorBody{
		Code:      string(err.Code),
		Message:   RedactString(err.Message),
		Retryable: err.Retryable,
		Fix:       RedactString(err.Fix),
		RequestID: err.RequestID,
		Details:   RedactMap(err.Details),
	}
	if body.Code == "" {
		body.Code = string(clierr.Internal)
	}
	return writeJSON(out, ErrorEnvelope{OK: false, Error: body})
}

// HumanError prints the human-readable error format (CLI-OUT-005) to stderr
// and returns the unified exit code.
func HumanError(stderr io.Writer, err *clierr.Error) int {
	if err == nil {
		return clierr.ExitOK
	}
	code := err.Code
	if code == "" {
		code = clierr.Internal
	}
	fmt.Fprintf(stderr, "error: %s (%s)\n", RedactString(err.Message), code)
	if err.Fix != "" {
		fmt.Fprintf(stderr, "fix: %s\n", RedactString(err.Fix))
	}
	return err.ExitCode()
}

// Failure renders err in JSON (stdout envelope) or human (stderr) form and
// returns the mapped exit code.
func Failure(streams Streams, jsonMode bool, err error) int {
	cliErr, ok := clierr.As(err)
	if !ok || cliErr == nil {
		message := "internal error"
		if err != nil && err.Error() != "" {
			message = err.Error()
		}
		cliErr = clierr.New(clierr.Internal, RedactString(message))
	}
	if jsonMode {
		if encodeErr := JSONError(streams.Out, cliErr); encodeErr != nil {
			fmt.Fprintf(streams.Err, "encode error envelope: %v\n", encodeErr)
		}
		return cliErr.ExitCode()
	}
	return HumanError(streams.Err, cliErr)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
