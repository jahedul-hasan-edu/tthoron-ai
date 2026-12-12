// Package gateway routes generations to upstreams behind one Provider port (01 §4.5).
// Every provider is OpenAI-compatible (OpenRouter, Hugging Face, or one an admin adds), so one
// streaming client serves all; base URL, key env var and sampling come from the catalog per model.
// Locally, a provider without a key is served by the fake provider (provider="fake" in usage);
// elsewhere the request is refused.
package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/secretbox"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Upstream        string // provider id: openrouter, huggingface, or any admin-added OpenAI-compatible provider
	ProviderModelID string
	Messages        []Message
	MaxTokens       int
	AllowedUpstream []string // entitlement upstreams; enforced again here (Bronze never reaches OpenRouter)

	// Per-model settings from the catalog (nil / "" = provider default).
	BaseURL         string
	KeyEnc          []byte // API key sealed with providers.keys_key (entered in the admin console)
	Temperature     *float64
	TopP            *float64
	TopK            *int
	ReasoningEffort string
}

// Chunk is one streamed event. Exactly one of Text / Usage / Err is set; Usage arrives last.
type Chunk struct {
	Text  string
	Usage *Usage
	Err   error
}

type Usage struct {
	InTokens, OutTokens int
	CostUSDMicros       int64
	Provider            string
}

type Provider interface {
	Stream(ctx context.Context, req Request) (<-chan Chunk, error)
}

type Gateway struct {
	local bool
	hc    *http.Client
	log   *slog.Logger
	keys  *secretbox.Box // opens admin-entered provider keys; nil when providers.keys_key is unset
}

func New(cfg config.Config, log *slog.Logger) *Gateway {
	keys, err := secretbox.New(cfg.Providers.KeysKey)
	if err != nil { // config already checked the length
		log.Error("provider key encryption unavailable", "err", err)
	}
	return &Gateway{
		keys:  keys,
		local: cfg.IsLocal(),
		hc: &http.Client{Timeout: 0, Transport: &http.Transport{MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second}},
		log: log,
	}
}

// provider resolves the client for a request. Providers are managed only in the database: the base
// URL comes from the model or its provider row, and the key is the admin-entered one stored sealed
// there (opened here, in memory, per request). Without both, local runs use the fake provider;
// other environments refuse. Key material is never logged.
func (g *Gateway) provider(req Request) (Provider, error) {
	base := req.BaseURL
	key := ""
	if len(req.KeyEnc) > 0 {
		if plain, err := g.keys.Open(req.KeyEnc, secretbox.ProviderLabel(req.Upstream)); err == nil {
			key = string(plain)
		} else {
			g.log.Error("stored provider key unusable", "provider", req.Upstream, "err", err)
		}
	}
	if key == "" || base == "" {
		if g.local {
			return fake{}, nil
		}
		g.log.Error("provider not configured", "provider", req.Upstream, "has_stored_key", len(req.KeyEnc) > 0, "has_base_url", base != "")
		return nil, apperr.New(apperr.ProviderDown, "This model is unavailable right now.", map[string]any{"retryable": false})
	}
	var extra map[string]string
	if req.Upstream == "openrouter" {
		extra = map[string]string{"HTTP-Referer": "https://tthoron.ai", "X-Title": "Tthoron AI"}
	}
	return &openAICompat{name: req.Upstream, base: base, key: key, hc: g.hc, extra: extra}, nil
}

func (g *Gateway) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	if !slices.Contains(req.AllowedUpstream, req.Upstream) {
		return nil, apperr.New(apperr.PlanModelNotAllow, "model not available on your plan")
	}
	p, err := g.provider(req)
	if err != nil {
		return nil, err
	}
	return p.Stream(ctx, req)
}

// ── OpenAI-compatible streaming client ───────────────────────────────────

type openAICompat struct {
	name, base, key string
	hc              *http.Client
	extra           map[string]string
}

