// Package errs defines the one error type the HTTP layer turns into a
// problem+json response. A service returns a Code and a Detail written for a
// person; the handler never invents user copy.
package errs

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is a stable machine-readable identifier. The client branches on it.
type Code string

const (
	CodeValidation       Code = "VALIDATION"
	CodeUnauthenticated  Code = "UNAUTHENTICATED"
	CodeForbidden        Code = "FORBIDDEN"
	CodeNotFound         Code = "NOT_FOUND"
	CodeConflict         Code = "CONFLICT"
	CodeLimitReached     Code = "LIMIT_REACHED"
	CodeAlreadyAwarded   Code = "ALREADY_AWARDED"
	CodeAlreadyChecked   Code = "ALREADY_CHECKED_IN"
	CodeNotCheckedIn     Code = "NOT_CHECKED_IN"
	CodeSessionClosed    Code = "SESSION_CLOSED"
	CodeQRExpired        Code = "QR_EXPIRED"
	CodeQRExhausted      Code = "QR_CYCLE_EXHAUSTED"
	CodeInvalidToken     Code = "INVALID_TOKEN"
	CodeNotEnrolled      Code = "NOT_ENROLLED"
	CodeTerminated       Code = "STUDENT_TERMINATED"
	CodeAccountExpired   Code = "ACCOUNT_EXPIRED"
	CodeInsufficient     Code = "INSUFFICIENT_POINTS"
	CodeIdemMismatch     Code = "IDEMPOTENCY_MISMATCH"
	CodeRateLimited      Code = "RATE_LIMITED"
	CodeInternal         Code = "INTERNAL"
	CodeUnavailable      Code = "SERVICE_UNAVAILABLE"
	CodeMethodNotAllowed Code = "METHOD_NOT_ALLOWED"
	// CodePasswordChangeRequired is the must-change restriction (SEC-004):
	// the session is valid but may only change the password until it does.
	CodePasswordChangeRequired Code = "PASSWORD_CHANGE_REQUIRED"
)

// Error carries everything a response needs, including the sentence the UI
// shows inline. Detail must be safe to display and specific about the failure.
type Error struct {
	Code    Code
	Status  int
	Title   string
	Detail  string
	Fields  map[string]string
	wrapped error
}

func (e *Error) Error() string {
	if e.wrapped != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Detail, e.wrapped)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Detail)
}

func (e *Error) Unwrap() error { return e.wrapped }

// Wrap attaches an internal cause. The cause is logged and never returned.
func (e *Error) Wrap(err error) *Error {
	clone := *e
	clone.wrapped = err
	return &clone
}

// WithField adds a per-field message, which the form maps to that input.
func (e *Error) WithField(field, msg string) *Error {
	clone := *e
	clone.Fields = map[string]string{field: msg}
	for k, v := range e.Fields {
		clone.Fields[k] = v
	}
	return &clone
}

func newError(code Code, status int, title, detail string) *Error {
	return &Error{Code: code, Status: status, Title: title, Detail: detail}
}

// Constructors. The Detail strings are the copy a teacher or student reads,
// so they name what failed and what to do next.

func Validation(detail string) *Error {
	return newError(CodeValidation, http.StatusUnprocessableEntity, "Check the form", detail)
}

func FieldValidation(field, detail string) *Error {
	e := Validation(detail)
	e.Fields = map[string]string{field: detail}
	return e
}

func Unauthenticated() *Error {
	return newError(CodeUnauthenticated, http.StatusUnauthorized, "Sign in required",
		"Your session ended. Sign in to continue.")
}

func BadCredentials() *Error {
	return newError(CodeUnauthenticated, http.StatusUnauthorized, "Sign in failed",
		"That email and password do not match.")
}

func Forbidden(detail string) *Error {
	if detail == "" {
		detail = "You do not have access to this."
	}
	return newError(CodeForbidden, http.StatusForbidden, "Not allowed", detail)
}

// PasswordChangeRequired refuses everything but the password change itself
// while an initial credential is still in place.
func PasswordChangeRequired() *Error {
	return newError(CodePasswordChangeRequired, http.StatusForbidden, "Change your password",
		"Change your password to continue.")
}

