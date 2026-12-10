package chat

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/entitlement"
	"tthoron/backend/internal/modules/gateway"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/pkg/principal"
	"tthoron/backend/internal/platform/httpx"
)

const (
	minOutputTokens = 256              // below this a reply is not worth sending (00 §6.3)
	maxRunDuration  = 10 * time.Minute // ceiling; each model's timeout (admin, 10–600 s) applies within it
	contextMessages = 40
)

type sendReq struct {
	Content  string     `json:"content"`
	ModelID  string     `json:"model_id"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
}

type prepared struct {
	p         principal.Principal
	conv      Conversation
	model     catalog.Model
	ent       entitlement.Set
	genID     uuid.UUID
	userMsg   uuid.UUID
	asstMsg   uuid.UUID
	holdID    uuid.UUID
	holdMC    int64
	maxOut    int
	messages  []gateway.Message
	emergency bool
	health    bool
	slotID    string
}

func (s *Service) handleSend(c *gin.Context) {
	ctx := c.Request.Context()
	p := httpx.P(c)
	convID, err := httpx.ParamUUID(c, "id")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	var req sendReq
	if !httpx.Bind(c, &req) {
		return
	}
	idem := c.GetHeader("Idempotency-Key")
	if idem == "" || len(idem) > 100 {
		httpx.Fail(c, apperr.New(apperr.Validation, "Idempotency-Key header is required"))
		return
	}
	// A replayed send reattaches to the same generation instead of re-running it (03 §3).
	idemKey := "idem:gen:" + p.UserID.String() + ":" + idem
	if prev, ok, _ := s.rdb.Get(ctx, idemKey); ok {
		if gid, err := uuid.Parse(prev); err == nil {
			s.stream(c, gid, 0)
			return
		}
	}

	pr, err := s.prepare(ctx, p, convID, req)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.rdb.Set(ctx, idemKey, pr.genID.String(), 24*time.Hour)

	// The generation outlives the HTTP request: a dropped connection can reattach (01 §2.3).
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout(pr.model))
	r := s.hub.start(pr.genID, p.UserID, cancel)
	r.emit("meta", gin.H{"generation_id": pr.genID, "message_id": pr.asstMsg, "user_message_id": pr.userMsg,
		"conversation_id": convID, "model_id": pr.model.ID, "hold_mc": pr.holdMC, "fallback_from": nil, "lane": 0})
	go s.execute(runCtx, cancel, r, pr)
	s.stream(c, pr.genID, 0)
}

// prepare validates, reserves credits and persists the turn. Nothing is charged if it fails.
func (s *Service) prepare(ctx context.Context, p principal.Principal, convID uuid.UUID, req sendReq) (prepared, error) {
	pr := prepared{p: p}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" || utf8.RuneCountInString(req.Content) > 100_000 {
		return pr, apperr.New(apperr.Validation, "message must be 1–100,000 characters")
	}
	conv, err := s.get(ctx, p.UserID, convID)
	if err != nil {
		return pr, err
	}
	pr.conv = conv
	// Model: the request's, else the conversation's, else the backend default for text.
	if req.ModelID == "" && conv.ModelID != nil {
		req.ModelID = *conv.ModelID
	}
	if req.ModelID == "" {
		defs, err := s.cat.Defaults(ctx)
		if err != nil {
			return pr, err
		}
		if req.ModelID = defs["text"]; req.ModelID == "" {
			return pr, apperr.New(apperr.ProviderDown, "No text model is available right now.")
		}
	}
	if pr.model, err = s.cat.Model(ctx, req.ModelID); err != nil {
		return pr, err
	}
	if !pr.model.Serves("text") {
		return pr, apperr.New(apperr.Validation, "This model isn't available for chat.", map[string]any{"model_id": pr.model.ID})
	}
	if pr.ent, err = s.ent.For(ctx, p.WorkspaceID, p.RiskTier); err != nil {
		return pr, err
	}
	if !pr.ent.Features.Text {
		return pr, apperr.New(apperr.PlanFeature, "Text generation isn't included in your plan.")
	}
	if err := pr.ent.AllowsModel(pr.model); err != nil {
		return pr, err
	}
	if ok, ttl, err := s.rdb.Allow(ctx, "gen:"+p.UserID.String(), pr.ent.RPM, time.Minute); err != nil {
		return pr, apperr.Wrap(err, "rate limit")
	} else if !ok {
		return pr, apperr.New(apperr.RateLimited, "You're sending messages too fast.", map[string]any{"retry_after_s": int(ttl.Seconds()) + 1, "limit": "rpm"})
	}

	// Context: the head branch (or the requested parent), newest contextMessages turns.
	parent := conv.HeadMessageID
	if req.ParentID != nil {
		parent = req.ParentID
	}
	history, err := s.path(ctx, convID, parent, contextMessages)
	if err != nil {
		return pr, err
	}
	pr.emergency = isEmergency(req.Content)
	pr.health = isHealth(req.Content)
	// System prompt: the admin-managed "general" prompt plus the conversation's category prompt.
	cat := ""
	if conv.CategoryID != nil {
		cat = *conv.CategoryID
	}
	sys, err := s.cat.SystemPrompt(ctx, cat)
	if err != nil {
		return pr, err
	}
	if pr.health {
		sys += "\n\n" + healthSystemPrompt
	}
	if sys = strings.TrimSpace(sys); sys != "" {
		pr.messages = append(pr.messages, gateway.Message{Role: "system", Content: sys})
	}
	for _, m := range history {
		if m.Status == "complete" && (m.Role == "user" || m.Role == "assistant") && m.Content != "" {
			pr.messages = append(pr.messages, gateway.Message{Role: m.Role, Content: m.Content})
		}
	}
	pr.messages = append(pr.messages, gateway.Message{Role: "user", Content: req.Content})
	inTok := 0
	for _, m := range pr.messages {
		inTok += catalog.EstimateTokens(m.Content)
	}
	if inTok > pr.ent.MaxInputTokens || inTok > pr.model.ContextWindow-minOutputTokens {
		return pr, apperr.New(apperr.PlanLimit, "This conversation is too long for your plan. Start a new thread or upgrade.",
			map[string]any{"limit": "max_input_tokens", "max": pr.ent.MaxInputTokens, "estimated": inTok})
	}

	pr.slotID = ids.New().String()
	ok, err := s.rdb.AcquireSlot(ctx, p.UserID.String(), pr.slotID, pr.ent.Concurrency, runTimeout(pr.model)+time.Minute)
	if err != nil {
		return pr, apperr.Wrap(err, "slot")
	}
	if !ok {
		return pr, apperr.New(apperr.PlanLimit, "Wait for your current reply to finish.", map[string]any{"limit": "concurrency", "max": pr.ent.Concurrency})
	}
	release := true
	defer func() {
		if release {
			s.rdb.ReleaseSlot(ctx, p.UserID.String(), pr.slotID)
		}
	}()

	if err := s.crd.EnsureDaily(ctx, p.WorkspaceID, pr.ent.DailyAllowanceMC); err != nil {
		return pr, err
	}
	pr.genID, pr.userMsg, pr.asstMsg = ids.New(), ids.New(), ids.New()
	pr.maxOut = min(pr.model.MaxOutput, 4096)
	estimate := pr.model.Price.Cost(inTok, pr.maxOut)
	minimum := pr.model.Price.Cost(inTok, minOutputTokens)
	hold, err := s.crd.Reserve(ctx, p.WorkspaceID, pr.genID, estimate, minimum, pr.model.Price.ID, runTimeout(pr.model)+5*time.Minute)
	if err != nil {
		return pr, err
	}
	pr.holdID, pr.holdMC = hold.ID, hold.AmountMC
	if hold.AmountMC < estimate && pr.model.Price.OutMCPer1k > 0 { // fit max_output_tokens to the balance
		inCost := pr.model.Price.Cost(inTok, 0)
		pr.maxOut = max(minOutputTokens, int((hold.AmountMC-inCost)*1000/pr.model.Price.OutMCPer1k))
	}

	err = s.db.WithTx(ctx, func(ctx context.Context) error {
		c := s.db.Conn(ctx)
		if err := c.Exec(`INSERT INTO app.messages (id, conversation_id, parent_id, role, content, status) VALUES (?, ?, ?, 'user', ?, 'complete')`,
			pr.userMsg, convID, parent, req.Content).Error; err != nil {
			return err
		}
		if err := c.Exec(`INSERT INTO app.messages (id, conversation_id, parent_id, role, model_id, status, generation_id) VALUES (?, ?, ?, 'assistant', ?, 'streaming', ?)`,
			pr.asstMsg, convID, pr.userMsg, pr.model.ID, pr.genID).Error; err != nil {
			return err
		}
		if err := c.Exec(`INSERT INTO app.generations (id, workspace_id, user_id, conversation_id, message_id, kind, model_id, status, hold_id)
			VALUES (?, ?, ?, ?, ?, 'chat', ?, 'running', ?)`, pr.genID, p.WorkspaceID, p.UserID, convID, pr.asstMsg, pr.model.ID, pr.holdID).Error; err != nil {
			return err
		}
		title := conv.Title
		if title == "" {
			title = autoTitle(req.Content)
		}
		return c.Exec(`UPDATE app.conversations SET head_message_id = ?, model_id = ?, title = ?, last_message_at = now() WHERE id = ?`,
			pr.asstMsg, pr.model.ID, title, convID).Error
	})
	if err != nil {
		_ = s.crd.Release(context.WithoutCancel(ctx), p.WorkspaceID, pr.holdID)
		return pr, err
	}
	release = false // the slot is released when execute finishes
	return pr, nil
}

func autoTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 60 {
		s = string([]rune(s)[:60]) + "…"
	}
	return s
}

// execute streams from the upstream, then settles exactly once.
func (s *Service) execute(ctx context.Context, cancel context.CancelFunc, r *run, pr prepared) {
	defer cancel()
	defer s.rdb.ReleaseSlot(context.Background(), pr.p.UserID.String(), pr.slotID)
	defer s.hub.finish(pr.genID, r)
	start := time.Now()
	var text strings.Builder
	var usage gateway.Usage
	var firstToken time.Time
	status, errCode := "complete", ""

	if pr.emergency {
		// Fixed response, no provider call, zero charge (00 §3 guardrails).
		text.WriteString(emergencyReply)
		r.emit("delta", gin.H{"t": emergencyReply})
		usage.Provider = "policy"
	} else {
		// An empty reply (no error, no text) is retried up to the model's empty_retries. Nothing was
		// delivered, so retries are invisible to the user and free.
		for attempt := 0; ; attempt++ {
			status, errCode = "complete", ""
			ch, err := s.gw.Stream(ctx, s.gatewayRequest(pr))
			if err != nil {
				status, errCode = "failed", codeOf(err)
			} else {
				for chunk := range ch {
					switch {
					case chunk.Err != nil:
						status, errCode = "interrupted", codeOf(chunk.Err)
					case chunk.Usage != nil:
						usage = *chunk.Usage
					default:
						if firstToken.IsZero() {
							firstToken = time.Now()
						}
						text.WriteString(chunk.Text)
						r.emit("delta", gin.H{"t": chunk.Text})
					}
				}
				if ctx.Err() != nil && status == "complete" {
					status = "cancelled"
					if errors.Is(ctx.Err(), context.DeadlineExceeded) {
						status = "interrupted"
					}
				}
			}
			if status != "complete" || strings.TrimSpace(text.String()) != "" || attempt >= pr.model.Settings.EmptyRetries || ctx.Err() != nil {
				break
			}
			s.log.Warn("empty reply, retrying", "generation_id", pr.genID, "model_id", pr.model.ID, "attempt", attempt+1)
			text.Reset()
		}
		if status == "complete" && strings.TrimSpace(text.String()) == "" {
			status, errCode = "failed", string(apperr.ProviderDown)
		}
		if pr.health && text.Len() > 0 && status == "complete" {
			text.WriteString(healthNotice)
			r.emit("delta", gin.H{"t": healthNotice})
		}
	}

	// Charge rules (00 §6.5): failure before the first token or a policy reply = 0; cancel = delivered
	// tokens; provider error mid-stream with < 20 tokens delivered = full refund.
	out := usage.OutTokens
	if out == 0 {
		out = catalog.EstimateTokens(text.String()) - 4
	}
	in := usage.InTokens
	if in == 0 {
		for _, m := range pr.messages {
			in += catalog.EstimateTokens(m.Content)
		}
	}
	var actual int64
	switch {
	case pr.emergency, text.Len() == 0, status == "interrupted" && out < 20:
		actual = 0
	default:
		actual = pr.model.Price.Cost(in, max(out, 0))
	}
	bg := context.Background()
	charged, err := s.crd.Settle(bg, pr.p.WorkspaceID, pr.holdID, actual, pr.model.DisplayName+" reply")
	if err != nil {
		// The hold stays active; the sweeper releases it. Never lose a settle silently.
		s.log.Error("settle failed", "generation_id", pr.genID, "err", err)
	}
	msgStatus := status
	if status == "failed" && text.Len() == 0 {
		msgStatus = "failed"
	}
	db := s.db.Conn(bg)
	db.Exec(`UPDATE app.messages SET content = ?, status = ?, in_tokens = ?, out_tokens = ?, credits_mc = ? WHERE id = ?`,
		text.String(), msgStatus, in, out, charged, pr.asstMsg)
	var ttft *int
	if !firstToken.IsZero() {
		v := int(firstToken.Sub(start).Milliseconds())
		ttft = &v
	}
	db.Exec(`UPDATE app.generations SET status = ?, error_code = NULLIF(?, ''), first_token_at = ?, finished_at = now() WHERE id = ?`,
		status, errCode, nullTime(firstToken), pr.genID)
	db.Exec(`INSERT INTO app.usage_events (id, occurred_at, workspace_id, user_id, generation_id, model_id, provider, mode, in_tokens, out_tokens,
		credits_mc, provider_cost_usd_micros, ttft_ms, latency_ms, status) VALUES (?, now(), ?, ?, ?, ?, ?, 'chat', ?, ?, ?, ?, ?, ?, ?)`,
		ids.New(), pr.p.WorkspaceID, pr.p.UserID, pr.genID, pr.model.ID, usage.Provider, in, out, charged, usage.CostUSDMicros, ttft,
		int(time.Since(start).Milliseconds()), status)

	if errCode != "" {
		r.emit("error", gin.H{"code": errCode, "retryable": errCode == string(apperr.ProviderDown) || errCode == string(apperr.Overloaded)})
	}
	r.emit("usage", gin.H{"in": in, "out": out, "credits_mc": charged, "provider": usage.Provider})
	r.emit("done", gin.H{"status": status})
}

// runTimeout is the model's admin-set timeout, capped by maxRunDuration.
func runTimeout(m catalog.Model) time.Duration {
	if t := m.Settings.Timeout; t > 0 && t < maxRunDuration {
		return t
	}
	return maxRunDuration
}

func (s *Service) gatewayRequest(pr prepared) gateway.Request {
	st := pr.model.Settings
	return gateway.Request{Upstream: pr.model.ProviderID, ProviderModelID: pr.model.ProviderModelID,
		Messages: pr.messages, MaxTokens: pr.maxOut, AllowedUpstream: pr.ent.Upstreams,
		BaseURL: st.BaseURL, KeyEnv: st.KeyEnv, Temperature: st.Temperature, TopP: st.TopP, TopK: st.TopK,
		ReasoningEffort: st.ReasoningEffort}
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func codeOf(err error) string {
	if e, ok := apperr.As(err); ok {
		return string(e.Code)
	}
	return string(apperr.ProviderDown)
}

// stream writes a generation's events as SSE, replaying from lastID, with 15 s heartbeats.
func (s *Service) stream(c *gin.Context, genID uuid.UUID, lastID int) {
	r := s.hub.get(genID)
	if r == nil || r.userID != httpx.P(c).UserID {
		httpx.Fail(c, apperr.New(apperr.NotFound, "generation not found or already finished"))
		return
	}
	sse, err := httpx.StartSSE(c)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	backlog, live := r.subscribe(lastID)
	for _, ev := range backlog {
		if sse.Event(ev.ID, ev.Name, ev.Data) != nil {
			return
		}
	}
	if live == nil {
		return
	}
	defer r.unsubscribe(live)
	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case ev, ok := <-live:
			if !ok {
				return
			}
			if sse.Event(ev.ID, ev.Name, ev.Data) != nil {
				return
			}
		case <-hb.C:
			if sse.Heartbeat() != nil {
				return
			}
		case <-c.Request.Context().Done():
			return // client left; the generation keeps running and settles
		}
	}
}

func (s *Service) handleReattach(c *gin.Context) {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	last, _ := strconv.Atoi(c.GetHeader("Last-Event-ID"))
	s.stream(c, id, max(0, last))
}

func (s *Service) handleCancel(c *gin.Context) {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	r := s.hub.get(id)
	if r == nil || r.userID != httpx.P(c).UserID {
		httpx.Fail(c, apperr.New(apperr.NotFound, "not found"))
		return
	}
	r.cancel()
	c.Status(http.StatusAccepted)
}
