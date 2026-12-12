// Package catalog serves models, versioned prices, plans and products, and cost estimates (01 §4.4).
// Everything is data-driven: tiers, prices and plan entitlements live in the database.
package catalog

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

type Model struct {
	ID              string          `json:"id"`
	ProviderID      string          `json:"provider_id"`
	ProviderModelID string          `json:"-"`
	DisplayName     string          `json:"display_name"`
	Description     string          `json:"description"`
	Tier            string          `json:"tier"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ContextWindow   int             `json:"context_window"`
	MaxOutput       int             `json:"max_output"`
	Status          string          `json:"status"`
	Sort            int             `json:"sort"`
	Modes           []string        `json:"modes"`     // text, image, video
	CostType        string          `json:"cost_type"` // low, medium, high
	Price           Price           `json:"price"`

	// Runtime settings: server-side only.
	Settings Settings `json:"-"`
}

// Settings are the admin-managed knobs the gateway applies to every request for a model.
type Settings struct {
	Temperature     *float64
	TopP            *float64
	TopK            *int
	ReasoningEffort string // "" = provider default
	BaseURL         string // model override, else the provider's, else the env default
	KeyEnc          []byte // provider's API key sealed with PROVIDER_KEYS_KEY; opened only by the gateway
	EmptyRetries    int
	Timeout         time.Duration
}

// Serves reports whether the model is assigned to a modality.
func (m Model) Serves(modality string) bool { return slices.Contains(m.Modes, modality) }

// Category is a system-prompt category. Prompt text is server-side only.
type Category struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"-"`
}

// GeneralCategory applies to every conversation; a conversation's own category adds to it.
const GeneralCategory = "general"

type Price struct {
	ID         uuid.UUID `json:"id"`
	InMCPer1k  int64     `json:"in_mc_per_1k"`
	OutMCPer1k int64     `json:"out_mc_per_1k"`
	ImageMC    int64     `json:"image_mc"`
}

// Cost in millicredits for a token count (01 §6.2), rounded up.
func (p Price) Cost(inTok, outTok int) int64 {
	return ceilDiv(int64(inTok)*p.InMCPer1k, 1000) + ceilDiv(int64(outTok)*p.OutMCPer1k, 1000)
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

type Plan struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Rank             int             `json:"rank"`
	PricePoisha      int64           `json:"price_poisha"`
	Period           string          `json:"period"`
	MonthlyCreditsMC int64           `json:"monthly_credits_mc"`
	Entitlements     json.RawMessage `json:"entitlements"`
}

type Product struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	PricePoisha int64  `json:"price_poisha"`
	CreditsMC   int64  `json:"credits_mc"`
}

const (
	MinTopupPoisha         = 500    // ৳5 minimum wallet purchase (00 §5)
	CustomCreditsPerTakaMC = 10_000 // 10 credits per ৳1
)

type Service struct {
	db       *db.DB
	mu       sync.RWMutex
	at       time.Time
	models   []Model
	plans    []Plan
	products []Product
	defaults map[string]string // modality -> model id
	cats     []Category
}

func New(d *db.DB) *Service { return &Service{db: d} }

