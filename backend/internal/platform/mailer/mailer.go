// Package mailer sends transactional email. Resend is the production adapter (HTTPS API, so it works
// on hosts that block outbound port 25); Noop is used in local/dev when no API key is set.
package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
	// IdempotencyKey makes retries of the same send safe (Resend keeps it for 24 h).
	IdempotencyKey string
}

type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Noop drops every message. Local/dev only: the OTP code is returned as dev_code instead.
type Noop struct{}

func (Noop) Send(context.Context, Message) error { return nil }

// Resend sends through https://resend.com/docs/api-reference/emails/send-email.
type Resend struct {
	key, from, base string
	hc              *http.Client
}

func NewResend(apiKey, from string) *Resend {
	return &Resend{key: apiKey, from: from, base: "https://api.resend.com", hc: &http.Client{Timeout: 10 * time.Second}}
}

func (r *Resend) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(map[string]any{
		"from":    r.from,
		"to":      []string{m.To},
		"subject": m.Subject,
		"text":    m.Text,
		"html":    m.HTML,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.base+"/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "tthoron-backend")
	if m.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", m.IdempotencyKey)
	}
	resp, err := r.hc.Do(req)
	if err != nil {
		return fmt.Errorf("resend: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		// The error body names the problem (unverified domain, bad key, quota); it never echoes the message.
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend: status %d: %s", resp.StatusCode, bytes.TrimSpace(b))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}
