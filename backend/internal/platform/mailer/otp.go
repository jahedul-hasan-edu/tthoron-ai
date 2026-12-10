package mailer

import (
	"fmt"
	"html"
	"time"
)

// OTPMessage builds the sign-in code email. The code is in the subject so it shows in notifications.
func OTPMessage(to, code string, ttl time.Duration, challengeID string) Message {
	mins := int(ttl.Minutes())
	text := fmt.Sprintf("Your Tthoron AI sign-in code is %s\n\n"+
		"It expires in %d minutes. If you didn't request it, you can ignore this email; "+
		"nobody can sign in without the code.\n\nNever share this code with anyone. Tthoron AI will never ask you for it.\n", code, mins)
	c := html.EscapeString(code)
	body := fmt.Sprintf(`<!doctype html>
<html><body style="margin:0;padding:24px;background:#f6f6f4;font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#1a1a1a">
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0"><tr><td align="center">
<table role="presentation" width="440" cellpadding="0" cellspacing="0" style="max-width:440px;background:#ffffff;border-radius:12px;padding:32px">
<tr><td style="font-size:15px;line-height:1.5">
<p style="margin:0 0 16px">Your Tthoron AI sign-in code:</p>
<p style="margin:0 0 16px;font-size:32px;font-weight:600;letter-spacing:6px;font-family:ui-monospace,Menlo,Consolas,monospace">%s</p>
<p style="margin:0 0 16px;color:#555">It expires in %d minutes. If you didn't request it, you can ignore this email; nobody can sign in without the code.</p>
<p style="margin:0;color:#888;font-size:13px">Never share this code with anyone. Tthoron AI will never ask you for it.</p>
</td></tr></table></td></tr></table>
</body></html>`, c, mins)
	return Message{
		To:             to,
		Subject:        fmt.Sprintf("%s is your Tthoron AI sign-in code", code),
		Text:           text,
		HTML:           body,
		IdempotencyKey: "otp-" + challengeID,
	}
}
