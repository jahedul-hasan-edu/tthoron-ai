// Package config loads typed configuration from the APP_CONFIG environment variable (a JSON object;
// backend/.env in local dev).
package config

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"sort"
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
	// Providers (base URL, API key) are managed in the database from the admin console, not here.
	Providers struct {
		KeysKey []byte // AES-256 key sealing provider API keys stored in the DB (providers.keys_key); nil = storing keys is off
	}
}

func (c Config) IsLocal() bool { return c.Env == "local" || c.Env == "dev" }

// Env is every setting the backend reads, filled in one pass by ReadEnv.
//
// All settings live in ONE environment variable, APP_CONFIG, holding a JSON object; a field's `cfg`
// tag is its dotted path in that object (e.g. "db.dsn" is {"db":{"dsn":"…"}}). Locally APP_CONFIG
// comes from backend/.env; the web and mobile apps keep their own .env files. A plain variable named by the `env` tag, when set in the process
// environment, wins over APP_CONFIG (docker compose uses this for per-container overrides).
// `default` applies when neither is set.
type Env struct {
	AppEnv     string `env:"APP_ENV" cfg:"app.env" default:"local"`
	HTTPAddr   string `env:"HTTP_ADDR" cfg:"app.http_addr" default:":1000"`
	PublicURL  string `env:"PUBLIC_URL" cfg:"app.public_url" default:"http://localhost:1000"`
	WebOrigins string `env:"WEB_ORIGINS" cfg:"app.web_origins" default:"http://localhost:1001"`
	WebURL     string `env:"WEB_URL" cfg:"app.web_url" default:"http://localhost:1001"`

	DBDSN         string `env:"DB_DSN" cfg:"db.dsn"`
	DBMigratorDSN string `env:"DB_MIGRATOR_DSN" cfg:"db.migrator_dsn"` // empty = DB_DSN
	DBMaxConns    int    `env:"DB_MAX_CONNS" cfg:"db.max_conns" default:"6"`
	DBPoolerMode  string `env:"DB_POOLER_MODE" cfg:"db.pooler_mode"`
	RedisURL      string `env:"REDIS_URL" cfg:"state.redis_url"`
	StateStore    string `env:"STATE_STORE" cfg:"state.store" default:"postgres"`

	JWTKID    string `env:"JWT_ACTIVE_KID" cfg:"auth.jwt_kid" default:"k1"`
	JWTSeed   string `env:"JWT_ED25519_SEED" cfg:"auth.jwt_ed25519_seed"`
	OTPPepper string `env:"OTP_PEPPER" cfg:"auth.otp_pepper"`

	TrustedProxies     string `env:"TRUSTED_PROXIES" cfg:"app.trusted_proxies"`
	AdminAddr          string `env:"ADMIN_ADDR" cfg:"admin.addr" default:":9090"`
	AdminJWTSeed       string `env:"ADMIN_JWT_ED25519_SEED" cfg:"admin.jwt_ed25519_seed"`
	AdminTOTPKey       string `env:"ADMIN_TOTP_KEY" cfg:"admin.totp_key"`
	AdminAllowedCIDRs  string `env:"ADMIN_ALLOWED_CIDRS" cfg:"admin.allowed_cidrs"`
	AdminConsoleOrigin string `env:"ADMIN_CONSOLE_ORIGIN" cfg:"admin.console_origins"` // empty = WEB_ORIGINS
	AdminDualCreditsMC int    `env:"ADMIN_DUAL_CREDITS_MC" cfg:"admin.dual_credits_mc" default:"1000000"`
	AdminDualDailyMC   int    `env:"ADMIN_DUAL_DAILY_CREDITS_MC" cfg:"admin.dual_daily_credits_mc" default:"5000000"`
	AdminDualRefundPsh int    `env:"ADMIN_DUAL_REFUND_POISHA" cfg:"admin.dual_refund_poisha" default:"100000"`

	ResendKey   string `env:"RESEND_API_KEY" cfg:"mail.resend_api_key"`
	MailFrom    string `env:"MAIL_FROM" cfg:"mail.from"`
	SMSNetBDKey string `env:"SMSNETBD_API_KEY" cfg:"sms.smsnetbd_api_key"`
	SMSSenderID string `env:"SMSNETBD_SENDER_ID" cfg:"sms.sender_id"`
	WAToken     string `env:"WHATSAPP_TOKEN" cfg:"whatsapp.token"`
	WAPhoneID   string `env:"WHATSAPP_PHONE_NUMBER_ID" cfg:"whatsapp.phone_number_id"`
	WATemplate  string `env:"WHATSAPP_OTP_TEMPLATE" cfg:"whatsapp.otp_template"`
	WALang      string `env:"WHATSAPP_OTP_LANG" cfg:"whatsapp.otp_lang" default:"en_US"`
	PhoneDaily  int    `env:"OTP_PHONE_DAILY_LIMIT" cfg:"sms.phone_daily_limit" default:"1000"`

	ProviderKeys string `env:"PROVIDER_KEYS_KEY" cfg:"providers.keys_key"`
}

