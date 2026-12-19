// Package clierr defines the shared CLI error model, error codes and the
// unified exit-code mapping from docs/specs/CLI_PARADIGM.md §9.2.
//
// Levier — internal/cli/clierr
// Copyright 2026 The Levier Authors.
package clierr

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// Code is a stable machine-readable CLI error code (CLI-EXIT-002).
type Code string

const (
	InvalidArgument        Code = "INVALID_ARGUMENT"
	ConfigError            Code = "CONFIG_ERROR"
	NotFound               Code = "NOT_FOUND"
	AuthRequired           Code = "AUTH_REQUIRED"
	CredentialsError       Code = "CREDENTIALS_ERROR"
	Unauthorized           Code = "UNAUTHORIZED"
	Forbidden              Code = "FORBIDDEN"
	NetworkError           Code = "NETWORK_ERROR"
	UpstreamError          Code = "UPSTREAM_ERROR"
	RateLimited            Code = "RATE_LIMITED"
	RequestTimeout         Code = "REQUEST_TIMEOUT"
	ResponseTooLarge       Code = "RESPONSE_TOO_LARGE"
	ConfirmationRequired   Code = "CONFIRMATION_REQUIRED"
	Conflict               Code = "CONFLICT"
	PreconditionFailed     Code = "PRECONDITION_FAILED"
	Cancelled              Code = "CANCELLED"
	OperationTimeout       Code = "OPERATION_TIMEOUT"
	ChildProcessFailed     Code = "CHILD_PROCESS_FAILED"
	ConfigValidationFailed Code = "CONFIG_VALIDATION_FAILED"
	ExecutionFailed        Code = "EXECUTION_FAILED"
	CheckFailed            Code = "CHECK_FAILED"
	Internal               Code = "INTERNAL"
)

// Exit codes from CLI-EXIT-001.
const (
	ExitOK           = 0
	ExitFailure      = 1
	ExitUsage        = 2
	ExitAuth         = 3
	ExitUpstream     = 4
	ExitRejected     = 5
	ExitChildProcess = 6
	ExitWaiting      = 8
)

// Known reports whether code is in the standard vocabulary and returns the
// canonical spelling.
func Known(value string) (Code, bool) {
	upper := Code(strings.ToUpper(strings.TrimSpace(value)))
	if _, ok := codeExit[upper]; ok {
		return upper, true
	}
	return "", false
}

var codeExit = map[Code]int{
	InvalidArgument:        ExitUsage,
	ConfigError:            ExitUsage,
	NotFound:               ExitUsage,
	AuthRequired:           ExitAuth,
	CredentialsError:       ExitAuth,
	Unauthorized:           ExitAuth,
	Forbidden:              ExitAuth,
	NetworkError:           ExitUpstream,
	UpstreamError:          ExitUpstream,
	RateLimited:            ExitUpstream,
	RequestTimeout:         ExitUpstream,
	ResponseTooLarge:       ExitUpstream,
	ConfirmationRequired:   ExitRejected,
	Conflict:               ExitRejected,
	PreconditionFailed:     ExitRejected,
	Cancelled:              ExitRejected,
	OperationTimeout:       ExitRejected,
	ChildProcessFailed:     ExitChildProcess,
	ConfigValidationFailed: ExitFailure,
	ExecutionFailed:        ExitFailure,
	CheckFailed:            ExitFailure,
	Internal:               ExitFailure,
}

// ExitCodeForCode maps a standard error code to its process exit code.
func ExitCodeForCode(code Code) int {
	if exit, ok := codeExit[code]; ok {
		return exit
	}
	return ExitFailure
}

// Error is the structured CLI error carried between layers and rendered as
// the unified error envelope (CLI-OUT-003).
type Error struct {
	Code      Code
	Message   string
	Retryable bool
	Fix       string
	RequestID string
	Details   map[string]any
	// Status records the HTTP status when the error came from the control
	// plane; it is not rendered directly.
	Status int
}

// New builds a CLI error with a standard code.
func New(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	if e.RequestID != "" {
		return fmt.Sprintf("%s (%s, request_id=%s)", e.Message, e.Code, e.RequestID)
	}
	return fmt.Sprintf("%s (%s)", e.Message, e.Code)
}

// ExitCode returns the process exit code for this error.
func (e *Error) ExitCode() int {
	if e == nil {
		return ExitOK
	}
	return ExitCodeForCode(e.Code)
}

// WithFix attaches an actionable fix hint and returns the receiver.
func (e *Error) WithFix(fix string) *Error {
	if e != nil {
		e.Fix = fix
	}
	return e
}

// WithRequestID attaches a request id and returns the receiver.
func (e *Error) WithRequestID(id string) *Error {
	if e != nil {
		e.RequestID = id
	}
	return e
}

// WithRetryable marks the error retryable and returns the receiver.
func (e *Error) WithRetryable(retryable bool) *Error {
	if e != nil {
		e.Retryable = retryable
	}
	return e
}

