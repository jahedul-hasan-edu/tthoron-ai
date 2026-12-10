package phone

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// SMSNetBD sends through https://api.sms.net.bd (Alpha SMS). The API takes the key as a query
// parameter, so request URLs are never logged or returned in errors.
type SMSNetBD struct {
	key, senderID, base string
	ttl                 time.Duration
	hc                  *http.Client
}

// NewSMSNetBD: senderID is optional (an approved masking ID); empty sends non-masking.
func NewSMSNetBD(apiKey, senderID string, otpTTL time.Duration) *SMSNetBD {
	return &SMSNetBD{key: apiKey, senderID: senderID, base: "https://api.sms.net.bd", ttl: otpTTL,
		hc: &http.Client{Timeout: 10 * time.Second}}
}

type smsResp struct {
	Error int             `json:"error"`
	Msg   string          `json:"msg"`
	Data  json.RawMessage `json:"data"`
}

func (s *SMSNetBD) SendOTP(ctx context.Context, to, code string) error {
	msg := fmt.Sprintf("Your Tthoron AI code is %s. It expires in %d minutes. Never share it with anyone.", code, int(s.ttl.Minutes()))
	q := url.Values{"api_key": {s.key}, "msg": {msg}, "to": {digits(to)}}
	if s.senderID != "" {
		q.Set("sender_id", s.senderID)
	}
	var r smsResp
	if err := s.get(ctx, "/sendsms", q, &r); err != nil {
		return err
	}
	return s.check(r)
}

// Balance returns the account balance in BDT, for a startup check and low-balance warnings.
func (s *SMSNetBD) Balance(ctx context.Context) (float64, error) {
	var r smsResp
	if err := s.get(ctx, "/user/balance/", url.Values{"api_key": {s.key}}, &r); err != nil {
		return 0, err
	}
	if err := s.check(r); err != nil {
		return 0, err
	}
	var d struct {
		Balance json.RawMessage `json:"balance"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return 0, &Error{Provider: "sms.net.bd", Msg: "unexpected balance response", Kind: Temporary}
	}
	str := string(d.Balance)
	if uq, err := strconv.Unquote(str); err == nil {
		str = uq
	}
	return strconv.ParseFloat(str, 64)
}

func (s *SMSNetBD) get(ctx context.Context, path string, q url.Values, out *smsResp) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return scrub("sms.net.bd", err)
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return scrub("sms.net.bd", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err := json.Unmarshal(b, out); err != nil {
		return &Error{Provider: "sms.net.bd", Code: resp.StatusCode, Msg: fmt.Sprintf("HTTP %d, unreadable response", resp.StatusCode), Kind: Temporary}
	}
	return nil
}

func (s *SMSNetBD) check(r smsResp) error {
	if r.Error == 0 {
		return nil
	}
	return &Error{Provider: "sms.net.bd", Code: r.Error, Msg: r.Msg, Kind: smsKind(r.Error)}
}

// smsKind maps the documented sms.net.bd error codes.
func smsKind(code int) Kind {
	switch code {
	case 416, 420: // no valid number, content blocked
		return Recipient
	case 403, 405, 410, 411, 413, 417, 421: // permissions, auth, expired, sender ID, balance, unrecharged account
		return Account
	default: // 400, 404, 409, 412, 414, 415 and unknown: treat as transient on our side
		return Temporary
	}
}
