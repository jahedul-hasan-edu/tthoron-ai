package gateway

import (
	"io"
	"log/slog"
	"testing"

	"tthoron/backend/internal/pkg/secretbox"
)

func ptr[T any](v T) *T { return &v }

func TestBodyAppliesOnlySetSettings(t *testing.T) {
	o := &openAICompat{name: "huggingface"}
	b := o.body(Request{ProviderModelID: "m", MaxTokens: 100})
	for _, k := range []string{"temperature", "top_p", "top_k", "reasoning_effort", "reasoning", "usage"} {
		if _, ok := b[k]; ok {
			t.Fatalf("%s sent without being set", k)
		}
	}
	b = o.body(Request{Temperature: ptr(0.3), TopP: ptr(0.9), TopK: ptr(40), ReasoningEffort: "high"})
	if b["temperature"] != 0.3 || b["top_p"] != 0.9 || b["top_k"] != 40 || b["reasoning_effort"] != "high" {
		t.Fatalf("settings not applied: %v", b)
	}
	or := (&openAICompat{name: "openrouter"}).body(Request{ReasoningEffort: "low"})
	if r, _ := or["reasoning"].(map[string]any); r["effort"] != "low" || or["usage"] == nil {
		t.Fatalf("openrouter reasoning/usage: %v", or)
	}
	off := (&openAICompat{name: "openrouter"}).body(Request{ReasoningEffort: "none"})
	if r, _ := off["reasoning"].(map[string]any); r["enabled"] != false {
		t.Fatalf("reasoning none: %v", off)
	}
}

func TestProviderResolution(t *testing.T) {
	k := make([]byte, 32)
	k[0] = 7
	box, _ := secretbox.New(k)
	sealed, _ := box.Seal([]byte("sk-stored"), secretbox.ProviderLabel("together"))
	g := &Gateway{log: slog.New(slog.NewTextHandler(io.Discard, nil)), keys: box}
	req := Request{Upstream: "together", BaseURL: "https://api.together.xyz/v1", KeyEnc: sealed}

	if p, err := g.provider(req); err != nil || p.(*openAICompat).key != "sk-stored" || p.(*openAICompat).base != "https://api.together.xyz/v1" {
		t.Fatalf("stored key not used: %v %v", p, err)
	}
	// Missing pieces: a key sealed for another provider does not open; no key; no base URL.
	for name, r := range map[string]Request{
		"foreign key": {Upstream: "other", BaseURL: req.BaseURL, KeyEnc: sealed},
		"no key":      {Upstream: "together", BaseURL: req.BaseURL},
		"no base URL": {Upstream: "together", KeyEnc: sealed},
	} {
		g.local = false
		if _, err := g.provider(r); err == nil {
			t.Fatalf("%s: prod must refuse", name)
		}
		g.local = true
		if p, _ := g.provider(r); p != (fake{}) {
			t.Fatalf("%s: local should use the fake provider", name)
		}
	}
	// No encryption key on this server: stored keys cannot be opened.
	g.keys, g.local = nil, false
	if _, err := g.provider(req); err == nil {
		t.Fatal("no box: prod must refuse")
	}
}
