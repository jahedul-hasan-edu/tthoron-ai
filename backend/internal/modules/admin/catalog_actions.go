package admin

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/secretbox"
)

// opt is a JSON field that distinguishes "absent" (leave as is) from null (clear) and a value.
type opt[T any] struct {
	Set bool
	V   *T
}

func (o *opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.V = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.V = &v
	return nil
}

// MarshalJSON writes the value or null; with `omitzero`, an absent field stays absent when the
// payload is stored for the audit log / approval and decoded again.
func (o opt[T]) MarshalJSON() ([]byte, error) { return json.Marshal(o.V) }

func (o opt[T]) IsZero() bool { return !o.Set }

// arg returns (set, value) for `CASE WHEN ? THEN ? ELSE col END`.
func (o opt[T]) arg() (bool, any) {
	if o.V == nil {
		return o.Set, nil
	}
	return o.Set, *o.V
}

// ModelSettingsP are the runtime knobs shared by create and update.
type ModelSettingsP struct {
	ProviderModelID *string          `json:"provider_model_id,omitempty"`
	Modes           *[]string        `json:"modes,omitempty"`
	CostType        *string          `json:"cost_type,omitempty"`
	EmptyRetries    *int             `json:"empty_retries,omitempty"`
	TimeoutS        *int             `json:"timeout_s,omitempty"`
	BaseURL         *string          `json:"base_url,omitempty"`
	Temperature     opt[float64]     `json:"temperature,omitzero"`
	TopP            opt[float64]     `json:"top_p,omitzero"`
	TopK            opt[int]         `json:"top_k,omitzero"`
	ReasoningEffort opt[string]      `json:"reasoning_effort,omitzero"`
	Capabilities    *json.RawMessage `json:"capabilities,omitempty"`
}

type (
	ModelCreateP struct {
		ModelID       string `json:"model_id"`
		ProviderID    string `json:"provider_id"`
		DisplayName   string `json:"display_name"`
		Description   string `json:"description"`
		Tier          string `json:"tier"`
		ContextWindow int    `json:"context_window"`
		MaxOutput     int    `json:"max_output"`
		Sort          int    `json:"sort"`
		ModelSettingsP
	}
	AssignP struct {
		Modality string `json:"modality"`
		ModelID  string `json:"model_id"`
	}
	ProviderP struct {
		ProviderID string `json:"provider_id"`
		Create     bool   `json:"create"`
		Name       string `json:"name"`
		BaseURL    string `json:"base_url"`
		// APIKey is the plaintext key as typed in the console. The HTTP handler seals it into
		// APIKeyEnc and clears it before the action is submitted, so plaintext never reaches the
		// payload, the approvals table or the audit log.
		APIKey      string `json:"api_key,omitempty"`
		APIKeyEnc   []byte `json:"api_key_enc,omitempty"`   // sealed (secretbox, label provider:<id>); audit-redacted
		ClearAPIKey bool   `json:"clear_api_key,omitempty"` // drop the stored key (the provider stops working)
	}
	PromptP struct {
		CategoryID   string `json:"category_id"`
		Create       bool   `json:"create"`
		Name         string `json:"name"`
		SystemPrompt string `json:"system_prompt"`
		Active       bool   `json:"active"`
		Sort         int    `json:"sort"`
	}
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	catRe    = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)
	modes    = []string{"text", "image", "video"}
	efforts  = []string{"none", "minimal", "low", "medium", "high"}
	tiers    = []string{"lite", "standard", "frontier"}
	costs    = []string{"low", "medium", "high"}
	errField = func(msg string) error { return apperr.New(apperr.Validation, msg) }
)

func validURL(u string) bool {
	if u == "" {
		return true
	}
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != ""
}

func (p ModelSettingsP) validate() error {
	switch {
	case p.ProviderModelID != nil && strings.TrimSpace(*p.ProviderModelID) == "":
		return errField("provider model ID is required")
	case p.Modes != nil && (len(*p.Modes) == 0 || slices.ContainsFunc(*p.Modes, func(m string) bool { return !slices.Contains(modes, m) })):
		return errField("modes must be one or more of text, image, video")
	case p.CostType != nil && !slices.Contains(costs, *p.CostType):
		return errField("cost type must be low, medium or high")
	case p.EmptyRetries != nil && (*p.EmptyRetries < 0 || *p.EmptyRetries > 5):
		return errField("empty retries must be 0–5")
	case p.TimeoutS != nil && (*p.TimeoutS < 10 || *p.TimeoutS > 600):
		return errField("timeout must be 10–600 seconds")
	case p.BaseURL != nil && !validURL(*p.BaseURL):
		return errField("base URL must be an http(s) URL")
	case p.Temperature.V != nil && (*p.Temperature.V < 0 || *p.Temperature.V > 2):
		return errField("temperature must be 0–2")
	case p.TopP.V != nil && (*p.TopP.V <= 0 || *p.TopP.V > 1):
		return errField("top p must be above 0 and at most 1")
	case p.TopK.V != nil && *p.TopK.V <= 0:
		return errField("top k must be a positive whole number")
	case p.ReasoningEffort.V != nil && !slices.Contains(efforts, *p.ReasoningEffort.V):
		return errField("reasoning effort must be none, minimal, low, medium or high")
	}
	return nil
}

