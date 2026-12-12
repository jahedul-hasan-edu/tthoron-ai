package admin

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"tthoron/backend/internal/pkg/secretbox"
)

func TestSealProviderKey(t *testing.T) {
	box, _ := secretbox.New(bytes.Repeat([]byte{3}, 32))
	s := &Service{keys: box}

	// The typed key is sealed for this provider and the plaintext is cleared before submit.
	p := &ProviderP{ProviderID: "together", APIKey: "  sk-live-123456  ", ClearAPIKey: true}
	if err := s.sealProviderKey(p); err != nil {
		t.Fatal(err)
	}
	if p.APIKey != "" || len(p.APIKeyEnc) == 0 || p.ClearAPIKey {
		t.Fatalf("not sealed: %+v", p)
	}
	raw := mustJSON(p)
	if bytes.Contains(raw, []byte("sk-live")) {
		t.Fatalf("plaintext in action payload: %s", raw)
	}
	if got, err := box.Open(p.APIKeyEnc, secretbox.ProviderLabel("together")); err != nil || string(got) != "sk-live-123456" {
		t.Fatalf("open = %q %v", got, err)
	}

	// A ciphertext supplied by the client is ignored: only the server seals.
	p = &ProviderP{ProviderID: "together", APIKeyEnc: []byte("forged")}
	if err := s.sealProviderKey(p); err != nil || p.APIKeyEnc != nil {
		t.Fatalf("client ciphertext kept: %+v %v", p, err)
	}

	// Bad keys and a server without providers.keys_key are refused.
	for _, k := range []string{"short", "has space inside", "line\nbreak12"} {
		if err := s.sealProviderKey(&ProviderP{ProviderID: "x", APIKey: k}); err == nil {
			t.Fatalf("accepted %q", k)
		}
	}
	if err := (&Service{}).sealProviderKey(&ProviderP{ProviderID: "x", APIKey: "sk-12345678"}); err == nil || !strings.Contains(err.Error(), "providers.keys_key") {
		t.Fatalf("no key configured: %v", err)
	}
}

func TestRedactKeepsSecretsOutOfAudit(t *testing.T) {
	raw := mustJSON(map[string]any{"provider_id": "together", "name": "Together", "api_key_enc": []byte("ciphertext-bytes")})
	out := redact(raw, []string{"api_key_enc"})
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["api_key_enc"] != "[set, not logged]" || m["name"] != "Together" {
		t.Fatalf("redact = %s", out)
	}
	if bytes.Contains(out, []byte("Y2lwaGVy")) { // base64 of "cipher"
		t.Fatalf("ciphertext in audit payload: %s", out)
	}
	if string(redact(raw, nil)) != string(raw) {
		t.Fatal("actions without secrets must be logged unchanged")
	}
	// Absent field stays absent (an edit that keeps the stored key logs nothing about it).
	if bytes.Contains(redact(mustJSON(map[string]any{"name": "x"}), []string{"api_key_enc"}), []byte("api_key_enc")) {
		t.Fatal("absent secret field was added")
	}
}