// ConfigVar is the single environment variable that holds every setting as a JSON object.
const ConfigVar = "APP_CONFIG"

// ReadEnv loads backend/.env (if present; never shipped to prod), then fills an Env from
// APP_CONFIG and the process environment. It only reads and checks the JSON shape; Load parses
// and validates the values. Tools that need just a DSN use this directly.
func ReadEnv() (Env, error) {
	_ = godotenv.Load() // backend/.env (run from backend/); never overrides variables already set
	obj, err := parseConfigJSON(os.Getenv(ConfigVar))
	if err != nil {
		return Env{}, err
	}
	var e Env
	v := reflect.ValueOf(&e).Elem()
	t := v.Type()
	known := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		path := f.Tag.Get("cfg")
		known[path] = true
		raw := os.Getenv(f.Tag.Get("env"))
		if raw == "" {
			if raw, err = lookup(obj, path); err != nil {
				return Env{}, err
			}
		}
		if raw == "" {
			raw = f.Tag.Get("default")
		}
		switch f.Type.Kind() {
		case reflect.String:
			v.Field(i).SetString(raw)
		case reflect.Int:
			n, err := strconv.Atoi(raw)
			if err != nil {
				return Env{}, fmt.Errorf("%s.%s must be a whole number, got %q", ConfigVar, path, raw)
			}
			v.Field(i).SetInt(int64(n))
		}
	}
	if err := checkKeys(obj, "", known); err != nil {
		return Env{}, err
	}
	return e, nil
}

func parseConfigJSON(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var obj map[string]any
	if err := d.Decode(&obj); err != nil {
		return nil, fmt.Errorf("%s is not a valid JSON object: %w", ConfigVar, err)
	}
	if d.More() {
		return nil, fmt.Errorf("%s has extra text after the JSON object", ConfigVar)
	}
	return obj, nil
}

// lookup returns the value at a dotted path as text: strings as-is, numbers and booleans
// formatted, arrays of strings joined with commas. Missing or null gives "".
func lookup(obj map[string]any, path string) (string, error) {
	var cur any = obj
	for _, k := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return "", nil
		}
		if cur, ok = m[k]; !ok {
			return "", nil
		}
	}
	switch x := cur.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case json.Number:
		return x.String(), nil
	case bool:
		return strconv.FormatBool(x), nil
	case []any:
		parts := make([]string, 0, len(x))
		for _, it := range x {
			s, ok := it.(string)
			if !ok {
				return "", fmt.Errorf("%s.%s must be a list of strings", ConfigVar, path)
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, ","), nil
	default:
		return "", fmt.Errorf("%s.%s must be a text value, number or list, not an object", ConfigVar, path)
	}
}

// checkKeys rejects keys the backend does not know, so a typo fails loudly instead of being ignored.
func checkKeys(obj map[string]any, prefix string, known map[string]bool) error {
	var unknown []string
	for k, val := range obj {
		path := prefix + k
		if known[path] {
			continue
		}
		if m, ok := val.(map[string]any); ok && hasPrefix(known, path+".") {
			if err := checkKeys(m, path+".", known); err != nil {
				return err
			}
			continue
		}
		unknown = append(unknown, path)
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("%s has unknown settings: %s", ConfigVar, strings.Join(unknown, ", "))
	}
	return nil
}

