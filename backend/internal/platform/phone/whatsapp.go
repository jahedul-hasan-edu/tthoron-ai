package phone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// WhatsApp sends an approved "authentication" template through the WhatsApp Cloud API:
// POST https://graph.facebook.com/{version}/{phone-number-id}/messages.
// The template must have one body parameter (the code) and a copy-code button, which is how Meta
// builds authentication templates.
type WhatsApp struct {
	token, phoneID, template, lang, base string
	hc                                   *http.Client
}

func NewWhatsApp(token, phoneNumberID, template, lang string) *WhatsApp {
	if lang == "" {
		lang = "en_US"
	}
	return &WhatsApp{token: token, phoneID: phoneNumberID, template: template, lang: lang,
		base: "https://graph.facebook.com/v21.0", hc: &http.Client{Timeout: 10 * time.Second}}
}

func (w *WhatsApp) SendOTP(ctx context.Context, to, code string) error {
	body, _ := json.Marshal(map[string]any{
		"messaging_product": "whatsapp",
		"to":                digits(to),
		"type":              "template",
		"template": map[string]any{
			"name":     w.template,
			"language": map[string]string{"code": w.lang},
			"components": []any{
				map[string]any{"type": "body", "parameters": []any{map[string]string{"type": "text", "text": code}}},
				map[string]any{"type": "button", "sub_type": "url", "index": "0",
					"parameters": []any{map[string]string{"type": "text", "text": code}}},
			},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.base+"/"+w.phoneID+"/messages", bytes.NewReader(body))
	if err != nil {
		return scrub("whatsapp", err)
	}
	req.Header.Set("Authorization", "Bearer "+w.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.hc.Do(req)
	if err != nil {
		return scrub("whatsapp", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 == 2 {
		return nil
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	if e.Error.Message == "" {
		e.Error.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return &Error{Provider: "whatsapp", Code: e.Error.Code, Msg: e.Error.Message, Kind: waKind(resp.StatusCode, e.Error.Code)}
}

// waKind maps Cloud API errors (developers.facebook.com/docs/whatsapp/cloud-api/support/error-codes).
func waKind(status, code int) Kind {
	switch code {
	case 131026, 131021, 131030: // not a WhatsApp user / can't message this number / not in allowed list
		return Recipient
	case 0, 190, 3, 10, 200, 100, 132000, 132001, 131042, 131031: // token, permission, params, template, payment, account locked
		if status >= 500 {
			return Temporary
		}
		return Account
	}
	if status >= 500 || status == 429 {
		return Temporary
	}
	return Account
}
