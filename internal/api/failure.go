package api

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Code is a stable category a client can translate. Everything specific to one
// request belongs in the message, the arguments or the details, so the set of
// translations stays small and does not follow the wording of diagnostics.
type Code string

const (
	PreconditionRequired Code = "PRECONDITION_REQUIRED"
	PreconditionFailed   Code = "PRECONDITION_FAILED"
	// InvalidArgument covers invalid fields and a cursor that does not belong
	// to the query it was sent with.
	InvalidArgument Code = "INVALID_ARGUMENT"

	// NotFound means the requested resource does not exist.
	NotFound Code = "NOT_FOUND"

	// MethodNotAllowed separates an unsupported method on a route that exists
	// from a route that does not.
	MethodNotAllowed Code = "METHOD_NOT_ALLOWED"

	// Forbidden covers a missing, invalid or expired credential and a request
	// from another origin. It names no permission: authorization never got that
	// far, and saying which permission was wanted would describe the API to
	// somebody who has not authenticated.
	Forbidden Code = "FORBIDDEN"

	// InsufficientPermission means the caller authenticated and does not hold
	// the permission the route declares, which is named in the arguments.
	InsufficientPermission Code = "INSUFFICIENT_PERMISSION"

	// Conflict means the current state prevents the operation: a stale version,
	// a state change the process refuses, a resource that already exists.
	Conflict Code = "CONFLICT"

	// RateLimited asks the caller to retry after the delay in the details.
	RateLimited Code = "RATE_LIMITED"

	// Internal reports a server failure. The diagnosis is in the server's logs;
	// the response carries nothing about the inside of the board.
	Internal Code = "INTERNAL"
)

// String returns the code as it is written on the wire.
func (c Code) String() string { return string(c) }

// status maps a category to its HTTP status.
func (c Code) status() int {
	switch c {
	case PreconditionRequired:
		return http.StatusPreconditionRequired
	case PreconditionFailed:
		return http.StatusPreconditionFailed
	case InvalidArgument:
		return http.StatusBadRequest
	case NotFound:
		return http.StatusNotFound
	case MethodNotAllowed:
		return http.StatusMethodNotAllowed
	case Forbidden, InsufficientPermission:
		return http.StatusForbidden
	case Conflict:
		return http.StatusConflict
	case RateLimited:
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}

// Args supplies values a client's own message can be built from, such as the
// permission a refusal names.
type Args map[string]string

// Detail kinds. The kind selects which of the detail's fields are filled in.
const (
	// OfFieldViolation points at one invalid request field.
	OfFieldViolation = "field_violations"

	// OfRetryInfo carries how long to wait before retrying.
	OfRetryInfo = "retry_info"
)

// A Detail is one piece of structured context. Only the fields belonging to its
// type are set.
type Detail struct {
	Type string `json:"type" doc:"What this detail is: field_violations or retry_info."`
	// Field is the request field a field_violations detail is about, written
	// as the request writes it, such as "states[2].key".
	Field string `json:"field,omitempty" doc:"The invalid request field."`
	// Description explains the invalid field in English.
	Description string `json:"description,omitempty" doc:"What the field requires and what arrived."`
	// RetryAfterSeconds is how long to wait, for a retry_info detail.
	RetryAfterSeconds int `json:"retryAfterSeconds,omitempty" doc:"How many seconds to wait before retrying."`
}

// A Failure is the one error body this API answers with, for domain,
// validation and routing failures alike.
type Failure struct {
	// status travels in the response rather than the body, so there is no
	// second, disagreeing copy of it.
	status int

	Code    Code     `json:"code" doc:"Stable error category a client can translate."`
	Message string   `json:"message" doc:"English diagnostic for a client that has no translation for this code."`
	Args    Args     `json:"args,omitempty" doc:"Values a translated message can be built from."`
	Details []Detail `json:"details,omitempty" doc:"Invalid fields, or how long to wait before retrying."`
}

// Error returns the diagnostic.
func (f *Failure) Error() string { return f.Message }

// GetStatus reports the response status. A failure built without one answers
// 500 rather than handing the framework a status of zero.
func (f *Failure) GetStatus() int {
	if f.status == 0 {
		return http.StatusInternalServerError
	}
	return f.status
}

// Option adds structured context to an API error.
type Option func(*Failure)

// WithArgs supplies values for a client's own message.
func WithArgs(args Args) Option {
	return func(f *Failure) {
		if len(args) > 0 {
			f.Args = args
		}
	}
}

// WithField points at one invalid request field.
func WithField(field, description string) Option {
	return func(f *Failure) {
		f.Details = append(f.Details, Detail{Type: OfFieldViolation, Field: field, Description: description})
	}
}

// WithRetryAfter says how long to wait.
func WithRetryAfter(seconds int) Option {
	return func(f *Failure) {
		f.Details = append(f.Details, Detail{Type: OfRetryInfo, RetryAfterSeconds: seconds})
	}
}

// NewError builds a failure from its category and an English diagnostic.
func NewError(code Code, message string, with ...Option) *Failure {
	failure := &Failure{status: code.status(), Code: code, Message: message}
	for _, option := range with {
		option(failure)
	}
	return failure
}

// NewErrorf builds a failure with a formatted diagnostic.
func NewErrorf(code Code, format string, a ...any) *Failure {
	return NewError(code, fmt.Sprintf(format, a...))
}

// failureOf keeps a status the framework or the router chose and derives the
// category from it, so a 405 stays a 405 and still carries a category.
func failureOf(status int, message string) *Failure {
	return &Failure{status: status, Code: codeForStatus(status), Message: message}
}

// codeForStatus derives a category from a status. A 403 alone cannot mean
// INSUFFICIENT_PERMISSION: that code requires an actual refusal naming what was
// missing.
func codeForStatus(status int) Code {
	switch {
	case status == http.StatusNotFound:
		return NotFound
	case status == http.StatusMethodNotAllowed:
		return MethodNotAllowed
	case status == http.StatusConflict:
		return Conflict
	case status == http.StatusTooManyRequests:
		return RateLimited
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return Forbidden
	case status >= 400 && status < 500:
		return InvalidArgument
	}
	return Internal
}

// maxMessageBytes bounds how much of an untrusted value a diagnostic repeats.
const maxMessageBytes = 64

// truncateDiagnostic shortens a value for a diagnostic without splitting a UTF-8
// character.
func truncateDiagnostic(value string) string {
	if len(value) <= maxMessageBytes {
		return value
	}
	end := maxMessageBytes
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + "…"
}

// oneLine keeps a multi-line diagnostic to one line; the individual faults stay
// in the details for a client that shows them beside their fields.
func oneLine(message string) string { return strings.ReplaceAll(message, "\n", "; ") }
