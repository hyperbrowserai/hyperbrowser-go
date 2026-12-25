package hyperbrowser

import "github.com/hyperbrowserai/hyperbrowser-go/internal/apierror"

// Error is returned by every method that fails. Read it with errors.As:
//
//	var apiErr *hyperbrowser.Error
//	if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
//		// ...
//	}
type Error = apierror.Error

// Service names the API an Error came from.
type Service = apierror.Service

const (
	// ServiceControl is the Hyperbrowser API.
	ServiceControl = apierror.ServiceControl
	// ServiceRuntime is the API inside a running sandbox.
	ServiceRuntime = apierror.ServiceRuntime
)

func invalidRequest(format string, args ...any) *Error {
	return apierror.Invalid(format, args...)
}
