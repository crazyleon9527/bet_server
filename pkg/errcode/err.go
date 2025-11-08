package errcode

import (
	"fmt"
	"net/http"
)

// Error represents a structured error with a code, message, and details.
// It implements the standard Go `error` interface.
type Error struct {
	Code    uint64   `json:"code"`
	Message string   `json:"message"`
	Details []string `json:"details,omitempty"` // Optional additional details
}

// Implements the error interface
func (e *Error) Error() string {
	return fmt.Sprintf("Error - Code: %d, Message: %s", e.Code, e.Message)
}

// New creates a new Error instance.
func New(code uint64, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

// WithDetails adds details to an existing Error.
func (e *Error) WithDetails(details ...string) *Error {
	newErr := *e
	newErr.Details = append(newErr.Details, details...)
	return &newErr
}

// StatusCode returns the associated HTTP status code for an error.
// Defaults to 500 Internal Server Error if not explicitly mapped.
func (e *Error) StatusCode() uint64 {
	switch e.Code {
	case Success.Code:
		return http.StatusOK
	case ErrBadRequest.Code, ErrInvalidParams.Code:
		return http.StatusBadRequest
	case ErrUnauthorized.Code, ErrInvalidToken.Code, ErrInvalidCredentials.Code:
		return http.StatusUnauthorized
	case ErrForbidden.Code, ErrInvalidPartner.Code:
		return http.StatusForbidden
	case ErrNotFound.Code:
		return http.StatusNotFound
	case ErrRequestTimeout.Code, ErrRequestExpired.Code:
		return http.StatusRequestTimeout
	default:
		return http.StatusInternalServerError
	}
}

// =============================================================================
// Predefined Common Error Codes
// The range 1000-1999 is for common errors.
// =============================================================================
var (
	Success            = New(0, "Success")
	ErrInternalServer  = New(1001, "Internal server error")
	ErrBadRequest      = New(1002, "Bad request")
	ErrInvalidParams   = New(1003, "Invalid parameters")
	ErrNotFound        = New(1004, "Resource not found")
	ErrUnauthorized    = New(1005, "Unauthorized")
	ErrForbidden       = New(1006, "Permission denied")
	ErrRequestTimeout  = New(1007, "Request timeout")
	ErrTooManyRequests = New(1008, "Too many requests")
)

// =============================================================================
// Predefined Business-Specific Error Codes
// The range 2000-2999 is for business-specific errors (e.g., auth, user).
// =============================================================================
var (
	// Auth Errors (2000-2099)
	ErrInvalidToken       = New(2001, "Invalid or expired token")
	ErrInvalidCredentials = New(2002, "Invalid credentials or decryption failed")
	ErrInvalidPartner     = New(2003, "Invalid partner or partner is not active")
	ErrRequestExpired     = New(2004, "Request has expired (replay attack)")

	// User Errors (2100-2199)
	ErrUserNotFound   = New(2101, "User not found")
	ErrUsernameExists = New(2102, "Username already exists")
	ErrUserBanned     = New(2103, "User is banned")
)
