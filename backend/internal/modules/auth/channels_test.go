package auth

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/mailer"
	"tthoron/backend/internal/platform/phone"
)

func TestChannelsAndDeliveryErrors(t *testing.T) {
	cfg := config.Config{Env: "prod"}
	s := &Service{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		ch: Channels{Mail: mailer.Noop{}, SMS: phone.NewSMSNetBD("k", "", otpTTL)}}

	if got := strings.Join(s.EnabledChannels(), ","); got != "email,sms" {
		t.Fatalf("enabled = %s", got)
	}
	if s.channelOn("whatsapp") {
		t.Fatal("whatsapp on without config")
	}

	cases := []struct {
		err      error
		code     apperr.Code
		contains string
	}{
		{&phone.Error{Provider: "sms.net.bd", Code: 417, Msg: "Insufficient balance", Kind: phone.Account}, apperr.ProviderDown, "SMS sign-in is temporarily unavailable. Try email instead."},
		{&phone.Error{Provider: "sms.net.bd", Code: 416, Msg: "No valid number", Kind: phone.Recipient}, apperr.Validation, "couldn't send a code to this number by SMS. Try email instead."},
		{errors.New("timeout"), apperr.ProviderDown, "Try again in a moment, or try email instead."},
	}
	for _, c := range cases {
		var ae *apperr.Error
		if !errors.As(s.deliveryError("sms", "cid", c.err), &ae) {
			t.Fatal("not an apperr")
		}
		if ae.Code != c.code || !strings.Contains(ae.Msg, c.contains) {
			t.Fatalf("got %s %q, want %s ~%q", ae.Code, ae.Msg, c.code, c.contains)
		}
		if strings.Contains(ae.Msg, "balance") || strings.Contains(ae.Msg, "417") {
			t.Fatalf("provider detail leaked: %q", ae.Msg)
		}
		if alt := ae.Meta["alternatives"].([]string); len(alt) != 1 || alt[0] != "email" {
			t.Fatalf("alternatives = %v", alt)
		}
	}
}
