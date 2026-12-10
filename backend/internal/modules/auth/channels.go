package auth

import (
	"context"
	"strings"
	"time"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/mailer"
	"tthoron/backend/internal/platform/phone"
)

var channelOrder = []string{"email", "sms", "whatsapp"}

// channelOn reports whether a channel can deliver codes. Local/dev delivers every channel via dev_code.
func (s *Service) channelOn(ch string) bool {
	if s.cfg.IsLocal() {
		return true
	}
	switch ch {
	case "email":
		return s.ch.Mail != nil
	case "sms":
		return s.ch.SMS != nil
	case "whatsapp":
		return s.ch.WhatsApp != nil
	}
	return false
}

// EnabledChannels is what the sign-in screen should offer (GET /v1/auth/otp/channels).
func (s *Service) EnabledChannels() []string {
	out := []string{}
	for _, c := range channelOrder {
		if s.channelOn(c) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) alternatives(except string) []string {
	out := []string{}
	for _, c := range s.EnabledChannels() {
		if c != except {
			out = append(out, c)
		}
	}
	return out
}

func channelLabel(ch string) string {
	switch ch {
	case "sms":
		return "SMS"
	case "whatsapp":
		return "WhatsApp"
	}
	return "Email"
}

// tryOther suggests the other working channels, e.g. "Try WhatsApp or email instead."
func (s *Service) tryOther(except string) string {
	alt := s.alternatives(except)
	if len(alt) == 0 {
		return "Please try again later."
	}
	names := make([]string, len(alt))
	for i, c := range alt {
		names[i] = channelLabel(c)
		if c == "email" {
			names[i] = "email"
		}
	}
	return "Try " + strings.Join(names, " or ") + " instead."
}

func (s *Service) deliver(ctx context.Context, ch, dest, code, cid string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	switch ch {
	case "email":
		if s.ch.Mail != nil {
			return s.ch.Mail.Send(ctx, mailer.OTPMessage(dest, code, otpTTL, cid))
		}
	case "sms":
		if s.ch.SMS != nil {
			return s.ch.SMS.SendOTP(ctx, dest, code)
		}
	case "whatsapp":
		if s.ch.WhatsApp != nil {
			return s.ch.WhatsApp.SendOTP(ctx, dest, code)
		}
	}
	return nil // local/dev without an adapter: dev_code delivery
}

// deliveryError logs the provider failure for the operator and returns a user-facing error that
// names the other channels to try. Provider messages never reach the client.
func (s *Service) deliveryError(ch, cid string, err error) error {
	meta := map[string]any{"alternatives": s.alternatives(ch)}
	label := channelLabel(ch)
	if ch == "email" {
		s.log.Error("otp email failed", "challenge_id", cid, "err", err)
		return apperr.New(apperr.ProviderDown, "We couldn't send the email. Try again in a moment, or "+lowerFirst(s.tryOther(ch)), meta)
	}
	switch phone.KindOf(err) {
	case phone.Recipient:
		s.log.Warn("otp not deliverable to this number", "channel", ch, "challenge_id", cid, "err", err)
		msg := "We couldn't send a code to this number by " + label + ". "
		if ch == "whatsapp" {
			msg = "This number doesn't seem to use WhatsApp. "
		}
		return apperr.New(apperr.Validation, msg+s.tryOther(ch), meta)
	case phone.Account:
		// Our side: balance, key, sender ID, template. Needs the operator; the user can only switch channel.
		s.log.Error("otp provider account problem: fix config or recharge", "channel", ch, "challenge_id", cid, "err", err)
		return apperr.New(apperr.ProviderDown, label+" sign-in is temporarily unavailable. "+s.tryOther(ch), meta)
	default:
		s.log.Error("otp send failed", "channel", ch, "challenge_id", cid, "err", err)
		return apperr.New(apperr.ProviderDown, "We couldn't send the code by "+label+". Try again in a moment, or "+lowerFirst(s.tryOther(ch)), meta)
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}
