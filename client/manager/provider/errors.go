package provider

import (
	"errors"
	"fmt"
)

// Sentinel errors for provider operations.
var (
	ErrNotFound            = errors.New("resource not found")
	ErrUnauthorized        = errors.New("unauthorized — token invalid or expired")
	ErrForbidden           = errors.New("forbidden — insufficient permissions")
	ErrRateLimit           = errors.New("rate limited — try again later")
	ErrProviderUnreachable = errors.New("provider API unreachable")
	ErrTokenMissing        = errors.New("no provider token configured")
)

// StatusError represents an HTTP error from the provider API.
// Implements errors.Is matching for sentinel errors based on status code.
type StatusError struct {
	StatusCode int
	Message    string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("provider API returned %d: %s", e.StatusCode, e.Message)
}

// Is maps HTTP status codes to sentinel errors for use with errors.Is.
func (e *StatusError) Is(target error) bool {
	switch {
	case target == ErrNotFound && e.StatusCode == 404:
		return true
	case target == ErrUnauthorized && e.StatusCode == 401:
		return true
	case target == ErrForbidden && e.StatusCode == 403:
		return true
	case target == ErrRateLimit && e.StatusCode == 429:
		return true
	default:
		return false
	}
}
