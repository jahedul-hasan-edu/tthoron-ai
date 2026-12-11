// Package auth implements OTP sign-in, EdDSA access tokens, and rotating refresh tokens (01 §4.1).
//
// MVP scope: email and phone OTP (the SMS/email adapter logs the code in local/dev and returns it
// as dev_code so the web client can sign in without a gateway). Google Sign-In, step-up and
// Play Integrity are later backlog items.
package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/pkg/principal"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/mailer"
	"tthoron/backend/internal/platform/phone"
	"tthoron/backend/internal/platform/redisx"
)

const (
	accessTTL      = 15 * time.Minute
	refreshSliding = 30 * 24 * time.Hour
	refreshAbs     = 90 * 24 * time.Hour
	otpTTL         = 5 * time.Minute
	otpMaxAttempts = 5
)

// Bootstrapper creates the per-user resources on first sign-in (personal workspace, wallet).
type Bootstrapper interface {
	Bootstrap(ctx context.Context, userID uuid.UUID, displayName string) (workspaceID uuid.UUID, err error)
}

type Service struct {
	cfg  config.Config
	db   *db.DB
	rdb  redisx.Store
	ch   Channels
	boot Bootstrapper
	log  *slog.Logger
	pub  ed25519.PublicKey
}

// Channels are the configured OTP delivery adapters; nil means that channel is not configured.
// In local/dev every channel works without an adapter (the code comes back as dev_code).
type Channels struct {
	Mail     mailer.Mailer
	SMS      phone.Sender
	WhatsApp phone.Sender
}

func New(cfg config.Config, d *db.DB, r redisx.Store, ch Channels, boot Bootstrapper, log *slog.Logger) *Service {
	return &Service{cfg: cfg, db: d, rdb: r, ch: ch, boot: boot, log: log, pub: cfg.JWT.Priv.Public().(ed25519.PublicKey)}
}

// ── OTP ───────────────────────────────────────────────────────────────────

type SendReq struct {
	Channel     string `json:"channel"` // email | sms
	Destination string `json:"destination"`
}
type SendResp struct {
	ChallengeID string `json:"challenge_id"`
	ExpiresIn   int    `json:"expires_in"`
	DevCode     string `json:"dev_code,omitempty"` // local/dev only
}

var bdPhone = regexp.MustCompile(`^\+8801[3-9]\d{8}$`)

// Bootstrap creates a new user's personal workspace and wallet, for users created by an admin.
// Call it in the same transaction as the users insert.
func (s *Service) Bootstrap(ctx context.Context, userID uuid.UUID, name string) (uuid.UUID, error) {
	return s.boot.Bootstrap(ctx, userID, name)
}

// Normalize validates and canonicalises a sign-in contact: channel "email" (lower-cased address)
// or "sms" (Bangladeshi mobile in E.164). Admin user management uses it too.
func Normalize(channel, dest string) (string, error) { return normalize(channel, dest) }

func normalize(channel, dest string) (string, error) {
	dest = strings.TrimSpace(dest)
	switch channel {
	case "email":
		a, err := mail.ParseAddress(dest)
		if err != nil || len(a.Address) > 254 {
			return "", apperr.New(apperr.Validation, "enter a valid email address")
		}
		return strings.ToLower(a.Address), nil
	case "sms", "whatsapp":
		d := strings.ReplaceAll(strings.ReplaceAll(dest, " ", ""), "-", "")
		if strings.HasPrefix(d, "01") {
			d = "+88" + d
		}
		if !bdPhone.MatchString(d) { // +880 only at launch: toll-fraud guard
			return "", apperr.New(apperr.Validation, "enter a Bangladeshi mobile number (+8801…)")
		}
		return d, nil
	}
	return "", apperr.New(apperr.Validation, "channel must be email, sms or whatsapp")
}