// WithDetail records a safe detail entry and returns the receiver.
func (e *Error) WithDetail(key string, value any) *Error {
	if e != nil {
		if e.Details == nil {
			e.Details = map[string]any{}
		}
		e.Details[key] = value
	}
	return e
}

// As extracts a structured CLI error from err.
func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// ExitCode maps any error to the unified process exit code. Unknown errors
// are treated as internal failures (exit 1).
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	if cliErr, ok := As(err); ok {
		return cliErr.ExitCode()
	}
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return ExitFailure
}

// HTTPStatusExit maps an HTTP status code to the unified exit code
// (CLI-EXIT-003).
func HTTPStatusExit(status int) int {
	switch {
	case status == 400 || status == 404 || status == 422:
		return ExitUsage
	case status == 401 || status == 403:
		return ExitAuth
	case status == 409 || status == 412:
		return ExitRejected
	case status == 429 || status >= 500:
		return ExitUpstream
	case status >= 400:
		return ExitUpstream
	default:
		return ExitFailure
	}
}

// DefaultCodeForStatus returns the default code for an HTTP status bucket.
func DefaultCodeForStatus(status int) Code {
	switch {
	case status == 400 || status == 422:
		return InvalidArgument
	case status == 404:
		return NotFound
	case status == 401:
		return Unauthorized
	case status == 403:
		return Forbidden
	case status == 409:
		return Conflict
	case status == 412:
		return PreconditionFailed
	case status == 429:
		return RateLimited
	case status >= 500:
		return UpstreamError
	default:
		return UpstreamError
	}
}

// FromHTTP classifies an HTTP failure using CLI-EXIT-002/003. upstreamCode is
// the server envelope error.code (empty when the response had no envelope),
// message is the safe message (never raw response body), requestID is the
// server or local request id.
func FromHTTP(status int, upstreamCode, message, requestID string, retryable bool) *Error {
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("control plane returned HTTP %d", status)
	}
	exit := HTTPStatusExit(status)
	code := DefaultCodeForStatus(status)
	rawCode := strings.TrimSpace(upstreamCode)
	var details map[string]any
	statusBucket := status == 400 || status == 404 || status == 422 ||
		status == 401 || status == 403 || status == 409 || status == 412 ||
		status == 429 || status >= 500
	if rawCode != "" {
		if known, ok := Known(rawCode); ok {
			switch {
			case ExitCodeForCode(known) == exit:
				code = known
			case !statusBucket && status >= 400 && status < 500:
				// Other 4xx: follow the envelope code per CLI-EXIT-003.
				code = known
				exit = ExitCodeForCode(known)
			default:
				details = map[string]any{"upstream_code": known}
			}
		} else {
			// Unknown business codes are upstream errors (CLI-EXIT-002) with the
			// original code exposed in safe details.
			code = UpstreamError
			exit = ExitUpstream
			details = map[string]any{"upstream_code": rawCode}
		}
	}
	return &Error{
		Code:      code,
		Message:   strings.TrimSpace(message),
		Retryable: retryable || status == 429 || status >= 500 || exit == ExitUpstream,
		RequestID: requestID,
		Details:   details,
		Status:    status,
	}
}

// FromTransport classifies an HTTP transport/client error (connection, DNS,
// timeout, response decode/size). It always maps to exit 4.
func FromTransport(err error) *Error {
	if err == nil {
		return nil
	}
	if cliErr, ok := As(err); ok {
		return cliErr
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return New(RequestTimeout, "request timed out").WithRetryable(true)
	case errors.Is(err, context.Canceled):
		return New(Cancelled, "request cancelled")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return New(RequestTimeout, "request timed out").WithRetryable(true)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return New(RequestTimeout, "request timed out").WithRetryable(true)
	}
	var timeoutErr interface{ Timeout() bool }
	if errors.As(err, &timeoutErr) && timeoutErr.Timeout() {
		return New(RequestTimeout, "request timed out").WithRetryable(true)
	}
	return New(NetworkError, sanitizeTransportMessage(err)).WithRetryable(true)
}

// sanitizeTransportMessage limits transport error text and strips embedded
// credentials URLs if any.
func sanitizeTransportMessage(err error) string {
	text := strings.TrimSpace(err.Error())
	// Do not echo userinfo-style credentials from nested URLs.
	if scheme := strings.Index(text, "://"); scheme >= 0 {
		start := scheme + 3
		if at := strings.Index(text[start:], "@"); at >= 0 {
			end := start + at
			if !strings.ContainsAny(text[start:end], "/?#") {
				text = text[:start] + "***" + text[end:]
			}
		}
	}
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}

// IsTimeout reports whether err is a deadline/timeout style failure.
func IsTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var timeoutErr interface{ Timeout() bool }
	return errors.As(err, &timeoutErr) && timeoutErr.Timeout()
}

// TimeoutError builds a unified timeout error.
func TimeoutError(operation string, timeout time.Duration) *Error {
	message := fmt.Sprintf("%s timed out", operation)
	if timeout > 0 {
		message = fmt.Sprintf("%s timed out after %s", operation, timeout)
	}
	return New(OperationTimeout, message).WithFix("increase the timeout or check the control plane")
}
