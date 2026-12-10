// Package config loads typed configuration from the environment (and backend/.env in local dev).
package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// PoolerMode says what sits between the API and Postgres (01 §8.9, platform/db SPEC §3).
type PoolerMode string

const (
	PoolerNone        PoolerMode = "none"        // direct connection (any cloud Postgres, Supabase :5432 direct)
	PoolerSession     PoolerMode = "session"     // PgBouncer/Supavisor session mode (Supabase pooler :5432)
	PoolerTransaction PoolerMode = "transaction" // PgBouncer/Supavisor transaction mode (Supabase pooler :6543)
)

type Config struct {
	Env        string
	HTTPAddr   string
	PublicURL  string   // externally reachable base URL of this API (used for checkout links)
	WebOrigins []string // CORS allowlist for the React web client
	WebURL     string   // where the fake checkout returns the user

	DB struct {
		DSN         string
		MigratorDSN string
		Pooler      PoolerMode
		MaxConns    int32
	}
	RedisURL string
	// StateStore picks the ephemeral-state backend when REDIS_URL is empty: "postgres" (default) or "memory" (local/dev only).
	StateStore string

	JWT struct {
		KID  string
		Priv ed25519.PrivateKey
	}
	OTPPepper []byte

	TrustedProxies []string // TRUSTED_PROXIES: only these may set X-Forwarded-For; empty = use the peer address
	Admin          struct {
		Addr           string             // separate listener (admin SPEC §6)
		Priv           ed25519.PrivateKey // separate key ring from user tokens
		TOTPKey        []byte             // AES-256 key for TOTP secrets at rest
		AllowedCIDRs   []netip.Prefix
		ConsoleOrigins []string // CORS for the admin listener; ADMIN_CONSOLE_ORIGIN, default WEB_ORIGINS
		DualCreditsMC  int64
		DualDailyMC    int64
		DualRefundPsh  int64
	}

	// Mail sends OTP codes by email (Resend). Required outside local/dev.
	Mail struct {
		ResendKey string
		From      string
	}
	// Phone delivers OTP codes by SMS (sms.net.bd) and WhatsApp (Cloud API). Each channel is on only when configured.
	Phone struct {
		SMSNetBDKey string
		SMSSenderID string
		WAToken     string
		WAPhoneID   string
		WATemplate  string
		WALang      string
		DailyLimit  int
	}
	Providers struct {
		OpenRouterKey  string
		OpenRouterBase string
		HFToken        string
		HFBase         string
	}
}

func (c Config) IsLocal() bool { return c.Env == "local" || c.Env == "dev" }

// Load reads .env (if present; never in prod), then the process environment.
func Load() (Config, error) {
	_ = godotenv.Load()
	var c Config
	c.Env = get("APP_ENV", "local")
	c.HTTPAddr = get("HTTP_ADDR", ":1000")
	c.PublicURL = strings.TrimRight(get("PUBLIC_URL", "http://localhost:1000"), "/")
	c.WebOrigins = split(get("WEB_ORIGINS", "http://localhost:1001"))
	c.WebURL = strings.TrimRight(get("WEB_URL", "http://localhost:1001"), "/")

	c.DB.DSN = os.Getenv("DB_DSN")
	c.DB.MigratorDSN = get("DB_MIGRATOR_DSN", c.DB.DSN)
	c.DB.MaxConns = int32(getInt("DB_MAX_CONNS", 6))
	mode, err := poolerMode(os.Getenv("DB_POOLER_MODE"), c.DB.DSN)
	if err != nil {
		return c, err
	}
	c.DB.Pooler = mode
	c.RedisURL = os.Getenv("REDIS_URL")
	c.StateStore = get("STATE_STORE", "postgres")

	c.JWT.KID = get("JWT_ACTIVE_KID", "k1")
	if seed := os.Getenv("JWT_ED25519_SEED"); seed != "" {
		b, err := base64.StdEncoding.DecodeString(seed)
		if err != nil || len(b) != ed25519.SeedSize {
			return c, errors.New("JWT_ED25519_SEED must be base64 of 32 bytes")
		}
		c.JWT.Priv = ed25519.NewKeyFromSeed(b)
	}
	c.OTPPepper = []byte(os.Getenv("OTP_PEPPER"))

	c.Admin.Addr = get("ADMIN_ADDR", ":9090")
	if seed := os.Getenv("ADMIN_JWT_ED25519_SEED"); seed != "" {
		b, err := base64.StdEncoding.DecodeString(seed)
		if err != nil || len(b) != ed25519.SeedSize {
			return c, errors.New("ADMIN_JWT_ED25519_SEED must be base64 of 32 bytes")
		}
		c.Admin.Priv = ed25519.NewKeyFromSeed(b)
	}
	if k := os.Getenv("ADMIN_TOTP_KEY"); k != "" {
		b, err := base64.StdEncoding.DecodeString(k)
		if err != nil || len(b) != 32 {
			return c, errors.New("ADMIN_TOTP_KEY must be base64 of 32 bytes")
		}
		c.Admin.TOTPKey = b
	}
	for _, s := range split(os.Getenv("ADMIN_ALLOWED_CIDRS")) {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return c, fmt.Errorf("ADMIN_ALLOWED_CIDRS: %w", err)
		}
		c.Admin.AllowedCIDRs = append(c.Admin.AllowedCIDRs, p)
	}
	for _, tp := range split(os.Getenv("TRUSTED_PROXIES")) {
		if _, err := netip.ParsePrefix(tp); err != nil {
			if _, err := netip.ParseAddr(tp); err != nil {
				return c, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP or CIDR", tp)
			}
		}
		c.TrustedProxies = append(c.TrustedProxies, tp)
	}
	c.Admin.ConsoleOrigins = split(os.Getenv("ADMIN_CONSOLE_ORIGIN"))
	if len(c.Admin.ConsoleOrigins) == 0 {
		c.Admin.ConsoleOrigins = c.WebOrigins
	}
	c.Admin.DualCreditsMC = int64(getInt("ADMIN_DUAL_CREDITS_MC", 1_000_000))
	c.Admin.DualDailyMC = int64(getInt("ADMIN_DUAL_DAILY_CREDITS_MC", 5_000_000))
	c.Admin.DualRefundPsh = int64(getInt("ADMIN_DUAL_REFUND_POISHA", 100_000))

	c.Mail.ResendKey = os.Getenv("RESEND_API_KEY")
	c.Mail.From = os.Getenv("MAIL_FROM")
	c.Phone.SMSNetBDKey = os.Getenv("SMSNETBD_API_KEY")
	c.Phone.SMSSenderID = os.Getenv("SMSNETBD_SENDER_ID")
	c.Phone.WAToken = os.Getenv("WHATSAPP_TOKEN")
	c.Phone.WAPhoneID = os.Getenv("WHATSAPP_PHONE_NUMBER_ID")
	c.Phone.WATemplate = os.Getenv("WHATSAPP_OTP_TEMPLATE")
	c.Phone.WALang = get("WHATSAPP_OTP_LANG", "en_US")
	c.Phone.DailyLimit = getInt("OTP_PHONE_DAILY_LIMIT", 1000)
	c.Providers.OpenRouterKey = os.Getenv("OPENROUTER_API_KEY")
	c.Providers.OpenRouterBase = get("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1")
	c.Providers.HFToken = os.Getenv("HF_TOKEN")
	c.Providers.HFBase = get("HF_BASE_URL", "https://router.huggingface.co/v1")
	return c, c.validate()
}