// apply updates the settings columns of one model (absent fields are left alone).
func (s *Service) applySettings(ctx context.Context, id string, p ModelSettingsP) error {
	var mds any
	if p.Modes != nil {
		mds = "{" + strings.Join(*p.Modes, ",") + "}"
	}
	tS, tV := p.Temperature.arg()
	pS, pV := p.TopP.arg()
	kS, kV := p.TopK.arg()
	rS, rV := p.ReasoningEffort.arg()
	var caps any
	if p.Capabilities != nil {
		caps = string(*p.Capabilities)
	}
	return s.exec(ctx, `UPDATE app.models SET
		provider_model_id = COALESCE(?, provider_model_id), modes = COALESCE(CAST(? AS text[]), modes),
		cost_type = COALESCE(?, cost_type), empty_retries = COALESCE(?, empty_retries), timeout_s = COALESCE(?, timeout_s),
		base_url = COALESCE(?, base_url), capabilities = COALESCE(CAST(? AS jsonb), capabilities),
		temperature = CASE WHEN ? THEN CAST(? AS numeric) ELSE temperature END,
		top_p = CASE WHEN ? THEN CAST(? AS numeric) ELSE top_p END,
		top_k = CASE WHEN ? THEN CAST(? AS int) ELSE top_k END,
		reasoning_effort = CASE WHEN ? THEN CAST(? AS text) ELSE reasoning_effort END
		WHERE id = ?`,
		p.ProviderModelID, mds, p.CostType, p.EmptyRetries, p.TimeoutS, p.BaseURL, caps,
		tS, tV, pS, pV, kS, kV, rS, rV, id)
}

