package secretbox

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func TestRoundTripAndBinding(t *testing.T) {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	b, err := New(k)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal([]byte("sk-secret"), ProviderLabel("together"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("sk-secret")) {
		t.Fatal("plaintext visible in ciphertext")
	}
	got, err := b.Open(sealed, ProviderLabel("together"))
	if err != nil || string(got) != "sk-secret" {
		t.Fatalf("open = %q, %v", got, err)
	}
	if _, err := b.Open(sealed, ProviderLabel("openrouter")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ciphertext opened under another provider: %v", err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := b.Open(sealed, ProviderLabel("together")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("tampered ciphertext opened: %v", err)
	}
	again, _ := b.Seal([]byte("sk-secret"), ProviderLabel("together"))
	if bytes.Equal(again[1:13], sealed[1:13]) {
		t.Fatal("nonce reused")
	}
}

func TestNoKey(t *testing.T) {
	b, err := New(nil)
	if err != nil || b != nil {
		t.Fatalf("New(nil) = %v, %v", b, err)
	}
	if _, err := b.Seal([]byte("x"), "l"); !errors.Is(err, ErrNoKey) {
		t.Fatalf("seal without key: %v", err)
	}
	if _, err := New(make([]byte, 16)); err == nil {
		t.Fatal("short key accepted")
	}
}
