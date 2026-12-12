package admin

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"os"
	"testing"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/pkg/secretbox"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/redisx"
)

// Stores, keeps, replaces and clears a provider key through the real action against a database,
// inside a transaction that is always rolled back. Set ADMIN_TEST_DSN to enable.
func TestProviderKeyAgainstDB(t *testing.T) {
	dsn := os.Getenv("ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("ADMIN_TEST_DSN not set")
	}
	var cfg config.Config
	cfg.DB.DSN, cfg.DB.MaxConns = dsn, 2
	cfg.Admin.Priv = ed25519.NewKeyFromSeed(make([]byte, 32))
	cfg.Admin.TOTPKey = make([]byte, 32)
	cfg.Providers.KeysKey = bytes.Repeat([]byte{9}, 32)
	d, err := db.Open(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, d, redisx.NewMemory(), nil, nil, nil, nil, slog.New(slog.DiscardHandler))
	upsert := s.actions["providers.upsert"]
	const id = "zz-keytest"
	rollback := errors.New("rollback")

	err = d.WithTx(context.Background(), func(ctx context.Context) error {
		run := func(p ProviderP) {
			t.Helper()
			p.ProviderID = id
			if err := s.sealProviderKey(&p); err != nil {
				t.Fatal(err)
			}
			if _, err := upsert.Exec(ctx, &Actor{}, mustJSON(p), "test"); err != nil {
				t.Fatal(err)
			}
		}
		stored := func() []byte {
			t.Helper()
			var enc []byte
			if err := d.Conn(ctx).Raw(`SELECT api_key_enc FROM app.providers WHERE id = ?`, id).Row().Scan(&enc); err != nil {
				t.Fatal(err)
			}
			return enc
		}

		run(ProviderP{Create: true, Name: "Key test", BaseURL: "https://example.test/v1", APIKey: "sk-first-123456"})
		first := stored()
		if len(first) == 0 || bytes.Contains(first, []byte("sk-first")) {
			t.Fatalf("stored value is not ciphertext: %q", first)
		}
		if got, err := s.keys.Open(first, secretbox.ProviderLabel(id)); err != nil || string(got) != "sk-first-123456" {
			t.Fatalf("open stored = %q %v", got, err)
		}

		run(ProviderP{Name: "Renamed", BaseURL: "https://example.test/v1"}) // edit without a key keeps it
		if !bytes.Equal(stored(), first) {
			t.Fatal("edit without a key changed the stored key")
		}

		run(ProviderP{Name: "Renamed", BaseURL: "https://example.test/v1", APIKey: "sk-second-123456"})
		if got, _ := s.keys.Open(stored(), secretbox.ProviderLabel(id)); string(got) != "sk-second-123456" {
			t.Fatalf("replace = %q", got)
		}

		run(ProviderP{Name: "Renamed", BaseURL: "https://example.test/v1", ClearAPIKey: true})
		if stored() != nil {
			t.Fatal("clear left a key")
		}

		// A forged ciphertext that reaches Exec (bypassing the handler) is refused.
		forged := mustJSON(ProviderP{ProviderID: id, Name: "x", BaseURL: "https://example.test/v1", APIKeyEnc: []byte("not-a-real-ciphertext-at-all-xx")})
		if _, err := upsert.Exec(ctx, &Actor{}, forged, "test"); err == nil {
			t.Fatal("forged ciphertext accepted")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