// load refreshes the in-process cache every 30 s (catalog changes are rare and ETag-cached on clients).
func (s *Service) load(ctx context.Context) error {
	s.mu.RLock()
	fresh := time.Since(s.at) < 30*time.Second && s.models != nil
	s.mu.RUnlock()
	if fresh {
		return nil
	}
	var models []Model
	rows, err := s.db.Pool.Query(ctx, `
		SELECT m.id, m.provider_id, m.provider_model_id, m.display_name, m.description, m.tier, m.capabilities,
		       m.context_window, m.max_output, m.status, m.sort, m.modes, m.cost_type,
		       m.temperature, m.top_p, m.top_k, COALESCE(m.reasoning_effort, ''), COALESCE(NULLIF(m.base_url, ''), pr.base_url),
		       pr.api_key_enc, m.empty_retries, m.timeout_s,
		       p.id, p.in_mc_per_1k, p.out_mc_per_1k, p.image_mc
		FROM app.models m
		JOIN LATERAL (SELECT * FROM app.model_prices mp WHERE mp.model_id = m.id AND mp.effective_from <= now()
		              ORDER BY effective_from DESC LIMIT 1) p ON true
		JOIN app.providers pr ON pr.id = m.provider_id
		WHERE m.status <> 'disabled' AND pr.status <> 'disabled' ORDER BY m.sort`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var m Model
		var temp, topP *float64
		var timeoutS int
		st := &m.Settings
		if err := rows.Scan(&m.ID, &m.ProviderID, &m.ProviderModelID, &m.DisplayName, &m.Description, &m.Tier, &m.Capabilities,
			&m.ContextWindow, &m.MaxOutput, &m.Status, &m.Sort, &m.Modes, &m.CostType,
			&temp, &topP, &st.TopK, &st.ReasoningEffort, &st.BaseURL, &st.KeyEnc, &st.EmptyRetries, &timeoutS,
			&m.Price.ID, &m.Price.InMCPer1k, &m.Price.OutMCPer1k, &m.Price.ImageMC); err != nil {
			rows.Close()
			return err
		}
		st.Temperature, st.TopP = temp, topP
		st.Timeout = time.Duration(timeoutS) * time.Second
		models = append(models, m)
	}
	rows.Close()
	var plans []Plan
	if err := s.db.Conn(ctx).Raw(`SELECT id, name, rank, price_poisha, period, monthly_credits_mc, entitlements FROM app.plans WHERE active ORDER BY rank`).Scan(&plans).Error; err != nil {
		return err
	}
	var products []Product
	if err := s.db.Conn(ctx).Raw(`SELECT id, kind, price_poisha, credits_mc FROM app.products WHERE active ORDER BY price_poisha`).Scan(&products).Error; err != nil {
		return err
	}
	type defRow struct{ Modality, ModelID string }
	var defs []defRow
	if err := s.db.Conn(ctx).Raw(`SELECT modality, model_id FROM app.modality_defaults`).Scan(&defs).Error; err != nil {
		return err
	}
	defaults := map[string]string{}
	for _, d := range defs {
		defaults[d.Modality] = d.ModelID
	}
	var cats []Category
	if err := s.db.Conn(ctx).Raw(`SELECT id, name, system_prompt AS prompt FROM app.prompt_categories WHERE active ORDER BY sort, name`).Scan(&cats).Error; err != nil {
		return err
	}
	s.mu.Lock()
	s.models, s.plans, s.products, s.defaults, s.cats, s.at = models, plans, products, defaults, cats, time.Now()
	s.mu.Unlock()
	return nil
}

// Invalidate drops the cache so admin edits show up on the next read (other instances within 30 s).
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.at = time.Time{}
	s.mu.Unlock()
}

func (s *Service) Models(ctx context.Context) ([]Model, error) {
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.models, nil
}

func (s *Service) Model(ctx context.Context, id string) (Model, error) {
	ms, err := s.Models(ctx)
	if err != nil {
		return Model{}, err
	}
	for _, m := range ms {
		if m.ID == id {
			return m, nil
		}
	}
	return Model{}, apperr.New(apperr.Validation, "unknown model", map[string]any{"model_id": id})
}

// ModelsFor lists the enabled models assigned to a modality ("" = all).
func (s *Service) ModelsFor(ctx context.Context, modality string) ([]Model, error) {
	ms, err := s.Models(ctx)
	if err != nil || modality == "" {
		return ms, err
	}
	out := make([]Model, 0, len(ms))
	for _, m := range ms {
		if m.Serves(modality) {
			out = append(out, m)
		}
	}
	return out, nil
}

// Defaults maps each modality to its default model id (only enabled models assigned to it).
func (s *Service) Defaults(ctx context.Context) (map[string]string, error) {
	ms, err := s.Models(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]string{}
	for mod, id := range s.defaults {
		for _, m := range ms {
			if m.ID == id && m.Serves(mod) {
				out[mod] = id
			}
		}
	}
	return out, nil
}

