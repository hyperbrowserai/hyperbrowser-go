// Package apierror defines the error type every SDK package returns. The root
// package re-exports it as hyperbrowser.Error.
package apierror

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Service names the API an error came from.
type Service string

const (
	// ServiceControl is the Hyperbrowser API itself.
	ServiceControl Service = "control"
	// ServiceRuntime is the API inside a running sandbox.
	ServiceRuntime Service = "runtime"
)

// Error is returned by every SDK method that fails. Read it with errors.As:
//
//	var apiErr *hyperbrowser.Error
//	if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
//		// ...
//	}
type Error struct {
	// StatusCode is the HTTP status, or 0 when no response was received.
	StatusCode int
	// Code is the API's machine-readable code, such as "SECRET_NOT_FOUND", or
	// a lowercase code set by the SDK, such as "request_aborted".
	Code string
	// Message describes what went wrong.
	Message string
	// RequestID identifies the request to Hyperbrowser support.
	RequestID string
	// Retryable reports whether the same request may succeed later.
	Retryable bool
	// Service is the API the request was sent to.
	Service Service
	// Method and Path name the request. Path never includes the query.
	Method string
	Path   string
	// Details is the decoded error's JSON: the response body for an API error.
	Details json.RawMessage
	// Err is the underlying error, if any. It is what Unwrap returns.
	Err error
}

// Error formats the message with the facts needed to report it.
func (e *Error) Error() string {
	var facts []string
	if e.StatusCode != 0 {
		facts = append(facts, fmt.Sprintf("status %d", e.StatusCode))
	}
	if e.Code != "" {
		facts = append(facts, "code "+e.Code)
	}
	if e.RequestID != "" {
		facts = append(facts, "request "+e.RequestID)
	}
	message := "hyperbrowser: " + e.Message
	if len(facts) > 0 {
		message += " (" + strings.Join(facts, ", ") + ")"
	}
	return message
}

// Unwrap returns the underlying error, so errors.Is(err, context.Canceled)
// works on a canceled call.
func (e *Error) Unwrap() error { return e.Err }

// Invalid returns the error for a request the SDK refuses to send.
func Invalid(format string, args ...any) *Error {
	return &Error{Code: "invalid_request", Message: fmt.Sprintf(format, args...)}
}
