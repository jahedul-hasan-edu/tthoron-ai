// Package apperr defines the stable error codes of 01 §6.4.
package apperr

import (
	"errors"
	"net/http"
)

type Code string

const (
	Validation         Code = "validation.failed"
	AuthInvalid        Code = "auth.invalid"
	AuthExpired        Code = "auth.expired"
	AuthReuse          Code = "auth.reuse_detected"
	OTPInvalid         Code = "auth.otp_invalid"
	OTPLocked          Code = "auth.otp_locked"
	PlanModelNotAllow  Code = "plan.model_not_allowed"
	PlanLimit          Code = "plan.limit_exceeded"
	PlanFeature        Code = "plan.feature_not_included"
	CreditsInsufficent Code = "credits.insufficient"
	PaymentFailed      Code = "payment.failed"
	NotFound           Code = "not_found"
	Conflict           Code = "conflict"
	IdemConflict       Code = "conflict.idempotency"
	RateLimited        Code = "rate_limited"
	Overloaded         Code = "overloaded"
	ProviderDown       Code = "provider.unavailable"
	AmountBelowMin     Code = "validation.amount_below_minimum"
	Suspended          Code = "account.suspended"
	Forbidden          Code = "forbidden"
	ConflictState      Code = "conflict.state"
	Internal           Code = "internal"
)

var status = map[Code]int{
	Validation: 400, AmountBelowMin: 400, OTPInvalid: 400,
	AuthInvalid: 401, AuthExpired: 401, AuthReuse: 401,
	CreditsInsufficent: 402, PaymentFailed: 402,
	PlanModelNotAllow: 403, PlanLimit: 403, PlanFeature: 403,
	Suspended: 403, Forbidden: 403,
	NotFound: 404, Conflict: 409, ConflictState: 409, IdemConflict: 409,
	OTPLocked: 429, RateLimited: 429,
	ProviderDown: 502, Overloaded: 503, Internal: 500,
}

type Error struct {
	Code Code
	Msg  string
	Meta map[string]any
	Err  error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return string(e.Code) + ": " + e.Msg + ": " + e.Err.Error()
	}
	return string(e.Code) + ": " + e.Msg
}
func (e *Error) Unwrap() error { return e.Err }
func (e *Error) HTTPStatus() int {
	if s, ok := status[e.Code]; ok {
		return s
	}
	return 500
}

func New(code Code, msg string, meta ...map[string]any) *Error {
	e := &Error{Code: code, Msg: msg}
	if len(meta) > 0 {
		e.Meta = meta[0]
	}
	return e
}

func Wrap(err error, msg string) *Error { return &Error{Code: Internal, Msg: msg, Err: err} }

func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Status maps any error to its HTTP status.
func Status(err error) int {
	if e, ok := As(err); ok {
		return e.HTTPStatus()
	}
	return http.StatusInternalServerError
}
