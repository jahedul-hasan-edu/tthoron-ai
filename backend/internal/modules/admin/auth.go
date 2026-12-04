package admin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/auth"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/httpx"
)

// Admin sign-in (stand-in for OIDC until an IdP exists): email OTP → authenticator (TOTP, RFC 6238).
// The first sign-in enrols the authenticator. Sessions: 30 min idle, 8 h absolute.
const (
	sessionAbs  = 8 * time.Hour
	sessionIdle = 30 * time.Minute
	mfaTTL      = 5 * time.Minute
	mfaAttempts = 5
	totpStep    = 30
	adminAud    = "tthoron-admin"
)

type adminRow struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Roles       string // JSON array
	Status      string
	TotpEnc     []byte
	TotpPending []byte
}

func (s *Service) loadAdmin(ctx context.Context, where string, arg any) (adminRow, error) {
	return one[adminRow](ctx, s.db, `SELECT id, email::text AS email, display_name, to_jsonb(roles)::text AS roles, status, totp_enc, totp_pending
		FROM app.admin_users WHERE `+where, arg)
}

func parseRoles(js string) []string {
	js = strings.Trim(js, "[]")
	var out []string
	for _, r := range strings.Split(js, ",") {
		if r = strings.Trim(strings.TrimSpace(r), `"`); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func (s *Service) registerAuth(g *gin.RouterGroup) {
	g.POST("/auth/otp/send", httpx.Handle(func(c *gin.Context) (any, error) {
		req, err := bind[struct {
			Email string `json:"email"`
		}](c)
		if err != nil {
			return nil, err
		}
		ctx := c.Request.Context()
		if ok, ttl, _ := s.rdb.Allow(ctx, "adm:otp:ip:"+c.ClientIP(), 10, time.Hour); !ok {
			return nil, apperr.New(apperr.RateLimited, "Too many attempts. Try again later.", map[string]any{"retry_after_s": int(ttl.Seconds())})
		}
		email := strings.ToLower(strings.TrimSpace(req.Email))
		a, err := s.loadAdmin(ctx, "email = ? AND status = 'active'", email)
		if err != nil {
			// Unknown or disabled: same response shape, no code delivered (no enumeration).
			return gin.H{"challenge_id": uuid.NewString(), "expires_in": 300}, nil
		}
		resp, err := s.auth.SendOTP(ctx, c.ClientIP(), auth.SendReq{Channel: "email", Destination: a.Email})
		if err != nil {
			return nil, err
		}
		return resp, nil
	}))

	g.POST("/auth/otp/verify", httpx.Handle(func(c *gin.Context) (any, error) {
		req, err := bind[struct {
			ChallengeID string `json:"challenge_id"`
			Code        string `json:"code"`
		}](c)
		if err != nil {
			return nil, err
		}
		ctx := c.Request.Context()
		ch, dest, err := s.auth.CheckOTP(ctx, req.ChallengeID, req.Code)
		if err != nil {
			return nil, err
		}
		a, err := s.loadAdmin(ctx, "email = ? AND status = 'active'", dest)
		if err != nil || ch != "email" {
			return nil, apperr.New(apperr.OTPInvalid, "That code isn't right.")
		}
		mfa := randToken()
		out := gin.H{"mfa_token": mfa, "enrolled": a.TotpEnc != nil, "expires_in": int(mfaTTL.Seconds())}
		if a.TotpEnc == nil {
			secret := make([]byte, 20)
			_, _ = rand.Read(secret)
			enc, err := s.seal(secret)
			if err != nil {
				return nil, err
			}
			if err := s.db.Conn(ctx).Exec(`UPDATE app.admin_users SET totp_pending = ? WHERE id = ?`, enc, a.ID).Error; err != nil {
				return nil, err
			}
			b32 := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
			out["secret"] = b32
			out["otpauth_uri"] = fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30",
				url.PathEscape("Tthoron Admin:"+a.Email), b32, url.QueryEscape("Tthoron Admin"))
		}
		if err := s.rdb.PutHash(ctx, "admmfa:"+mfa, map[string]string{"admin_id": a.ID.String(), "attempts": "0"}, mfaTTL); err != nil {
			return nil, err
		}
		return out, nil
	}))

	g.POST("/auth/totp/verify", httpx.Handle(func(c *gin.Context) (any, error) {
		req, err := bind[struct {
			MFAToken string `json:"mfa_token"`
			Code     string `json:"code"`
		}](c)
		if err != nil {
			return nil, err
		}
		ctx := c.Request.Context()
		key := "admmfa:" + req.MFAToken
		h, err := s.rdb.GetHash(ctx, key)
		if err != nil || len(h) == 0 {
			return nil, apperr.New(apperr.AuthExpired, "Sign-in expired. Start again.")
		}
		if n, _ := s.rdb.IncrHash(ctx, key, "attempts"); n > mfaAttempts {
			_ = s.rdb.Del(ctx, key)
			return nil, apperr.New(apperr.OTPLocked, "Too many attempts. Start again.")
		}
		a, err := s.loadAdmin(ctx, "id = ? AND status = 'active'", h["admin_id"])
		if err != nil {
			return nil, apperr.New(apperr.AuthInvalid, "Sign-in failed")
		}
		enrolling := a.TotpEnc == nil
		sealed := a.TotpEnc
		if enrolling {
			sealed = a.TotpPending
		}
		secret, err := s.open(sealed)
		if err != nil {
			return nil, apperr.New(apperr.AuthInvalid, "Authenticator not set up. Start again.")
		}
		step, ok := totpCheck(secret, strings.TrimSpace(req.Code), time.Now())
		if !ok {
			return nil, apperr.New(apperr.OTPInvalid, "That authenticator code isn't right.")
		}
		// Replay guard: each (admin, time step) code is usable once.
		if fresh, _, _ := s.rdb.Allow(ctx, fmt.Sprintf("admtotp:%s:%d", a.ID, step), 1, 3*totpStep*time.Second); !fresh {
			return nil, apperr.New(apperr.OTPInvalid, "That code was already used. Wait for the next one.")
		}
		_ = s.rdb.Del(ctx, key)
		sid := ids.New()
		exp := time.Now().Add(sessionAbs)
		ua := c.Request.UserAgent()
		if len(ua) > 200 {
			ua = ua[:200]
		}
		err = s.db.WithTx(ctx, func(ctx context.Context) error {
			if enrolling {
				if err := s.db.Conn(ctx).Exec(`UPDATE app.admin_users SET totp_enc = totp_pending, totp_pending = NULL WHERE id = ?`, a.ID).Error; err != nil {
					return err
				}
			}
			if err := s.db.Conn(ctx).Exec(`UPDATE app.admin_users SET last_login_at = now() WHERE id = ?`, a.ID).Error; err != nil {
				return err
			}
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.admin_sessions (id, admin_user_id, expires_at, ip, user_agent) VALUES (?, ?, ?, NULLIF(?, '')::inet, ?)`,
				sid, a.ID, exp, c.ClientIP(), ua).Error; err != nil {
				return err
			}
			act := &Actor{ID: a.ID, SID: sid, Email: a.Email, Roles: parseRoles(a.Roles), IP: c.ClientIP()}
			action := "admin.login"
			if enrolling {
				action = "admin.totp_enrolled"
			}
			return s.audit(ctx, act, action, "admin", a.ID.String(), nil)
		})
		if err != nil {
			return nil, err
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
			"sub": a.ID.String(), "sid": sid.String(), "typ": "admin", "aud": adminAud, "iss": adminAud,
			"iat": time.Now().Unix(), "exp": exp.Unix(),
		})
		tok.Header["kid"] = "admin-1"
		signed, err := tok.SignedString(s.cfg.Admin.Priv)
		if err != nil {
			return nil, err
		}
		return gin.H{"access_token": signed, "expires_at": exp, "idle_timeout_s": int(sessionIdle.Seconds())}, nil
	}))
}

// verify checks the admin JWT and slides the session's idle window.
func (s *Service) verify(ctx context.Context, token, clientIP string) (*Actor, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return s.pub, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithAudience(adminAud), jwt.WithIssuer(adminAud))
	if err != nil || claims["typ"] != "admin" {
		return nil, apperr.New(apperr.AuthInvalid, "invalid admin token")
	}
	sid, _ := uuid.Parse(fmt.Sprint(claims["sid"]))
	var row struct {
		AdminUserID uuid.UUID
		IP          *string
	}
	res := s.db.Conn(ctx).Raw(`UPDATE app.admin_sessions SET last_seen_at = now()
		WHERE id = ? AND revoked_at IS NULL AND expires_at > now() AND last_seen_at > now() - make_interval(secs => ?)
		RETURNING admin_user_id, host(ip) AS ip`, sid, int(sessionIdle.Seconds())).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, apperr.New(apperr.AuthExpired, "Admin session ended. Sign in again.")
	}
	// IP pinning (SPEC §10): a token used from a different address is treated as stolen.
	if row.IP != nil && !sameIP(*row.IP, clientIP) {
		s.db.Conn(ctx).Exec(`UPDATE app.admin_sessions SET revoked_at = now() WHERE id = ?`, sid)
		s.log.Warn("admin session ip mismatch; revoked", "sid", sid, "admin", row.AdminUserID)
		return nil, apperr.New(apperr.AuthInvalid, "Session used from a new network. Sign in again.")
	}
	a, err := s.loadAdmin(ctx, "id = ? AND status = 'active'", row.AdminUserID)
	if err != nil {
		return nil, apperr.New(apperr.AuthInvalid, "admin disabled")
	}
	return &Actor{ID: a.ID, SID: sid, Email: a.Email, Roles: parseRoles(a.Roles)}, nil
}

func randToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ── TOTP (RFC 6238, SHA-1, 6 digits, 30 s, ±1 step) ──────────────────────

func hotp(secret []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

func totpCheck(secret []byte, code string, now time.Time) (int64, bool) {
	if _, err := strconv.Atoi(code); err != nil || len(code) != 6 {
		return 0, false
	}
	cur := now.Unix() / totpStep
	for _, d := range []int64{0, -1, 1} {
		if hmac.Equal([]byte(hotp(secret, uint64(cur+d))), []byte(code)) {
			return cur + d, true
		}
	}
	return 0, false
}

// ── TOTP secret at rest: AES-256-GCM with ADMIN_TOTP_KEY ───────────────

func (s *Service) gcm() (cipher.AEAD, error) {
	k := sha256.Sum256(s.cfg.Admin.TOTPKey) // normalises key length to 32
	b, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func (s *Service) seal(plain []byte) ([]byte, error) {
	g, err := s.gcm()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	_, _ = rand.Read(nonce)
	return g.Seal(nonce, nonce, plain, []byte("admin-totp")), nil
}

func (s *Service) open(sealed []byte) ([]byte, error) {
	g, err := s.gcm()
	if err != nil {
		return nil, err
	}
	if len(sealed) < g.NonceSize() {
		return nil, fmt.Errorf("sealed secret too short")
	}
	return g.Open(nil, sealed[:g.NonceSize()], sealed[g.NonceSize():], []byte("admin-totp"))
}

// sameIP compares addresses, treating all loopback addresses (127.0.0.1, ::1) as one.
func sameIP(a, b string) bool {
	x, err1 := netip.ParseAddr(a)
	y, err2 := netip.ParseAddr(b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	x, y = x.Unmap(), y.Unmap()
	return x == y || (x.IsLoopback() && y.IsLoopback())
}
