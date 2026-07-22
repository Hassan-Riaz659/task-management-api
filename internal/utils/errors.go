// Package utils contains small, stateless helpers shared across layers:
// a typed application error, HTTP response envelopes, and other generic
// helpers that don't belong to a specific domain package.
package utils

import (
	"context"
	"errors"
	"net/http"
)

// ErrorCode is a stable, machine-readable identifier for an error condition.
// Clients (and automated tests) should branch on this rather than on the
// human-readable message, which may change wording over time.
type ErrorCode string

const (
	ErrCodeValidation      ErrorCode = "VALIDATION_ERROR"
	ErrCodeUnauthorized    ErrorCode = "UNAUTHORIZED"
	ErrCodeForbidden       ErrorCode = "FORBIDDEN"
	ErrCodeNotFound        ErrorCode = "NOT_FOUND"
	ErrCodeConflict        ErrorCode = "CONFLICT"
	ErrCodeInternal        ErrorCode = "INTERNAL_ERROR"
	ErrCodeBadRequest      ErrorCode = "BAD_REQUEST"
	ErrCodeInvalidCreds    ErrorCode = "INVALID_CREDENTIALS"
	ErrCodeTooManyRequests ErrorCode = "TOO_MANY_REQUESTS"
	ErrCodeTimeout         ErrorCode = "TIMEOUT"
	ErrCodeCanceled        ErrorCode = "CLIENT_CLOSED_REQUEST"
)

// statusClientClosedRequest (499) is a widely-used (nginx-originated, not an
// IANA-registered) convention for "the client disconnected before the
// server could respond." net/http has no matching constant, so it's spelled
// out here rather than invented as a magic number inline.
const statusClientClosedRequest = 499

// AppError is the single error type that crosses layer boundaries in this
// application. Services and repositories return *AppError (or wrap a lower
// level error inside one) so that handlers can translate errors into HTTP
// responses purely mechanically, without needing to know about
// domain-specific failure cases.
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Status  int       `json:"-"`
	Err     error     `json:"-"` // wrapped underlying error (e.g. a driver error), never serialized to the client
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap allows errors.Is / errors.As to see through to the wrapped error.
func (e *AppError) Unwrap() error {
	return e.Err
}

// NewAppError builds a fully custom AppError. Prefer the specific
// constructors below where one fits, and reserve this for one-off cases.
func NewAppError(code ErrorCode, message string, status int, err error) *AppError {
	return &AppError{Code: code, Message: message, Status: status, Err: err}
}

func NewValidationError(message string) *AppError {
	return &AppError{Code: ErrCodeValidation, Message: message, Status: http.StatusBadRequest}
}

func NewBadRequestError(message string) *AppError {
	return &AppError{Code: ErrCodeBadRequest, Message: message, Status: http.StatusBadRequest}
}

func NewUnauthorizedError(message string) *AppError {
	return &AppError{Code: ErrCodeUnauthorized, Message: message, Status: http.StatusUnauthorized}
}

func NewInvalidCredentialsError() *AppError {
	return &AppError{Code: ErrCodeInvalidCreds, Message: "invalid email or password", Status: http.StatusUnauthorized}
}

func NewForbiddenError(message string) *AppError {
	return &AppError{Code: ErrCodeForbidden, Message: message, Status: http.StatusForbidden}
}

func NewNotFoundError(message string) *AppError {
	return &AppError{Code: ErrCodeNotFound, Message: message, Status: http.StatusNotFound}
}

func NewConflictError(message string) *AppError {
	return &AppError{Code: ErrCodeConflict, Message: message, Status: http.StatusConflict}
}

// NewInternalError wraps an unexpected, non-domain error (e.g. a database
// connectivity failure). The wrapped error is logged server-side but its
// details are never leaked to the client — the client only ever sees a
// generic message appropriate to the error's classification.
//
// GO CONCEPT — errors.Is against context sentinel errors:
// a cancelled/timed-out request context surfaces here as a plain error
// returned from a database call (GORM/pgx propagate ctx.Err() through their
// own error wrapping), so errors.Is is used — not a type assertion or
// string match — to see through that wrapping and detect the two sentinel
// values context.Canceled/context.DeadlineExceeded defines. Classifying
// these separately from "true" internal errors matters operationally: a
// 504/499 here means the client (or a downstream deadline) gave up, not
// that the service is broken, so these shouldn't page anyone or count
// against an error-rate SLO the same way a real 500 should.
func NewInternalError(err error) *AppError {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return &AppError{
			Code:    ErrCodeTimeout,
			Message: "the request timed out",
			Status:  http.StatusGatewayTimeout,
			Err:     err,
		}
	case errors.Is(err, context.Canceled):
		return &AppError{
			Code:    ErrCodeCanceled,
			Message: "the request was canceled",
			Status:  statusClientClosedRequest,
			Err:     err,
		}
	default:
		return &AppError{
			Code:    ErrCodeInternal,
			Message: "an unexpected error occurred",
			Status:  http.StatusInternalServerError,
			Err:     err,
		}
	}
}

// NewTooManyRequestsError builds the 429 error returned by the rate-limiter
// middleware (see internal/middleware/rate_limiter_middleware.go) when a
// client exceeds its allotted request rate.
func NewTooManyRequestsError() *AppError {
	return &AppError{
		Code:    ErrCodeTooManyRequests,
		Message: "too many requests, please try again later",
		Status:  http.StatusTooManyRequests,
	}
}