func NotFound(what string) *Error {
	return newError(CodeNotFound, http.StatusNotFound, "Not found",
		fmt.Sprintf("That %s no longer exists.", what))
}

func Conflict(detail string) *Error {
	return newError(CodeConflict, http.StatusConflict, "Conflict", detail)
}

// ServiceUnavailable is a configured-but-inert capability (e.g. legacy sync
// with no OLD_SITE_* credentials): the route exists, the feature is off.
func ServiceUnavailable(detail string) *Error {
	return newError(CodeUnavailable, http.StatusServiceUnavailable, "Not configured", detail)
}

// MethodNotAllowed is a 405 for a path that exists but not for this
// method. Wave 3 (server.go) wires the router refusal to it.
func MethodNotAllowed(detail string) *Error {
	if detail == "" {
		detail = "That method is not allowed here."
	}
	return newError(CodeMethodNotAllowed, http.StatusMethodNotAllowed, "Method not allowed", detail)
}

func LimitReached() *Error {
	return newError(CodeLimitReached, http.StatusConflict, "Limit reached",
		"Limit reached for this class.")
}

func AlreadyAwarded() *Error {
	return newError(CodeAlreadyAwarded, http.StatusConflict, "Already awarded",
		"This student already has these points.")
}

func AlreadyCheckedIn() *Error {
	return newError(CodeAlreadyChecked, http.StatusConflict, "Already checked in",
		"This student is already checked in.")
}

func SessionClosed() *Error {
	return newError(CodeSessionClosed, http.StatusConflict, "Class closed",
		"This class is closed. Reopen it to change anything.")
}

func QRExpired() *Error {
	return newError(CodeQRExpired, http.StatusGone, "Code expired",
		"This code has expired. Ask your teacher for a new one.")
}

func QRExhausted() *Error {
	return newError(CodeQRExhausted, http.StatusConflict, "Code cycle finished",
		"This code has finished its cycle.")
}

func InvalidToken() *Error {
	return newError(CodeInvalidToken, http.StatusBadRequest, "Invalid code",
		"That code is not valid.")
}

func NotEnrolled() *Error {
	return newError(CodeNotEnrolled, http.StatusForbidden, "Not enrolled",
		"You are not enrolled in this class.")
}

// NotCheckedIn refuses a manual award after a class closed to a student who
// never checked in: attendance is what the kept roster awards for.
func NotCheckedIn() *Error {
	return newError(CodeNotCheckedIn, http.StatusConflict, "Not checked in",
		"Only students who checked in can be awarded after this class is closed.")
}

// Terminated refuses a student whose account was closed. Saying "not enrolled"
// to a terminated student is a small lie, and the person reading it is the
// student.
func Terminated() *Error {
	return newError(CodeTerminated, http.StatusForbidden, "Account closed",
		"Your account is closed. Ask the office to reopen it.")
}

// AccountExpired refuses a record whose term has ended. The account still
// exists, so "closed" would be a different, wrong sentence.
func AccountExpired() *Error {
	return newError(CodeAccountExpired, http.StatusForbidden, "Account expired",
		"This student account has expired. Ask the office.")
}

func InsufficientPoints() *Error {
	return newError(CodeInsufficient, http.StatusConflict, "Not enough points",
		"You do not have enough points for this reward.")
}

func IdempotencyMismatch() *Error {
	return newError(CodeIdemMismatch, http.StatusConflict, "Request mismatch",
		"This request key was already used with different content.")
}

func RateLimited() *Error {
	return newError(CodeRateLimited, http.StatusTooManyRequests, "Too many attempts",
		"Too many attempts. Wait a moment and try again.")
}

// Internal wraps an unexpected cause. The cause is logged, never returned.
func Internal(err error) *Error {
	e := newError(CodeInternal, http.StatusInternalServerError, "Server error",
		"Something on our side failed. Try again.")
	e.wrapped = err
	return e
}

// As extracts an *Error from a chain, or wraps anything else as Internal.
func As(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