func (s *Service) SendOTP(ctx context.Context, ip string, req SendReq) (SendResp, error) {
	dest, err := normalize(req.Channel, req.Destination)
	if err != nil {
		return SendResp{}, err
	}
	if !s.channelOn(req.Channel) {
		return SendResp{}, apperr.New(apperr.Validation, channelLabel(req.Channel)+" sign-in isn't available right now. "+s.tryOther(req.Channel),
			map[string]any{"alternatives": s.alternatives(req.Channel)})
	}
	for _, lim := range []struct {
		key string
		n   int
		w   time.Duration
	}{{"otp:dest:" + dest, 3, 10 * time.Minute}, {"otp:ip:" + ip, 20, time.Hour}} {
		ok, ttl, err := s.rdb.Allow(ctx, lim.key, lim.n, lim.w)
		if err != nil {
			return SendResp{}, apperr.Wrap(err, "rate limit")
		}
		if !ok {
			return SendResp{}, apperr.New(apperr.RateLimited, "Too many codes requested. Try again later.",
				map[string]any{"retry_after_s": int(ttl.Seconds())})
		}
	}
	if req.Channel != "email" && !s.cfg.IsLocal() {
		// Global daily cap on paid phone messages: bounds the bill if the per-number/IP limits are farmed.
		ok, _, err := s.rdb.Allow(ctx, "otp:phone:day", s.cfg.Phone.DailyLimit, 24*time.Hour)
		if err != nil {
			return SendResp{}, apperr.Wrap(err, "rate limit")
		}
		if !ok {
			s.log.Error("OTP_PHONE_DAILY_LIMIT reached: SMS/WhatsApp codes paused until the window resets", "limit", s.cfg.Phone.DailyLimit)
			return SendResp{}, apperr.New(apperr.ProviderDown, "Phone sign-in is busy right now. "+s.tryOther(req.Channel),
				map[string]any{"alternatives": s.alternatives(req.Channel)})
		}
	}
	code := sixDigits()
	cid := uuid.NewString()
	key := "otpc:" + cid
	if err := s.rdb.PutHash(ctx, key, map[string]string{"dest": dest, "channel": req.Channel, "mac": s.mac(cid, code), "attempts": "0"}, otpTTL); err != nil {
		return SendResp{}, apperr.Wrap(err, "store otp")
	}

	if err := s.deliver(ctx, req.Channel, dest, code, cid); err != nil {
		if !s.cfg.IsLocal() {
			_ = s.rdb.Del(context.WithoutCancel(ctx), key)
			return SendResp{}, s.deliveryError(req.Channel, cid, err)
		}
		// Local/dev: a real provider was configured but failed; keep going with dev delivery.
		s.log.Warn("otp delivery failed (local: falling back to dev_code)", "channel", req.Channel, "challenge_id", cid, "err", err)
	}

	resp := SendResp{ChallengeID: cid, ExpiresIn: int(otpTTL.Seconds())}
	if s.cfg.IsLocal() {
		// Dev delivery adapter: no SMS/email gateway in local. Logged without the destination.
		s.log.Info("otp issued (dev delivery)", "channel", req.Channel, "challenge_id", cid, "code", code)
		resp.DevCode = code
	}
	return resp, nil
}

func (s *Service) mac(cid, code string) string {
	m := hmac.New(sha256.New, s.cfg.OTPPepper)
	m.Write([]byte(cid + ":" + code))
	return hex.EncodeToString(m.Sum(nil))
}

func sixDigits() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", n.Int64())
}

type VerifyReq struct {
	ChallengeID string `json:"challenge_id"`
	Code        string `json:"code"`
	DeviceID    string `json:"device_id"`
	DisplayName string `json:"display_name,omitempty"`
}

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	IsNewUser    bool   `json:"is_new_user"`
}

// CheckOTP verifies and consumes a challenge, returning its channel and destination.
// Shared by user sign-in and admin sign-in (which never creates users).
func (s *Service) CheckOTP(ctx context.Context, challengeID, code string) (channel, dest string, err error) {
	key := "otpc:" + challengeID
	h, err := s.rdb.GetHash(ctx, key)
	if err != nil {
		return "", "", apperr.Wrap(err, "load otp")
	}
	if len(h) == 0 {
		return "", "", apperr.New(apperr.OTPInvalid, "Code expired. Request a new one.")
	}
	attempts, _ := s.rdb.IncrHash(ctx, key, "attempts")
	if attempts > otpMaxAttempts {
		s.rdb.Del(ctx, key)
		return "", "", apperr.New(apperr.OTPLocked, "Too many attempts. Request a new code.")
	}
	if subtle.ConstantTimeCompare([]byte(h["mac"]), []byte(s.mac(challengeID, strings.TrimSpace(code)))) != 1 {
		return "", "", apperr.New(apperr.OTPInvalid, "That code isn't right.",
			map[string]any{"attempts_left": otpMaxAttempts - attempts})
	}
	s.rdb.Del(ctx, key) // single use
	return h["channel"], h["dest"], nil
}