func hasPrefix(known map[string]bool, p string) bool {
	for k := range known {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// MigratorDSN is db.migrator_dsn, or db.dsn when that is empty.
func (e Env) MigratorDSN() string {
	if e.DBMigratorDSN != "" {
		return e.DBMigratorDSN
	}
	return e.DBDSN
}

// Load reads the environment once (ReadEnv), then parses and validates it into a Config.
func Load() (Config, error) {
	var c Config
	e, err := ReadEnv()
	if err != nil {
		return c, err
	}
	c.Env = e.AppEnv
	c.HTTPAddr = e.HTTPAddr
	c.PublicURL = strings.TrimRight(e.PublicURL, "/")
	c.WebOrigins = split(e.WebOrigins)
	c.WebURL = strings.TrimRight(e.WebURL, "/")

	c.DB.DSN = e.DBDSN
	c.DB.MigratorDSN = e.MigratorDSN()
	c.DB.MaxConns = int32(e.DBMaxConns)
	mode, err := poolerMode(e.DBPoolerMode, c.DB.DSN)
	if err != nil {
		return c, err
	}
	c.DB.Pooler = mode
	c.RedisURL = e.RedisURL
	c.StateStore = e.StateStore

	c.JWT.KID = e.JWTKID
	if c.JWT.Priv, err = edSeed("auth.jwt_ed25519_seed", e.JWTSeed); err != nil {
		return c, err
	}
	c.OTPPepper = []byte(e.OTPPepper)

	c.Admin.Addr = e.AdminAddr
	if c.Admin.Priv, err = edSeed("admin.jwt_ed25519_seed", e.AdminJWTSeed); err != nil {
		return c, err
	}
	if c.Admin.TOTPKey, err = key32("admin.totp_key", e.AdminTOTPKey); err != nil {
		return c, err
	}
	for _, s := range split(e.AdminAllowedCIDRs) {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return c, fmt.Errorf("admin.allowed_cidrs: %w", err)
		}
		c.Admin.AllowedCIDRs = append(c.Admin.AllowedCIDRs, p)
	}
	for _, tp := range split(e.TrustedProxies) {
		if _, err := netip.ParsePrefix(tp); err != nil {
			if _, err := netip.ParseAddr(tp); err != nil {
				return c, fmt.Errorf("app.trusted_proxies: %q is not an IP or CIDR", tp)
			}
		}
		c.TrustedProxies = append(c.TrustedProxies, tp)
	}
	c.Admin.ConsoleOrigins = split(e.AdminConsoleOrigin)
	if len(c.Admin.ConsoleOrigins) == 0 {
		c.Admin.ConsoleOrigins = c.WebOrigins
	}
	c.Admin.DualCreditsMC = int64(e.AdminDualCreditsMC)
	c.Admin.DualDailyMC = int64(e.AdminDualDailyMC)
	c.Admin.DualRefundPsh = int64(e.AdminDualRefundPsh)

	c.Mail.ResendKey = e.ResendKey
	c.Mail.From = e.MailFrom
	c.Phone.SMSNetBDKey = e.SMSNetBDKey
	c.Phone.SMSSenderID = e.SMSSenderID
	c.Phone.WAToken = e.WAToken
	c.Phone.WAPhoneID = e.WAPhoneID
	c.Phone.WATemplate = e.WATemplate
	c.Phone.WALang = e.WALang
	c.Phone.DailyLimit = e.PhoneDaily
	if c.Providers.KeysKey, err = key32("providers.keys_key", e.ProviderKeys); err != nil {
		return c, fmt.Errorf("%w (run: go run ./cmd/keygen)", err)
	}
	return c, c.validate()
}

// edSeed decodes an optional base64 Ed25519 seed; empty gives nil.
func edSeed(name, v string) (ed25519.PrivateKey, error) {
	b, err := key32(name, v)
	if b == nil || err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(b), nil
}

// key32 decodes an optional base64 32-byte key; empty gives nil.
func key32(name, v string) ([]byte, error) {
	if v == "" {
		return nil, nil
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("%s must be base64 of 32 bytes", name)
	}
	return b, nil
}

func (c Config) validate() error {
	var errs []string
	if c.DB.DSN == "" {
		errs = append(errs, "db.dsn is required")
	}
	switch c.StateStore {
	case "postgres":
	case "memory":
		if c.RedisURL == "" && !c.IsLocal() {
			errs = append(errs, "state.store \"memory\" is local/dev only (state is lost on restart); use postgres or set state.redis_url")
		}
	default:
		errs = append(errs, "state.store must be postgres or memory")
	}
	if c.JWT.Priv == nil {
		errs = append(errs, "auth.jwt_ed25519_seed is required (run: go run ./cmd/keygen)")
	}
	if len(c.OTPPepper) < 16 {
		errs = append(errs, "auth.otp_pepper must be ≥16 bytes")
	}
	if c.Admin.Priv == nil || c.Admin.TOTPKey == nil {
		errs = append(errs, "admin.jwt_ed25519_seed and admin.totp_key are required (run: go run ./cmd/keygen)")
	}
	if !c.IsLocal() && (c.Mail.ResendKey == "" || c.Mail.From == "") {
		errs = append(errs, "mail.resend_api_key and mail.from are required outside local/dev (sign-in codes are sent by email)")
	}
	if c.Mail.ResendKey != "" && c.Mail.From == "" {
		errs = append(errs, "mail.from is required when mail.resend_api_key is set (e.g. Tthoron AI <login@mail.example.com>)")
	}
	if wa := []string{c.Phone.WAToken, c.Phone.WAPhoneID, c.Phone.WATemplate}; (wa[0] != "" || wa[1] != "" || wa[2] != "") && (wa[0] == "" || wa[1] == "" || wa[2] == "") {
		errs = append(errs, "WhatsApp OTP needs all of whatsapp.token, whatsapp.phone_number_id and whatsapp.otp_template")
	}
	if !c.IsLocal() && len(c.Admin.AllowedCIDRs) == 0 {
		errs = append(errs, "admin.allowed_cidrs is required outside local/dev")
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
		return "", fmt.Errorf("db.pooler_mode must be none|session|transaction, got %q", explicit)
	}
	if u, err := url.Parse(dsn); err == nil && u.Port() == "6543" {
		return PoolerTransaction, nil
	}
	return PoolerNone, nil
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