func (o *openAICompat) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	body, _ := json.Marshal(o.body(req))
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Authorization", "Bearer "+o.key)
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "text/event-stream")
	for k, v := range o.extra {
		hreq.Header.Set(k, v)
	}
	resp, err := o.hc.Do(hreq)
	if err != nil {
		return nil, apperr.New(apperr.ProviderDown, "upstream unreachable", map[string]any{"retryable": true})
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		slog.Warn("upstream error", "upstream", o.name, "status", resp.StatusCode, "body", string(b))
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			return nil, apperr.New(apperr.Overloaded, "The model is busy. Try again shortly.", map[string]any{"retry_after_s": 5})
		}
		return nil, apperr.New(apperr.ProviderDown, "upstream error", map[string]any{"retryable": resp.StatusCode >= 500})
	}
	out := make(chan Chunk, 32)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		var usage Usage
		usage.Provider = o.name
		for sc.Scan() {
			line := sc.Text()
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				continue
			}
			if data == "[DONE]" {
				break
			}
			var ev struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
				Usage *struct {
					PromptTokens     int     `json:"prompt_tokens"`
					CompletionTokens int     `json:"completion_tokens"`
					Cost             float64 `json:"cost"`
				} `json:"usage"`
			}
			if json.Unmarshal([]byte(data), &ev) != nil {
				continue
			}
			if ev.Usage != nil {
				usage.InTokens, usage.OutTokens = ev.Usage.PromptTokens, ev.Usage.CompletionTokens
				usage.CostUSDMicros = int64(ev.Usage.Cost * 1e6)
			}
			for _, ch := range ev.Choices {
				if ch.Delta.Content != "" {
					select {
					case out <- Chunk{Text: ch.Delta.Content}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
		if err := sc.Err(); err != nil && ctx.Err() == nil {
			out <- Chunk{Err: apperr.New(apperr.ProviderDown, "stream interrupted", map[string]any{"retryable": true})}
			return
		}
		out <- Chunk{Usage: &usage}
	}()
	return out, nil
}

// body builds the chat-completions payload. Sampling fields are sent only when the admin set them.
func (o *openAICompat) body(req Request) map[string]any {
	b := map[string]any{
		"model": req.ProviderModelID, "messages": req.Messages, "max_tokens": req.MaxTokens,
		"stream": true, "stream_options": map[string]any{"include_usage": true},
	}
	if req.Temperature != nil {
		b["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		b["top_p"] = *req.TopP
	}
	if req.TopK != nil {
		b["top_k"] = *req.TopK // OpenRouter, Hugging Face TGI/vLLM; ignored by strict OpenAI endpoints
	}
	if o.name == "openrouter" {
		b["usage"] = map[string]any{"include": true} // returns cost in the final chunk
		if req.ReasoningEffort != "" {
			if req.ReasoningEffort == "none" {
				b["reasoning"] = map[string]any{"enabled": false}
			} else {
				b["reasoning"] = map[string]any{"effort": req.ReasoningEffort}
			}
		}
	} else if req.ReasoningEffort != "" && req.ReasoningEffort != "none" {
		b["reasoning_effort"] = req.ReasoningEffort
	}
	return b
}

// ── fake provider (local dev, tests) ─────────────────────────────────────

type fake struct{}

func (fake) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	last := ""
	inTok := 0
	for _, m := range req.Messages {
		inTok += len(m.Content)/4 + 4
		if m.Role == "user" {
			last = m.Content
		}
	}
	reply := fakeReply(last, req.ProviderModelID)
	words := strings.SplitAfter(reply, " ")
	out := make(chan Chunk, 8)
	go func() {
		defer close(out)
		sent := 0
		for _, w := range words {
			if sent >= req.MaxTokens {
				break
			}
			select {
			case out <- Chunk{Text: w}:
				sent++
			case <-ctx.Done():
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		out <- Chunk{Usage: &Usage{InTokens: inTok, OutTokens: sent, Provider: "fake"}}
	}()
	return out, nil
}

func fakeReply(prompt, model string) string {
	p := strings.TrimSpace(prompt)
	if len([]rune(p)) > 80 {
		p = string([]rune(p)[:80]) + "…"
	}
	return fmt.Sprintf("**Test reply** from the local fake provider (standing in for `%s`). "+
		"You asked: \"%s\". Enter the provider's API key in the admin console (Catalog → Providers) to get real answers. "+
		"Meanwhile this stream still exercises the full path: entitlement check, credit hold, SSE deltas, "+
		"usage accounting and settlement against your wallet.", model, p)
}