func (s *Service) VerifyOTP(ctx context.Context, ip, ua string, req VerifyReq) (Tokens, error) {
	channel, dest, err := s.CheckOTP(ctx, req.ChallengeID, req.Code)
	if err != nil {
		return Tokens{}, err
	}
	h := map[string]string{"channel": channel, "dest": dest}

	deviceID, err := uuid.Parse(req.DeviceID)
	if err != nil {
		deviceID = ids.New()
	}

	var userID, wsID uuid.UUID
	var risk string
	isNew := false
	col := "email"
	if h["channel"] == "sms" {
		col = "phone_e164"
	}
	err = s.db.WithTx(ctx, func(ctx context.Context) error {
		var u struct {
			ID       uuid.UUID
			RiskTier string
			Status   string
		}
		res := s.db.Conn(ctx).Raw(`SELECT id, risk_tier, status FROM app.users WHERE `+col+` = ? AND deleted_at IS NULL`, h["dest"]).Scan(&u)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			isNew = true
			u.ID, u.RiskTier, u.Status = ids.New(), "standard", "active"
			name := strings.TrimSpace(req.DisplayName)
			if name == "" {
				name = strings.SplitN(h["dest"], "@", 2)[0]
			}
			if len(name) > 60 {
				name = name[:60]
			}
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.users (id, display_name, `+col+`) VALUES (?, ?, ?)`, u.ID, name, h["dest"]).Error; err != nil {
				return err
			}
			if _, err := s.boot.Bootstrap(ctx, u.ID, name); err != nil {
				return err
			}
		}
		if u.Status == "suspended" {
			return apperr.New(apperr.Suspended, "This account is suspended.")
		}
		userID, risk = u.ID, u.RiskTier
		return s.db.Conn(ctx).Raw(`SELECT id FROM app.workspaces WHERE owner_id = ? AND kind = 'personal'`, userID).Row().Scan(&wsID)
	})
	if err != nil {
		return Tokens{}, err
	}
	t, err := s.issue(ctx, userID, wsID, deviceID, risk, ids.New(), ip, ua, time.Now().Add(refreshAbs))
	t.IsNewUser = isNew
	return t, err
}

// issue creates a session row (one per refresh token) and signs an access token.
func (s *Service) issue(ctx context.Context, userID, wsID, deviceID uuid.UUID, risk string, family uuid.UUID, ip, ua string, absExp time.Time) (Tokens, error) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	refresh := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(refresh))
	sid := ids.New()
	exp := time.Now().Add(refreshSliding)
	if exp.After(absExp) {
		exp = absExp
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if err := s.db.Conn(ctx).Exec(`INSERT INTO app.sessions (id, user_id, device_id, family_id, refresh_hash, user_agent, expires_at, absolute_expires_at, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, '')::inet)`, sid, userID, deviceID, family, hash[:], ua, exp, absExp, ip).Error; err != nil {
		return Tokens{}, err
	}
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": userID.String(), "sid": family.String(), "did": deviceID.String(), "wid": wsID.String(),
		"rt": risk, "typ": "access", "iat": now.Unix(), "exp": now.Add(accessTTL).Unix(),
		"aud": "tthoron-api", "iss": "tthoron", "jti": uuid.NewString(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = s.cfg.JWT.KID
	signed, err := tok.SignedString(s.cfg.JWT.Priv)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: signed, RefreshToken: refresh, ExpiresIn: int(accessTTL.Seconds())}, nil
}

// Refresh rotates the refresh token. Presenting an already-rotated token revokes the whole family.
func (s *Service) Refresh(ctx context.Context, ip, ua, refresh string) (Tokens, error) {
	hash := sha256.Sum256([]byte(refresh))
	var out Tokens
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		var row struct {
			ID, UserID, DeviceID, FamilyID uuid.UUID
			ExpiresAt, AbsoluteExpiresAt   time.Time
			RevokedAt                      *time.Time
			ReplacedBy                     *uuid.UUID
		}
		res := s.db.Conn(ctx).Raw(`SELECT id, user_id, device_id, family_id, expires_at, absolute_expires_at, revoked_at, replaced_by
			FROM app.sessions WHERE refresh_hash = ? FOR UPDATE`, hash[:]).Scan(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return apperr.New(apperr.AuthInvalid, "invalid refresh token")
		}
		if row.ReplacedBy != nil || row.RevokedAt != nil {
			// Reuse detected: revoke the family and deny outstanding access tokens.
			s.db.Conn(ctx).Exec(`UPDATE app.sessions SET revoked_at = now() WHERE family_id = ? AND revoked_at IS NULL`, row.FamilyID)
			_ = s.rdb.Deny(ctx, row.FamilyID.String(), accessTTL)
			s.log.Warn("refresh token reuse detected", "family_id", row.FamilyID)
			return apperr.New(apperr.AuthReuse, "session revoked")
		}
		if time.Now().After(row.ExpiresAt) {
			return apperr.New(apperr.AuthExpired, "session expired")
		}
		var u struct {
			RiskTier string
			Status   string
		}
		if err := s.db.Conn(ctx).Raw(`SELECT risk_tier, status FROM app.users WHERE id = ?`, row.UserID).Scan(&u).Error; err != nil {
			return err
		}
		if u.Status == "suspended" || u.Status == "deleted" {
			return apperr.New(apperr.AuthInvalid, "account unavailable")
		}
		var wsID uuid.UUID
		if err := s.db.Conn(ctx).Raw(`SELECT id FROM app.workspaces WHERE owner_id = ? AND kind = 'personal'`, row.UserID).Row().Scan(&wsID); err != nil {
			return err
		}
		t, err := s.issue(ctx, row.UserID, wsID, row.DeviceID, u.RiskTier, row.FamilyID, ip, ua, row.AbsoluteExpiresAt)
		if err != nil {
			return err
		}
		newHash := sha256.Sum256([]byte(t.RefreshToken))
		if err := s.db.Conn(ctx).Exec(`UPDATE app.sessions SET revoked_at = now(), replaced_by = (SELECT id FROM app.sessions WHERE refresh_hash = ?) WHERE id = ?`, newHash[:], row.ID).Error; err != nil {
			return err
		}
		out = t
		return nil
	})
	return out, err
}

func (s *Service) Logout(ctx context.Context, p principal.Principal) error {
	if err := s.db.Conn(ctx).Exec(`UPDATE app.sessions SET revoked_at = now() WHERE family_id = ? AND revoked_at IS NULL`, p.SessionID).Error; err != nil {
		return err
	}
	return s.rdb.Deny(ctx, p.SessionID.String(), accessTTL)
}

// Verify implements httpx.Verifier: local signature check plus the Redis session denylist.
func (s *Service) Verify(c *gin.Context, token string) (principal.Principal, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) { return s.pub, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithAudience("tthoron-api"), jwt.WithIssuer("tthoron"))
	if err != nil {
		if strings.Contains(err.Error(), "expired") {
			return principal.Principal{}, apperr.New(apperr.AuthExpired, "access token expired")
		}
		return principal.Principal{}, apperr.New(apperr.AuthInvalid, "invalid access token")
	}
	if claims["typ"] != "access" {
		return principal.Principal{}, apperr.New(apperr.AuthInvalid, "invalid access token")
	}
	parse := func(k string) uuid.UUID { id, _ := uuid.Parse(fmt.Sprint(claims[k])); return id }
	p := principal.Principal{UserID: parse("sub"), SessionID: parse("sid"), DeviceID: parse("did"), WorkspaceID: parse("wid"), RiskTier: fmt.Sprint(claims["rt"])}
	if denied, err := s.rdb.Denied(c.Request.Context(), p.SessionID.String()); err == nil && denied {
		return principal.Principal{}, apperr.New(apperr.AuthInvalid, "session revoked")
	}
	return p, nil
}
