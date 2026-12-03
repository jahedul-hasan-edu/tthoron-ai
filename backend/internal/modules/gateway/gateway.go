// Package gateway routes generations to upstreams behind one Provider port (01 §4.5).
// Both upstreams (OpenRouter for paid, Hugging Face for Bronze) are OpenAI-compatible, so one
// streaming client serves both. Without a key, an upstream is served by the fake provider so the
// whole stack runs locally; the response carries provider="fake" so it is never mistaken for real.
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
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Upstream        string // openrouter | huggingface
	ProviderModelID string
	Messages        []Message
	MaxTokens       int
	AllowedUpstream []string // entitlement upstreams; enforced again here (Bronze never reaches OpenRouter)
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
	byUpstream map[string]Provider
	log        *slog.Logger
}

func New(cfg config.Config, log *slog.Logger) *Gateway {
	g := &Gateway{byUpstream: map[string]Provider{}, log: log}
	hc := &http.Client{Timeout: 0, Transport: &http.Transport{MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 30 * time.Second}}
	if k := cfg.Providers.OpenRouterKey; k != "" {
		g.byUpstream["openrouter"] = &openAICompat{name: "openrouter", base: cfg.Providers.OpenRouterBase, key: k, hc: hc,
			extra: map[string]string{"HTTP-Referer": "https://tthoron.ai", "X-Title": "Tthoron AI"}}
	} else {
		log.Warn("OPENROUTER_API_KEY not set: openrouter models are served by the fake provider")
		g.byUpstream["openrouter"] = fake{}
	}
	if k := cfg.Providers.HFToken; k != "" {
		g.byUpstream["huggingface"] = &openAICompat{name: "huggingface", base: cfg.Providers.HFBase, key: k, hc: hc}
	} else {
		log.Warn("HF_TOKEN not set: huggingface models are served by the fake provider")
		g.byUpstream["huggingface"] = fake{}
	}
	return g
}

func (g *Gateway) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	if !slices.Contains(req.AllowedUpstream, req.Upstream) {
		return nil, apperr.New(apperr.PlanModelNotAllow, "model not available on your plan")
	}
	p, ok := g.byUpstream[req.Upstream]
	if !ok {
		return nil, apperr.New(apperr.ProviderDown, "upstream unavailable")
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
	body, _ := json.Marshal(map[string]any{
		"model": req.ProviderModelID, "messages": req.Messages, "max_tokens": req.MaxTokens,
		"stream": true, "stream_options": map[string]any{"include_usage": true},
		"usage": map[string]any{"include": true}, // OpenRouter: returns cost in the final chunk
	})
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
		"You asked: \"%s\". Add OPENROUTER_API_KEY or HF_TOKEN to backend/.env to get real answers. "+
		"Meanwhile this stream still exercises the full path: entitlement check, credit hold, SSE deltas, "+
		"usage accounting and settlement against your wallet.", model, p)
}