func (s *Service) catalogActions(m map[string]action) {
	m["models.create"] = action{Perm: PermCatalogWrite,
		Target: target("model", func(p ModelCreateP) string { return p.ModelID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ModelCreateP](raw)
			if err != nil {
				return nil, err
			}
			switch {
			case !slugRe.MatchString(p.ModelID):
				return nil, errField("model ID: 2–64 lowercase letters, digits, dot, dash or underscore")
			case strings.TrimSpace(p.DisplayName) == "":
				return nil, errField("model name is required")
			case p.ProviderModelID == nil:
				return nil, errField("provider model ID is required")
			case !slices.Contains(tiers, p.Tier):
				return nil, errField("tier must be lite, standard or frontier")
			case p.ContextWindow < 1000 || p.MaxOutput < 256 || p.MaxOutput > p.ContextWindow:
				return nil, errField("context window must be ≥ 1,000 and max output 256 – context window")
			}
			if err := p.ModelSettingsP.validate(); err != nil {
				return nil, err
			}
			var n int64
			s.db.Conn(ctx).Raw(`SELECT count(*) FROM app.providers WHERE id = ?`, p.ProviderID).Scan(&n)
			if n == 0 {
				return nil, errField("unknown provider")
			}
			// New models start disabled: they appear in the apps once a price is published and an admin enables them.
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.models (id, provider_id, provider_model_id, display_name, description, tier,
				context_window, max_output, sort, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'disabled')`,
				p.ModelID, p.ProviderID, *p.ProviderModelID, strings.TrimSpace(p.DisplayName), p.Description, p.Tier,
				p.ContextWindow, p.MaxOutput, p.Sort).Error; err != nil {
				if strings.Contains(err.Error(), "duplicate key") {
					return nil, errField("a model with this ID already exists")
				}
				return nil, err
			}
			return nil, s.applySettings(ctx, p.ModelID, p.ModelSettingsP)
		}}

	m["models.assign"] = action{Perm: PermCatalogWrite,
		Target: target("modality", func(p AssignP) string { return p.Modality }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[AssignP](raw)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(modes, p.Modality) {
				return nil, errField("modality must be text, image or video")
			}
			if p.ModelID == "" {
				return nil, s.db.Conn(ctx).Exec(`DELETE FROM app.modality_defaults WHERE modality = ?`, p.Modality).Error
			}
			var serves bool
			s.db.Conn(ctx).Raw(`SELECT ? = ANY(modes) FROM app.models WHERE id = ?`, p.Modality, p.ModelID).Scan(&serves)
			if !serves {
				return nil, errField("that model isn't assigned to " + p.Modality + "; add the modality to the model first")
			}
			return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.modality_defaults (modality, model_id) VALUES (?, ?)
				ON CONFLICT (modality) DO UPDATE SET model_id = EXCLUDED.model_id, updated_at = now()`, p.Modality, p.ModelID).Error
		}}

	m["providers.upsert"] = action{Perm: PermCatalogWrite,
		Target: target("provider", func(p ProviderP) string { return p.ProviderID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[ProviderP](raw)
			if err != nil {
				return nil, err
			}
			switch {
			case !slugRe.MatchString(p.ProviderID):
				return nil, errField("provider ID: 2–64 lowercase letters, digits, dot, dash or underscore")
			case strings.TrimSpace(p.Name) == "":
				return nil, errField("provider name is required")
			case p.BaseURL == "" || !validURL(p.BaseURL):
				return nil, errField("base URL is required and must be an http(s) URL")
			case p.APIKey != "": // defence in depth: only sealed keys may be stored
				return nil, apperr.New(apperr.Internal, "provider key was not sealed")
			}
			if len(p.APIKeyEnc) > 0 { // reject anything that is not a key sealed for this provider
				if _, err := s.keys.Open(p.APIKeyEnc, secretbox.ProviderLabel(p.ProviderID)); err != nil {
					return nil, errField("API key could not be stored, enter it again")
				}
			}
			enc := any(nil)
			if len(p.APIKeyEnc) > 0 {
				enc = p.APIKeyEnc
			}
			if p.Create {
				return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.providers (id, name, base_url, api_key_enc) VALUES (?, ?, ?, ?)`,
					p.ProviderID, strings.TrimSpace(p.Name), p.BaseURL, enc).Error
			}
			q, args := `UPDATE app.providers SET name = ?, base_url = ?`, []any{strings.TrimSpace(p.Name), p.BaseURL}
			switch {
			case enc != nil:
				q, args = q+`, api_key_enc = ?`, append(args, enc)
			case p.ClearAPIKey:
				q += `, api_key_enc = NULL`
			}
			return nil, s.exec(ctx, q+` WHERE id = ?`, append(args, p.ProviderID)...)
		}, Secret: []string{"api_key_enc"}}

	m["prompts.upsert"] = action{Perm: PermCatalogWrite,
		Target: target("prompt_category", func(p PromptP) string { return p.CategoryID }),
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[PromptP](raw)
			if err != nil {
				return nil, err
			}
			p.Name, p.SystemPrompt = strings.TrimSpace(p.Name), strings.TrimSpace(p.SystemPrompt)
			switch {
			case !catRe.MatchString(p.CategoryID):
				return nil, errField("category ID: 2–40 lowercase letters, digits or underscores")
			case p.Name == "" || len([]rune(p.Name)) > 60:
				return nil, errField("category name must be 1–60 characters")
			case p.SystemPrompt == "" || len([]rune(p.SystemPrompt)) > 8000:
				return nil, errField("system prompt must be 1–8,000 characters")
			}
			if p.Create {
				return nil, s.db.Conn(ctx).Exec(`INSERT INTO app.prompt_categories (id, name, system_prompt, active, sort) VALUES (?, ?, ?, ?, ?)`,
					p.CategoryID, p.Name, p.SystemPrompt, p.Active, p.Sort).Error
			}
			return nil, s.exec(ctx, `UPDATE app.prompt_categories SET name = ?, system_prompt = ?, active = ?, sort = ?, updated_at = now() WHERE id = ?`,
				p.Name, p.SystemPrompt, p.Active, p.Sort, p.CategoryID)
		}}
}

// ── reads ──

func (s *Service) modalityDefaults(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		Modality string `json:"modality"`
		ModelID  string `json:"model_id"`
	}
	rows, err := list[row](c.Request.Context(), s.db, `SELECT modality, model_id FROM app.modality_defaults ORDER BY modality`)
	return gin.H{"items": rows}, err
}

func (s *Service) prompts(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		SystemPrompt  string `json:"system_prompt"`
		Active        bool   `json:"active"`
		Sort          int    `json:"sort"`
		Conversations int    `json:"conversations"`
	}
	return runList[row](c, s.db, listing{from: `SELECT p.id, p.name, p.system_prompt, p.active, p.sort,
		(SELECT count(*) FROM app.conversations c WHERE c.category_id = p.id) AS conversations
		FROM app.prompt_categories p`, idText: true, sort: "sort", asc: true, cols: []col{
		txt("id").searchable(), txt("name").searchable(), txt("system_prompt").searchable().noSort(), boo("active"), num("sort"), num("conversations"),
	}})
}

// sealProviderKey runs in the HTTP handler, before submit: it seals a typed API key for this provider
// and clears the plaintext, so only ciphertext can enter the action payload. A ciphertext sent by the
// client is ignored: only the server seals.
func (s *Service) sealProviderKey(p *ProviderP) error {
	p.APIKeyEnc = nil
	k := strings.TrimSpace(p.APIKey)
	p.APIKey = ""
	if k == "" {
		return nil
	}
	if len(k) < 8 || len(k) > 4096 || strings.ContainsFunc(k, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return errField("API key: 8–4096 characters, no spaces or line breaks")
	}
	if s.keys == nil {
		return errField("Storing API keys is off on this server: set providers.keys_key in APP_CONFIG (go run ./cmd/keygen) and restart the API")
	}
	enc, err := s.keys.Seal([]byte(k), secretbox.ProviderLabel(p.ProviderID))
	if err != nil {
		return err
	}
	p.APIKeyEnc, p.ClearAPIKey = enc, false
	return nil
}
