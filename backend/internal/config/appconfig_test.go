package config

import (
	"strings"
	"testing"
)

func setCfg(t *testing.T, v string) {
	t.Helper()
	t.Chdir(t.TempDir()) // no .env is found from here
	t.Setenv(ConfigVar, v)
}

func TestReadEnvFromAppConfig(t *testing.T) {
	setCfg(t, `{
		"app": {"env": "dev", "web_origins": ["http://a", "http://b"]},
		"db": {"dsn": "postgres://x", "max_conns": 9}
	}`)
	t.Setenv("DB_MAX_CONNS", "")
	e, err := ReadEnv()
	if err != nil {
		t.Fatal(err)
	}
	if e.AppEnv != "dev" || e.DBDSN != "postgres://x" || e.DBMaxConns != 9 || e.WebOrigins != "http://a,http://b" {
		t.Fatalf("got %+v", e)
	}
	if e.HTTPAddr != ":1000" || e.WALang != "en_US" {
		t.Fatalf("defaults not applied: %q %q", e.HTTPAddr, e.WALang)
	}
}

func TestProcessVariableOverridesAppConfig(t *testing.T) {
	setCfg(t, `{"db": {"dsn": "postgres://from-json"}}`)
	t.Setenv("DB_DSN", "postgres://from-compose")
	e, err := ReadEnv()
	if err != nil || e.DBDSN != "postgres://from-compose" {
		t.Fatalf("%v %q", err, e.DBDSN)
	}
}

func TestAppConfigErrors(t *testing.T) {
	for in, want := range map[string]string{
		`{"db": {"dsnn": "x"}}`:         "unknown settings: db.dsnn",
		`{"dbb": {}}`:                   "unknown settings: dbb",
		`{"web": {}}`:                   "unknown settings: web",
		`{"db": {"max_conns": "many"}}`: "db.max_conns must be a whole number",
		`{"db": {"dsn": {"a": 1}}}`:     "not an object",
		`{"db": `:                       "not a valid JSON object",
		`{"extra_env": {}}`:             "unknown settings: extra_env",
		`{"providers": {"openrouter": {"api_key": "x"}}}`: "unknown settings: providers.openrouter",
		`{"app": {"web_origins": [1]}}`:                   "must be a list of strings",
	} {
		setCfg(t, in)
		t.Setenv("DB_MAX_CONNS", "")
		t.Setenv("DB_DSN", "")
		if _, err := ReadEnv(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", in, err, want)
		}
	}
}