func (c Config) validate() error {
	var errs []string
	if c.DB.DSN == "" {
		errs = append(errs, "DB_DSN is required")
	}
	switch c.StateStore {
	case "postgres":
	case "memory":
		if c.RedisURL == "" && !c.IsLocal() {
			errs = append(errs, "STATE_STORE=memory is local/dev only (state is lost on restart); use postgres or set REDIS_URL")
		}
	default:
		errs = append(errs, "STATE_STORE must be postgres or memory")
	}
	if c.JWT.Priv == nil {
		errs = append(errs, "JWT_ED25519_SEED is required (run: go run ./cmd/keygen)")
	}
	if len(c.OTPPepper) < 16 {
		errs = append(errs, "OTP_PEPPER must be ≥16 bytes")
	}
	if c.Admin.Priv == nil || c.Admin.TOTPKey == nil {
		errs = append(errs, "ADMIN_JWT_ED25519_SEED and ADMIN_TOTP_KEY are required (run: go run ./cmd/keygen)")
	}
	if !c.IsLocal() && (c.Mail.ResendKey == "" || c.Mail.From == "") {
		errs = append(errs, "RESEND_API_KEY and MAIL_FROM are required outside local/dev (sign-in codes are sent by email)")
	}
	if c.Mail.ResendKey != "" && c.Mail.From == "" {
		errs = append(errs, "MAIL_FROM is required when RESEND_API_KEY is set (e.g. Tthoron AI <login@mail.example.com>)")
	}
	if wa := []string{c.Phone.WAToken, c.Phone.WAPhoneID, c.Phone.WATemplate}; (wa[0] != "" || wa[1] != "" || wa[2] != "") && (wa[0] == "" || wa[1] == "" || wa[2] == "") {
		errs = append(errs, "WhatsApp OTP needs all of WHATSAPP_TOKEN, WHATSAPP_PHONE_NUMBER_ID and WHATSAPP_OTP_TEMPLATE")
	}
	if !c.IsLocal() && len(c.Admin.AllowedCIDRs) == 0 {
		errs = append(errs, "ADMIN_ALLOWED_CIDRS is required outside local/dev")
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// poolerMode honours DB_POOLER_MODE; otherwise infers it. Port 6543 is the conventional
// transaction-mode pooler port (Supabase, many PgBouncer setups). Anything else is treated
// as a direct/session connection, which is what a long-lived API server should use.
func poolerMode(explicit, dsn string) (PoolerMode, error) {
	switch PoolerMode(explicit) {
	case PoolerNone, PoolerSession, PoolerTransaction:
		return PoolerMode(explicit), nil
	case "":
	default:
		return "", fmt.Errorf("DB_POOLER_MODE must be none|session|transaction, got %q", explicit)
	}
	if u, err := url.Parse(dsn); err == nil && u.Port() == "6543" {
		return PoolerTransaction, nil
	}
	return PoolerNone, nil
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