// Categories lists the active prompt categories, "general" first.
func (s *Service) Categories(ctx context.Context) ([]Category, error) {
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cats, nil
}

// SystemPrompt joins the general prompt with the category's (either may be off or missing).
func (s *Service) SystemPrompt(ctx context.Context, categoryID string) (string, error) {
	cats, err := s.Categories(ctx)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, id := range []string{GeneralCategory, categoryID} {
		for _, c := range cats {
			if c.ID == id && id != "" && strings.TrimSpace(c.Prompt) != "" && !slices.Contains(parts, c.Prompt) {
				parts = append(parts, strings.TrimSpace(c.Prompt))
			}
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

// Category validates a category id for use on a conversation ("" is allowed: general only).
func (s *Service) Category(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	cats, err := s.Categories(ctx)
	if err != nil {
		return err
	}
	for _, c := range cats {
		if c.ID == id {
			return nil
		}
	}
	return apperr.New(apperr.Validation, "unknown category", map[string]any{"category_id": id})
}

func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.plans, nil
}

func (s *Service) Plan(ctx context.Context, id string) (Plan, error) {
	ps, err := s.Plans(ctx)
	if err != nil {
		return Plan{}, err
	}
	for _, p := range ps {
		if p.ID == id {
			return p, nil
		}
	}
	return Plan{}, apperr.New(apperr.NotFound, "unknown plan")
}

func (s *Service) Product(ctx context.Context, id string) (Product, error) {
	if err := s.load(ctx); err != nil {
		return Product{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.products {
		if p.ID == id {
			return p, nil
		}
	}
	return Product{}, apperr.New(apperr.NotFound, "unknown product")
}

// EstimateTokens is the coarse pre-send estimate (≈4 chars per token, +overhead per message).
func EstimateTokens(text string) int { return len([]rune(text))/4 + 4 }

func (s *Service) Register(pub, authed *gin.RouterGroup) {
	// ?modality=text|image|video filters; defaults are what the apps preselect (backend decides).
	pub.GET("/models", httpx.Handle(func(c *gin.Context) (any, error) {
		ms, err := s.ModelsFor(c.Request.Context(), c.Query("modality"))
		if err != nil {
			return nil, err
		}
		defs, err := s.Defaults(c.Request.Context())
		return gin.H{"items": ms, "defaults": defs}, err
	}))
	pub.GET("/prompt-categories", httpx.Handle(func(c *gin.Context) (any, error) {
		cats, err := s.Categories(c.Request.Context())
		if err != nil {
			return nil, err
		}
		out := make([]Category, 0, len(cats))
		for _, x := range cats {
			if x.ID != GeneralCategory {
				out = append(out, x)
			}
		}
		return gin.H{"items": out}, nil
	}))
	pub.GET("/plans", httpx.Handle(func(c *gin.Context) (any, error) {
		ps, err := s.Plans(c.Request.Context())
		return gin.H{"items": ps}, err
	}))
	pub.GET("/products", httpx.Handle(func(c *gin.Context) (any, error) {
		if err := s.load(c.Request.Context()); err != nil {
			return nil, err
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		return gin.H{"items": s.products, "min_topup_poisha": MinTopupPoisha, "custom_credits_per_taka_mc": CustomCreditsPerTakaMC}, nil
	}))
	authed.POST("/estimate", httpx.Handle(func(c *gin.Context) (any, error) {
		var req struct {
			ModelID     string `json:"model_id"`
			InputTokens int    `json:"input_tokens"`
		}
		if !httpx.Bind(c, &req) {
			return nil, httpx.ErrHandled
		}
		m, err := s.Model(c.Request.Context(), req.ModelID)
		if err != nil {
			return nil, err
		}
		// min: a short reply (~150 tokens); max: a full-length reply.
		return gin.H{"min_mc": m.Price.Cost(req.InputTokens, 150), "max_mc": m.Price.Cost(req.InputTokens, m.MaxOutput)}, nil
	}))
}
