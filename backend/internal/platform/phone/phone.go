// Package phone delivers OTP codes to phone numbers: SMS through sms.net.bd (Alpha SMS) and
// WhatsApp through the Meta WhatsApp Cloud API (authentication template).
package phone

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// Sender delivers a sign-in code to an E.164 number (+8801…).
type Sender interface {
	SendOTP(ctx context.Context, to, code string) error
}

// Error is a provider rejection. Permanent errors (bad number, blocked content) will not succeed on
// retry; Account errors (balance, expired key) need the operator, not the user.
type Error struct {
	Provider string
	Code     int
	Msg      string
	Kind     Kind
}

type Kind int

const (
	Temporary Kind = iota // network, provider outage: the user may retry
	Recipient             // this number can't receive it: suggest another channel
	Account               // our account/config is broken: alert the operator
)

func (e *Error) Error() string { return fmt.Sprintf("%s: error %d: %s", e.Provider, e.Code, e.Msg) }

// KindOf classifies any send error; unknown errors count as Temporary.
func KindOf(err error) Kind {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Kind
	}
	return Temporary
}

// scrub drops the request URL from transport errors: sms.net.bd takes the API key in the query string.
func scrub(provider string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &Error{Provider: provider, Code: 0, Msg: err.Error(), Kind: Temporary}
}

// digits turns +8801XXXXXXXXX into 8801XXXXXXXXX, the format both providers take.
func digits(e164 string) string {
	if len(e164) > 0 && e164[0] == '+' {
		return e164[1:]
	}
	return e164
}
