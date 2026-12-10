package gateway

import (
	"io"
	"log/slog"
	"testing"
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
	env := map[string]string{"TOGETHER_API_KEY": "k"}
	g := &Gateway{defaults: map[string]string{"openrouter": "https://or"}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		getenv: func(k string) string { return env[k] }}

	p, err := g.provider(Request{Upstream: "together", BaseURL: "https://api.together.xyz/v1", KeyEnv: "TOGETHER_API_KEY"})
	if c, ok := p.(*openAICompat); err != nil || !ok || c.base != "https://api.together.xyz/v1" || c.key != "k" {
		t.Fatalf("admin-added provider: %v %v", p, err)
	}
	if _, err := g.provider(Request{Upstream: "openrouter", KeyEnv: "OPENROUTER_API_KEY"}); err == nil {
		t.Fatal("prod without key must refuse")
	}
	g.local = true
	if p, _ := g.provider(Request{Upstream: "openrouter", KeyEnv: "OPENROUTER_API_KEY"}); p != (fake{}) {
		t.Fatal("local without key should use the fake provider")
	}
}
