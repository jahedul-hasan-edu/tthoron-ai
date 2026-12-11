package admin

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Read models for the console. Message and prompt content is never selected (SPEC §8):
// conversations appear only as counts, models and credits. PII is masked unless revealed.

func (s *Service) overview(c *gin.Context, _ *Actor) (any, error) {
	ctx := c.Request.Context()
	var k struct {
		Users, NewUsers7d, ActiveUsers7d                      int64
		Revenue30dPoisha, Fees30dPoisha, Payments30d          int64
		Issued30dMC, Consumed30dMC                            int64
		Gens24h, Failed24h, PendingApprovals, FailedApprovals int64
	}
	err := s.db.Conn(ctx).Raw(`SELECT
		(SELECT count(*) FROM app.users WHERE status <> 'deleted') AS users,
		(SELECT count(*) FROM app.users WHERE created_at > now() - interval '7 days') AS new_users7d,
		(SELECT count(DISTINCT user_id) FROM app.generations WHERE started_at > now() - interval '7 days') AS active_users7d,
		(SELECT COALESCE(SUM(amount_poisha - refunded_poisha),0) FROM app.payment_intents WHERE status IN ('succeeded','partially_refunded') AND updated_at > now() - interval '30 days') AS revenue30d_poisha,
		(SELECT COALESCE(SUM(gateway_fee_poisha),0) FROM app.payment_intents WHERE status = 'succeeded' AND updated_at > now() - interval '30 days') AS fees30d_poisha,
		(SELECT count(*) FROM app.payment_intents WHERE status = 'succeeded' AND updated_at > now() - interval '30 days') AS payments30d,
		(SELECT COALESCE(SUM(amount_mc),0) FROM app.credit_ledger WHERE kind IN ('grant','adjust') AND amount_mc > 0 AND created_at > now() - interval '30 days') AS issued30d_mc,
		(SELECT COALESCE(-SUM(amount_mc),0) FROM app.credit_ledger WHERE kind = 'debit' AND created_at > now() - interval '30 days') AS consumed30d_mc,
		(SELECT count(*) FROM app.generations WHERE started_at > now() - interval '24 hours') AS gens24h,
		(SELECT count(*) FROM app.generations WHERE status = 'failed' AND started_at > now() - interval '24 hours') AS failed24h,
		(SELECT count(*) FROM app.admin_approvals WHERE status = 'pending') AS pending_approvals,
		(SELECT count(*) FROM app.admin_approvals WHERE status = 'failed') AS failed_approvals`).Scan(&k).Error
	if err != nil {
		return nil, err
	}
	type planCount struct {
		PlanID string `json:"plan_id"`
		Count  int64  `json:"count"`
	}
	plans, err := list[planCount](ctx, s.db, `SELECT p.id AS plan_id,
		CASE WHEN p.price_poisha = 0 THEN (SELECT count(*) FROM app.workspaces w WHERE w.kind = 'personal'
			AND NOT EXISTS (SELECT 1 FROM app.subscriptions x WHERE x.workspace_id = w.id AND x.status IN ('active','past_due')))
		ELSE (SELECT count(*) FROM app.subscriptions x WHERE x.plan_id = p.id AND x.status IN ('active','past_due')) END AS count
		FROM app.plans p ORDER BY p.rank`)
	if err != nil {
		return nil, err
	}
	type day struct {
		Day     string `json:"day"`
		Gens    int64  `json:"generations"`
		Credits int64  `json:"credits_mc"`
	}
	trend, err := list[day](ctx, s.db, `SELECT to_char(d, 'YYYY-MM-DD') AS day,
		(SELECT count(*) FROM app.usage_events u WHERE u.occurred_at >= d AND u.occurred_at < d + interval '1 day') AS gens,
		(SELECT COALESCE(SUM(credits_mc),0) FROM app.usage_events u WHERE u.occurred_at >= d AND u.occurred_at < d + interval '1 day') AS credits
		FROM generate_series(date_trunc('day', now()) - interval '13 days', date_trunc('day', now()), interval '1 day') d`)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"users": k.Users, "new_users_7d": k.NewUsers7d, "active_users_7d": k.ActiveUsers7d,
		"revenue_30d_poisha": k.Revenue30dPoisha, "fees_30d_poisha": k.Fees30dPoisha, "payments_30d": k.Payments30d,
		"credits_issued_30d_mc": k.Issued30dMC, "credits_consumed_30d_mc": k.Consumed30dMC,
		"generations_24h": k.Gens24h, "failed_24h": k.Failed24h,
		"pending_approvals": k.PendingApprovals, "failed_approvals": k.FailedApprovals,
		"plans": plans, "trend": trend,
	}, nil
}

type genRow struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	Kind       string     `json:"kind"`
	ModelID    string     `json:"model_id"`
	Status     string     `json:"status"`
	ErrorCode  *string    `json:"error_code"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	TtftMs     *int64     `json:"ttft_ms"`
	DurationMs *int64     `json:"duration_ms"`
	InTokens   int64      `json:"in_tokens"`
	OutTokens  int64      `json:"out_tokens"`
	CreditsMC  int64      `json:"credits_mc"`
}

func (s *Service) generations(c *gin.Context, _ *Actor) (any, error) {
	q := `SELECT g.id, g.user_id, g.kind, g.model_id, g.status, g.error_code, g.started_at, g.finished_at,
		(extract(epoch FROM g.first_token_at - g.started_at) * 1000)::bigint AS ttft_ms,
		(extract(epoch FROM g.finished_at - g.started_at) * 1000)::bigint AS duration_ms,
		COALESCE(m.in_tokens,0) AS in_tokens, COALESCE(m.out_tokens,0) AS out_tokens, COALESCE(m.credits_mc,0) AS credits_mc
		FROM app.generations g LEFT JOIN app.messages m ON m.id = g.message_id WHERE true`
	var args []any
	if v := c.Query("user_id"); v != "" {
		q += ` AND g.user_id::text = ?`
		args = append(args, v)
	}
	return runList[genRow](c, s.db, listing{from: q, args: args, sort: "started_at", cols: []col{
		txt("id").searchable().noSort(), txt("user_id").searchable(), txt("kind"), txt("model_id").searchable(), txt("status"),
		txt("error_code").nullable().searchable(), tim("started_at"), tim("finished_at").nullable(), num("ttft_ms").nullable(),
		num("duration_ms").nullable(), num("in_tokens"), num("out_tokens"), num("credits_mc"),
	}})
}

// usageModels: per-model usage for the range, as a server-side table.
func (s *Service) usageModels(c *gin.Context, _ *Actor) (any, error) {
	return runList[usageRow](c, s.db, listing{from: `SELECT model_id AS key, count(*) AS generations, SUM(in_tokens) AS in_tokens,
		SUM(out_tokens) AS out_tokens, SUM(credits_mc) AS credits_mc, SUM(provider_cost_usd_micros) AS cost_usdu,
		count(*) FILTER (WHERE status <> 'complete') AS failed, avg(ttft_ms)::bigint AS avg_ttft
		FROM app.usage_events WHERE occurred_at > now() - make_interval(days => ?) GROUP BY 1`,
		args: []any{rangeDays(c)}, id: "key", idText: true, sort: "credits_mc", cols: []col{
			txt("key").searchable(), num("generations"), num("in_tokens"), num("out_tokens"), num("credits_mc"),
			num("provider_cost_usd_micros").as("cost_usdu"), num("failed"), num("avg_ttft_ms").as("avg_ttft").nullable(),
		}})
}

func rangeDays(c *gin.Context) int {
	switch c.DefaultQuery("range", "30d") {
	case "7d":
		return 7
	case "90d":
		return 90
	}
	return 30
}

type usageRow struct {
	Key         string `json:"key"`
	Generations int64  `json:"generations"`
	InTokens    int64  `json:"in_tokens"`
	OutTokens   int64  `json:"out_tokens"`
	CreditsMC   int64  `json:"credits_mc"`
	CostUsdu    int64  `json:"provider_cost_usd_micros"`
	Failed      int64  `json:"failed"`
	AvgTtft     *int64 `json:"avg_ttft_ms"`
}

func (s *Service) usageReport(c *gin.Context, _ *Actor) (any, error) {
	days := rangeDays(c)
	sel := `SELECT %s AS key, count(*) AS generations, SUM(in_tokens) AS in_tokens, SUM(out_tokens) AS out_tokens,
		SUM(credits_mc) AS credits_mc, SUM(provider_cost_usd_micros) AS cost_usdu, count(*) FILTER (WHERE status <> 'complete') AS failed,
		avg(ttft_ms)::bigint AS avg_ttft
		FROM app.usage_events WHERE occurred_at > now() - make_interval(days => ?) GROUP BY 1 ORDER BY 1`
	ctx := c.Request.Context()
	byDay, err := list[usageRow](ctx, s.db, strings.Replace(sel, "%s", "to_char(date_trunc('day', occurred_at), 'YYYY-MM-DD')", 1), days)
	if err != nil {
		return nil, err
	}
	byModel, err := list[usageRow](ctx, s.db, strings.Replace(sel, "%s", "model_id", 1), days)
	if err != nil {
		return nil, err
	}
	byMode, err := list[usageRow](ctx, s.db, strings.Replace(sel, "%s", "mode", 1), days)
	if err != nil {
		return nil, err
	}
	return gin.H{"range_days": days, "by_day": byDay, "by_model": byModel, "by_mode": byMode}, nil
}

// ── Users ──

type userRow struct {
	ID              uuid.UUID  `json:"id"`
	DisplayName     string     `json:"display_name"`
	Email           string     `json:"email"`
	Phone           string     `json:"phone"`
	Status          string     `json:"status"`
	RiskTier        string     `json:"risk_tier"`
	CreatedAt       time.Time  `json:"created_at"`
	SuspendedUntil  *time.Time `json:"suspended_until"`
	WorkspaceID     *uuid.UUID `json:"workspace_id"`
	PlanID          string     `json:"plan_id"`
	BalanceMC       int64      `json:"balance_mc"`
	DeviceID        *uuid.UUID `json:"device_id"` // primary device (devices.id)
	Devices         int        `json:"devices"`
	ActiveDevices   int        `json:"active_devices"`
	PrimaryPlatform string     `json:"primary_platform"`
}

const userSelect = `SELECT u.id, u.display_name, COALESCE(u.email::text,'') AS email, COALESCE(u.phone_e164,'') AS phone, u.status, u.risk_tier,
	u.created_at, u.suspended_until, w.id AS workspace_id,
	COALESCE((SELECT plan_id FROM app.subscriptions x WHERE x.workspace_id = w.id AND x.status IN ('active','past_due') LIMIT 1), 'bronze') AS plan_id,
	COALESCE(cw.balance_mc, 0) AS balance_mc, u.device_id,
	(SELECT count(*) FROM app.devices d WHERE d.user_id = u.id) AS devices,
	(SELECT count(*) FROM app.devices d WHERE d.user_id = u.id AND d.is_active) AS active_devices,
	COALESCE((SELECT platform FROM app.devices d WHERE d.id = u.device_id), '') AS primary_platform
	FROM app.users u LEFT JOIN app.workspaces w ON w.owner_id = u.id AND w.kind = 'personal'
	LEFT JOIN app.credit_wallets cw ON cw.workspace_id = w.id`

func maskContact(v string) string {
	if strings.Contains(v, "@") {
		return maskEmail(v)
	}
	return maskPhone(v)
}

func maskUsers(rows []userRow) {
	for i := range rows {
		rows[i].Email, rows[i].Phone = maskEmail(rows[i].Email), maskPhone(rows[i].Phone)
	}
}

// userSearch is the users table's global search: exact match only on id, workspace id, email or
// phone (no fuzzy PII search, admin SPEC §6).
func userSearch(q string) (string, []any) {
	if id, err := uuid.Parse(q); err == nil {
		return `t.id = ? OR t.workspace_id = ?`, []any{id, id}
	}
	if strings.Contains(q, "@") {
		return `t.email = ?`, []any{strings.ToLower(q)}
	}
	p := strings.NewReplacer(" ", "", "-", "").Replace(q)
	if strings.HasPrefix(p, "01") {
		p = "+88" + p
	} else if strings.HasPrefix(p, "880") {
		p = "+" + p
	}
	return `t.phone = ?`, []any{p}
}

// users: server-side table. Contact details are masked and never sortable or filterable; deleted
// users show only under an explicit status filter.
func (s *Service) users(c *gin.Context, _ *Actor) (any, error) {
	out, err := runList[userRow](c, s.db, listing{from: userSelect, sort: "created_at", search: userSearch,
		unless: map[string]string{"status": `t.status <> 'deleted'`},
		cols: []col{
			txt("id").noSort(), txt("display_name").noFilter(), txt("status"), txt("risk_tier"), txt("plan_id"),
			num("balance_mc"), num("devices"), num("active_devices"), txt("primary_platform"),
			tim("created_at"), tim("suspended_until").nullable(),
		}})
	maskUsers(out.Items)
	return out, err
}

// userSessions: a user's sign-in sessions as a server-side table.
func (s *Service) userSessions(c *gin.Context, _ *Actor) (any, error) {
	id, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	type sess struct {
		ID        uuid.UUID  `json:"id"`
		UserAgent string     `json:"user_agent"`
		IP        string     `json:"ip"`
		State     string     `json:"state"`
		CreatedAt time.Time  `json:"created_at"`
		ExpiresAt time.Time  `json:"expires_at"`
		RevokedAt *time.Time `json:"revoked_at"`
	}
	return runList[sess](c, s.db, listing{from: `SELECT id, user_agent, COALESCE(host(ip),'') AS ip,
		CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at < now() THEN 'expired' ELSE 'active' END AS state,
		created_at, expires_at, revoked_at FROM app.sessions WHERE user_id = ? AND replaced_by IS NULL`,
		args: []any{id}, sort: "created_at", cols: []col{
			txt("user_agent").searchable(), txt("ip").searchable(), txt("state"), tim("created_at"), tim("expires_at"), tim("revoked_at").nullable(),
		}})
}

func (s *Service) userDetail(c *gin.Context, _ *Actor) (any, error) {
	id, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	u, err := one[userRow](ctx, s.db, userSelect+` WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	rows := []userRow{u}
	maskUsers(rows)
	out := gin.H{"user": rows[0]}
	type sess struct {
		ID        uuid.UUID  `json:"id"`
		DeviceID  uuid.UUID  `json:"device_id"`
		UserAgent string     `json:"user_agent"`
		IP        string     `json:"ip"`
		CreatedAt time.Time  `json:"created_at"`
		ExpiresAt time.Time  `json:"expires_at"`
		RevokedAt *time.Time `json:"revoked_at"`
	}
	sessions, err := list[sess](ctx, s.db, `SELECT id, device_id, user_agent, COALESCE(host(ip),'') AS ip, created_at, expires_at, revoked_at
		FROM app.sessions WHERE user_id = ? AND replaced_by IS NULL ORDER BY created_at DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	out["sessions"] = sessions
	var st struct {
		Conversations, Generations30d, Credits30dMC, Failed30d int64
	}
	if err := s.db.Conn(ctx).Raw(`SELECT
		(SELECT count(*) FROM app.conversations WHERE user_id = ? AND deleted_at IS NULL) AS conversations,
		(SELECT count(*) FROM app.usage_events WHERE user_id = ? AND occurred_at > now() - interval '30 days') AS generations30d,
		(SELECT COALESCE(SUM(credits_mc),0) FROM app.usage_events WHERE user_id = ? AND occurred_at > now() - interval '30 days') AS credits30d_mc,
		(SELECT count(*) FROM app.generations WHERE user_id = ? AND status = 'failed' AND started_at > now() - interval '30 days') AS failed30d`,
		id, id, id, id).Scan(&st).Error; err != nil {
		return nil, err
	}
	out["stats"] = gin.H{"conversations": st.Conversations, "generations_30d": st.Generations30d,
		"credits_30d_mc": st.Credits30dMC, "failed_30d": st.Failed30d}
	if u.WorkspaceID != nil {
		w, err := s.crd.Wallet(ctx, *u.WorkspaceID)
		if err != nil {
			return nil, err
		}
		out["wallet"] = w
		type subRow struct {
			ID                 uuid.UUID `json:"id"`
			PlanID             string    `json:"plan_id"`
			Status             string    `json:"status"`
			CurrentPeriodStart time.Time `json:"current_period_start"`
			CurrentPeriodEnd   time.Time `json:"current_period_end"`
			CancelAtPeriodEnd  bool      `json:"cancel_at_period_end"`
		}
		subs, err := list[subRow](ctx, s.db, `SELECT id, plan_id, status, current_period_start, current_period_end, cancel_at_period_end
			FROM app.subscriptions WHERE workspace_id = ? ORDER BY created_at DESC LIMIT 10`, *u.WorkspaceID)
		if err != nil {
			return nil, err
		}
		out["subscriptions"] = subs
	}
	return out, nil
}

// reveal returns unmasked contact details; every reveal is audited with its reason (SPEC §8).
func (s *Service) reveal(c *gin.Context, a *Actor) (any, error) {
	id, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	req, err := bind[reasoned](c)
	if err != nil {
		return nil, err
	}
	if err := reasonOK(req.Reason); err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	u, err := one[userRow](ctx, s.db, userSelect+` WHERE u.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if err := s.audit(ctx, a, "users.pii_reveal", "user", id.String(), map[string]any{"reason": req.Reason}); err != nil {
		return nil, err
	}
	return gin.H{"email": u.Email, "phone": u.Phone}, nil
}

// ── Wallets ──

type ledgerRow struct {
	ID             uuid.UUID `json:"id"`
	Kind           string    `json:"kind"`
	AmountMC       int64     `json:"amount_mc"`
	BalanceAfterMC int64     `json:"balance_after_mc"`
	Label          string    `json:"label"`
	RefType        string    `json:"ref_type"`
	ActorEmail     *string   `json:"actor_email"`
	CreatedAt      time.Time `json:"created_at"`
}

func (s *Service) ledger(c *gin.Context, _ *Actor) (any, error) {
	ws, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	return runList[ledgerRow](c, s.db, listing{from: `SELECT l.id, l.kind, l.amount_mc, l.balance_after_mc, l.label, l.ref_type,
		au.email::text AS actor_email, l.created_at
		FROM app.credit_ledger l JOIN app.credit_wallets w ON w.id = l.wallet_id LEFT JOIN app.admin_users au ON au.id = l.actor_id
		WHERE w.workspace_id = ?`, args: []any{ws}, sort: "created_at", cols: []col{
		txt("kind"), num("amount_mc"), num("balance_after_mc"), txt("label").searchable(), txt("ref_type"),
		txt("actor_email").nullable().searchable(), tim("created_at"),
	}})
}

func (s *Service) grants(c *gin.Context, _ *Actor) (any, error) {
	ws, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	type g struct {
		ID          uuid.UUID `json:"id"`
		Source      string    `json:"source"`
		AmountMC    int64     `json:"amount_mc"`
		RemainingMC int64     `json:"remaining_mc"`
		ExpiresAt   time.Time `json:"expires_at"`
		RefID       string    `json:"ref_id"`
		CreatedAt   time.Time `json:"created_at"`
	}
	return runList[g](c, s.db, listing{from: `SELECT g.id, g.source, g.amount_mc, g.remaining_mc, g.expires_at, g.ref_id, g.created_at
		FROM app.credit_grants g JOIN app.credit_wallets w ON w.id = g.wallet_id WHERE w.workspace_id = ?`,
		args: []any{ws}, sort: "created_at", cols: []col{
			txt("source"), num("amount_mc"), num("remaining_mc"), tim("expires_at"), txt("ref_id").searchable(), tim("created_at"),
		}})
}

// ── Payments & subscriptions ──

type intentRow struct {
	ID               uuid.UUID `json:"id"`
	UserID           uuid.UUID `json:"user_id"`
	UserContact      string    `json:"user_contact"`
	WorkspaceID      uuid.UUID `json:"workspace_id"`
	Purpose          string    `json:"purpose"`
	RefID            string    `json:"ref_id"`
	AmountPoisha     int64     `json:"amount_poisha"`
	RefundedPoisha   int64     `json:"refunded_poisha"`
	CreditsMC        int64     `json:"credits_mc"`
	Gateway          string    `json:"gateway"`
	GatewayRef       *string   `json:"gateway_ref"`
	GatewayFeePoisha int64     `json:"gateway_fee_poisha"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

const intentSelect = `SELECT p.id, p.user_id, COALESCE(u.email::text, u.phone_e164, '') AS user_contact, p.workspace_id, p.purpose, p.ref_id,
	p.amount_poisha, p.refunded_poisha, p.credits_mc, p.gateway, p.gateway_ref, p.gateway_fee_poisha, p.status, p.created_at, p.updated_at
	FROM app.payment_intents p JOIN app.users u ON u.id = p.user_id`

func (s *Service) payments(c *gin.Context, _ *Actor) (any, error) {
	q := intentSelect + ` WHERE true`
	var args []any
	for _, f := range []struct{ q, col string }{{"user_id", "p.user_id::text"}, {"workspace_id", "p.workspace_id::text"}} {
		if v := c.Query(f.q); v != "" {
			q += ` AND ` + f.col + ` = ?`
			args = append(args, v)
		}
	}
	// user_contact is masked: not searchable, sortable or filterable.
	out, err := runList[intentRow](c, s.db, listing{from: q, args: args, sort: "created_at", cols: []col{
		txt("id").searchable().noSort(), txt("user_id"), txt("purpose"), txt("ref_id").searchable(), num("amount_poisha"),
		num("refunded_poisha"), num("credits_mc"), txt("gateway"), txt("gateway_ref").nullable().searchable(),
		num("gateway_fee_poisha"), txt("status"), tim("created_at"), tim("updated_at"),
	}})
	for i := range out.Items {
		out.Items[i].UserContact = maskContact(out.Items[i].UserContact)
	}
	return out, err
}

func (s *Service) paymentDetail(c *gin.Context, _ *Actor) (any, error) {
	id, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	ctx := c.Request.Context()
	in, err := one[intentRow](ctx, s.db, intentSelect+` WHERE p.id = ?`, id)
	if err != nil {
		return nil, err
	}
	in.UserContact = maskContact(in.UserContact)
	type ev struct {
		ID             uuid.UUID       `json:"id"`
		Kind           string          `json:"kind"`
		GatewayEventID string          `json:"gateway_event_id"`
		Verified       bool            `json:"verified"`
		Payload        json.RawMessage `json:"payload"`
		ReceivedAt     time.Time       `json:"received_at"`
	}
	evs, err := list[ev](ctx, s.db, `SELECT id, kind, gateway_event_id, verified, payload, received_at FROM app.payment_events WHERE intent_id = ? ORDER BY received_at`, id)
	if err != nil {
		return nil, err
	}
	return gin.H{"intent": in, "events": evs, "refund_threshold_poisha": s.cfg.Admin.DualRefundPsh}, nil
}

type subListRow struct {
	ID                 uuid.UUID `json:"id"`
	WorkspaceID        uuid.UUID `json:"workspace_id"`
	UserID             uuid.UUID `json:"user_id"`
	UserContact        string    `json:"user_contact"`
	PlanID             string    `json:"plan_id"`
	Status             string    `json:"status"`
	CurrentPeriodStart time.Time `json:"current_period_start"`
	CurrentPeriodEnd   time.Time `json:"current_period_end"`
	CancelAtPeriodEnd  bool      `json:"cancel_at_period_end"`
	Gateway            string    `json:"gateway"`
	CreatedAt          time.Time `json:"created_at"`
}

func (s *Service) subscriptions(c *gin.Context, _ *Actor) (any, error) {
	out, err := runList[subListRow](c, s.db, listing{from: `SELECT x.id, x.workspace_id, w.owner_id AS user_id,
		COALESCE(u.email::text, u.phone_e164, '') AS user_contact, x.plan_id, x.status,
		x.current_period_start, x.current_period_end, x.cancel_at_period_end, x.gateway, x.created_at
		FROM app.subscriptions x JOIN app.workspaces w ON w.id = x.workspace_id JOIN app.users u ON u.id = w.owner_id`,
		sort: "created_at", cols: []col{
			txt("id").searchable().noSort(), txt("user_id"), txt("workspace_id"), txt("plan_id"), txt("status"),
			tim("current_period_start"), tim("current_period_end"), boo("cancel_at_period_end"), txt("gateway"), tim("created_at"),
		}})
	for i := range out.Items {
		out.Items[i].UserContact = maskContact(out.Items[i].UserContact)
	}
	return out, err
}

// ── Catalog ──

type modelRow struct {
	ID               string          `json:"id"`
	ProviderID       string          `json:"provider_id"`
	ProviderStatus   string          `json:"provider_status"`
	ProviderModelID  string          `json:"provider_model_id"`
	DisplayName      string          `json:"display_name"`
	Description      string          `json:"description"`
	Tier             string          `json:"tier"`
	ContextWindow    int             `json:"context_window"`
	MaxOutput        int             `json:"max_output"`
	Status           string          `json:"status"`
	Sort             int             `json:"sort"`
	FallbackModelIDs json.RawMessage `json:"fallback_model_ids"`
	Modes            json.RawMessage `json:"modes"`
	CostType         string          `json:"cost_type"`
	Temperature      *float64        `json:"temperature"`
	TopP             *float64        `json:"top_p"`
	TopK             *int            `json:"top_k"`
	ReasoningEffort  *string         `json:"reasoning_effort"`
	BaseURL          string          `json:"base_url"`
	EmptyRetries     int             `json:"empty_retries"`
	TimeoutS         int             `json:"timeout_s"`
	PriceID          *uuid.UUID      `json:"price_id"`
	InMCPer1k        *int64          `json:"in_mc_per_1k" gorm:"column:in_mc_per_1k"`
	OutMCPer1k       *int64          `json:"out_mc_per_1k" gorm:"column:out_mc_per_1k"`
	ImageMC          *int64          `json:"image_mc"`
	PriceFrom        *time.Time      `json:"price_effective_from"`
	PendingPrice     bool            `json:"pending_price"`
}

func (s *Service) models(c *gin.Context, _ *Actor) (any, error) {
	return runList[modelRow](c, s.db, listing{from: `SELECT m.id, m.provider_id, pr.status AS provider_status, m.provider_model_id, m.display_name,
		m.description, m.tier, m.context_window, m.max_output, m.status, m.sort, to_jsonb(m.fallback_model_ids) AS fallback_model_ids,
		to_jsonb(m.modes) AS modes, m.cost_type, m.temperature, m.top_p, m.top_k, m.reasoning_effort, m.base_url, m.empty_retries, m.timeout_s,
		p.id AS price_id, p.in_mc_per_1k, p.out_mc_per_1k, p.image_mc, p.effective_from AS price_from,
		EXISTS (SELECT 1 FROM app.admin_approvals a WHERE a.status = 'pending' AND a.action = 'pricing.publish' AND a.payload->>'model_id' = m.id) AS pending_price,
		array_to_string(m.modes, ',') AS modes_text
		FROM app.models m JOIN app.providers pr ON pr.id = m.provider_id
		LEFT JOIN LATERAL (SELECT * FROM app.model_prices mp WHERE mp.model_id = m.id AND mp.effective_from <= now() ORDER BY effective_from DESC LIMIT 1) p ON true`,
		idText: true, sort: "sort", asc: true, cols: []col{
			txt("id").searchable(), txt("display_name").searchable(), txt("provider_id"), txt("provider_model_id").searchable(),
			txt("provider_status"), txt("tier"), txt("cost_type"), txt("status"), num("sort"), num("context_window"), num("max_output"),
			txt("modes").as("modes_text").noSort(), num("in_mc_per_1k").nullable(), num("out_mc_per_1k").nullable(),
			num("image_mc").nullable(), tim("price_effective_from").as("price_from").nullable(), boo("pending_price"),
		}})
}

func (s *Service) prices(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID              uuid.UUID `json:"id"`
		EffectiveFrom   time.Time `json:"effective_from"`
		InMCPer1k       int64     `json:"in_mc_per_1k" gorm:"column:in_mc_per_1k"`
		CachedInMCPer1k int64     `json:"cached_in_mc_per_1k" gorm:"column:cached_in_mc_per_1k"`
		OutMCPer1k      int64     `json:"out_mc_per_1k" gorm:"column:out_mc_per_1k"`
		ImageMC         int64     `json:"image_mc"`
	}
	rows, err := list[row](c.Request.Context(), s.db, `SELECT id, effective_from, in_mc_per_1k, cached_in_mc_per_1k, out_mc_per_1k, image_mc
		FROM app.model_prices WHERE model_id = ? ORDER BY effective_from DESC`, c.Param("id"))
	return gin.H{"items": rows}, err
}

func (s *Service) providers(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		Models    int    `json:"models"`
		BaseURL   string `json:"base_url"`
		APIKeyEnv string `json:"api_key_env"`
		KeySet    bool   `json:"key_set"` // whether the named env var is set on this server (the value is never shown)
	}
	out, err := runList[row](c, s.db, listing{from: `SELECT p.id, p.name, p.status, p.base_url, p.api_key_env,
		(SELECT count(*) FROM app.models m WHERE m.provider_id = p.id) AS models
		FROM app.providers p`, idText: true, sort: "id", asc: true, cols: []col{
		txt("id").searchable(), txt("name").searchable(), txt("status"), num("models"), txt("base_url").searchable(), txt("api_key_env").searchable(),
	}})
	for i := range out.Items {
		out.Items[i].KeySet = out.Items[i].APIKeyEnv != "" && os.Getenv(out.Items[i].APIKeyEnv) != ""
	}
	return out, err
}

func (s *Service) plans(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID               string          `json:"id"`
		Name             string          `json:"name"`
		Rank             int             `json:"rank"`
		PricePoisha      int64           `json:"price_poisha"`
		Period           string          `json:"period"`
		MonthlyCreditsMC int64           `json:"monthly_credits_mc"`
		Entitlements     json.RawMessage `json:"entitlements"`
		Active           bool            `json:"active"`
		Version          int             `json:"version"`
		Subscribers      int64           `json:"subscribers"`
		PendingEdit      bool            `json:"pending_edit"`
	}
	return runList[row](c, s.db, listing{from: `SELECT p.id, p.name, p.rank, p.price_poisha, p.period, p.monthly_credits_mc, p.entitlements, p.active, p.version,
		(SELECT count(*) FROM app.subscriptions x WHERE x.plan_id = p.id AND x.status IN ('active','past_due')) AS subscribers,
		EXISTS (SELECT 1 FROM app.admin_approvals a WHERE a.status = 'pending' AND a.action = 'plans.update' AND a.payload->>'plan_id' = p.id) AS pending_edit
		FROM app.plans p`, idText: true, sort: "rank", asc: true, cols: []col{
		txt("id").searchable(), txt("name").searchable(), num("rank"), num("price_poisha"), txt("period"), num("monthly_credits_mc"),
		boo("active"), num("version"), num("subscribers"), boo("pending_edit"),
	}})
}

func (s *Service) products(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		PricePoisha  int64  `json:"price_poisha"`
		CreditsMC    int64  `json:"credits_mc"`
		ValidityDays int    `json:"validity_days"`
		Active       bool   `json:"active"`
		Sold30d      int64  `json:"sold_30d"`
		PendingEdit  bool   `json:"pending_edit"`
	}
	return runList[row](c, s.db, listing{from: `SELECT p.id, p.kind, p.price_poisha, p.credits_mc, p.validity_days, p.active,
		(SELECT count(*) FROM app.payment_intents i WHERE i.purpose = 'topup' AND i.ref_id = p.id AND i.status = 'succeeded' AND i.updated_at > now() - interval '30 days') AS sold30d,
		EXISTS (SELECT 1 FROM app.admin_approvals a WHERE a.status = 'pending' AND a.action IN ('products.upsert','products.delete') AND a.payload->>'product_id' = p.id) AS pending_edit
		FROM app.products p`, idText: true, sort: "price_poisha", asc: true, cols: []col{
		txt("id").searchable(), txt("kind"), num("price_poisha"), num("credits_mc"), num("validity_days"), boo("active"),
		num("sold_30d").as("sold30d"), boo("pending_edit"),
	}})
}

// ── Finance ──

func (s *Service) fx(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		Day              string  `json:"day"`
		UsdBdt           float64 `json:"usd_bdt"`
		EffectiveUsdBdt  float64 `json:"effective_usd_bdt"`
		OpenrouterFeePct float64 `json:"openrouter_fee_pct"`
	}
	return runList[row](c, s.db, listing{from: `SELECT to_char(day, 'YYYY-MM-DD') AS day, usd_bdt::float8 AS usd_bdt,
		effective_usd_bdt::float8 AS effective_usd_bdt, openrouter_fee_pct::float8 AS openrouter_fee_pct
		FROM app.fx_rates`, id: "day", idText: true, sort: "day", cols: []col{
		txt("day").searchable(), num("usd_bdt"), num("effective_usd_bdt"), num("openrouter_fee_pct"),
	}})
}

func (s *Service) infra(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		Month              string `json:"month"`
		StorageVMBdtPoisha int64  `json:"storage_vm_bdt_poisha"`
	}
	return runList[row](c, s.db, listing{from: `SELECT to_char(month, 'YYYY-MM') AS month, storage_vm_bdt_poisha FROM app.infra_costs`,
		id: "month", idText: true, sort: "month", cols: []col{txt("month").searchable(), num("storage_vm_bdt_poisha")}})
}

type marginIn struct {
	ModelID     string `json:"model_id"`
	Provider    string `json:"provider"`
	Generations int64  `json:"generations"`
	CreditsMC   int64  `json:"credits_mc"`
	CostUsdu    int64  `json:"provider_cost_usd_micros"`
}

type marginOut struct {
	marginIn
	RevenuePoisha int64   `json:"credit_value_poisha" gorm:"column:credit_value_poisha"`
	CostPoisha    int64   `json:"provider_cost_poisha"`
	MarginPoisha  int64   `json:"margin_poisha"`
	MarginPct     float64 `json:"margin_pct"`
}

// margin compares what credits earn with what generations cost (00 §6.2 components):
// credit value at the custom top-up rate (৳1 = 10 credits, so 1 mc = 0.01 poisha), provider cost converted
// with the latest effective USD→BDT rate plus the OpenRouter fee, then gateway fees and infra for the period.
func (s *Service) margin(c *gin.Context, _ *Actor) (any, error) {
	days := rangeDays(c)
	ctx := c.Request.Context()
	type fxRow struct {
		Day              string
		EffectiveUsdBdt  float64
		OpenrouterFeePct float64
	}
	fxr, err := list[fxRow](ctx, s.db, `SELECT to_char(day,'YYYY-MM-DD') AS day, effective_usd_bdt::float8 AS effective_usd_bdt,
		openrouter_fee_pct::float8 AS openrouter_fee_pct FROM app.fx_rates ORDER BY day DESC LIMIT 1`)
	if err != nil {
		return nil, err
	}
	rate, fee, fxDay := 0.0, 0.0, ""
	if len(fxr) > 0 {
		rate, fee, fxDay = fxr[0].EffectiveUsdBdt, fxr[0].OpenrouterFeePct, fxr[0].Day
	}
	rows, err := list[marginIn](ctx, s.db, `SELECT model_id, max(provider) AS provider, count(*) AS generations, SUM(credits_mc) AS credits_mc,
		SUM(provider_cost_usd_micros) AS cost_usdu FROM app.usage_events WHERE occurred_at > now() - make_interval(days => ?)
		GROUP BY model_id ORDER BY SUM(credits_mc) DESC`, days)
	if err != nil {
		return nil, err
	}
	res := []marginOut{}
	var totRev, totCost int64
	for _, r := range rows {
		rev := r.CreditsMC / 100
		mult := 1.0
		if r.Provider == "openrouter" {
			mult += fee / 100
		}
		cost := int64(float64(r.CostUsdu) / 1e6 * rate * mult * 100)
		o := marginOut{marginIn: r, RevenuePoisha: rev, CostPoisha: cost, MarginPoisha: rev - cost}
		if rev > 0 {
			o.MarginPct = float64(rev-cost) / float64(rev) * 100
		}
		totRev += rev
		totCost += cost
		res = append(res, o)
	}
	var pay struct{ Gross, Fees int64 }
	if err := s.db.Conn(ctx).Raw(`SELECT COALESCE(SUM(amount_poisha - refunded_poisha),0) AS gross, COALESCE(SUM(gateway_fee_poisha),0) AS fees FROM app.payment_intents
		WHERE status IN ('succeeded','partially_refunded') AND updated_at > now() - make_interval(days => ?)`, days).Scan(&pay).Error; err != nil {
		return nil, err
	}
	var infra int64
	if err := s.db.Conn(ctx).Raw(`SELECT COALESCE(SUM(storage_vm_bdt_poisha),0) FROM app.infra_costs
		WHERE month >= date_trunc('month', now() - make_interval(days => ?))`, days).Row().Scan(&infra); err != nil {
		return nil, err
	}
	return gin.H{"range_days": days, "fx_day": fxDay, "effective_usd_bdt": rate, "openrouter_fee_pct": fee, "by_model": res,
		"totals": gin.H{"credit_value_poisha": totRev, "provider_cost_poisha": totCost, "gross_payments_poisha": pay.Gross,
			"gateway_fees_poisha": pay.Fees, "infra_poisha": infra,
			"net_poisha": pay.Gross - pay.Fees - totCost - infra}}, nil
}

// marginModels: the margin report's per-model rows as a server-side table, priced with the latest FX rate.
func (s *Service) marginModels(c *gin.Context, _ *Actor) (any, error) {
	var fx struct{ Rate, Fee float64 }
	if err := s.db.Conn(c.Request.Context()).Raw(`SELECT effective_usd_bdt::float8 AS rate, openrouter_fee_pct::float8 AS fee
		FROM app.fx_rates ORDER BY day DESC LIMIT 1`).Scan(&fx).Error; err != nil {
		return nil, err
	}
	// Same arithmetic as margin(): 1 mc = 0.01 poisha; cost = USD × effective rate × (1 + OpenRouter fee) in poisha.
	return runList[marginOut](c, s.db, listing{from: `SELECT x.*, x.credits_mc / 100 AS credit_value_poisha,
		x.cost_poisha, x.credits_mc / 100 - x.cost_poisha AS margin_poisha,
		CASE WHEN x.credits_mc / 100 > 0 THEN (x.credits_mc / 100 - x.cost_poisha)::float8 / (x.credits_mc / 100) * 100 ELSE 0 END AS margin_pct
		FROM (SELECT y.*, trunc(y.cost_usdu::float8 / 1e6 * ? * (1 + CASE WHEN y.provider = 'openrouter' THEN ? / 100 ELSE 0 END) * 100)::bigint AS cost_poisha
			FROM (SELECT model_id, max(provider) AS provider, count(*) AS generations, SUM(credits_mc)::bigint AS credits_mc,
				SUM(provider_cost_usd_micros)::bigint AS cost_usdu FROM app.usage_events
				WHERE occurred_at > now() - make_interval(days => ?) GROUP BY model_id) y) x`,
		args: []any{fx.Rate, fx.Fee, rangeDays(c)}, id: "model_id", idText: true, sort: "credits_mc", cols: []col{
			txt("model_id").searchable(), txt("provider"), num("generations"), num("credits_mc"),
			num("provider_cost_usd_micros").as("cost_usdu"), num("credit_value_poisha"), num("provider_cost_poisha").as("cost_poisha"),
			num("margin_poisha"), num("margin_pct"),
		}})
}

// ── Flags, settings, admins ──

func (s *Service) flags(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		Key       string          `json:"key"`
		Rules     json.RawMessage `json:"rules"`
		Enabled   bool            `json:"enabled"`
		UpdatedAt time.Time       `json:"updated_at"`
	}
	return runList[row](c, s.db, listing{from: `SELECT key, rules, COALESCE((rules->>'enabled')::boolean, false) AS enabled, updated_at
		FROM app.feature_flags`, id: "key", idText: true, sort: "key", asc: true, cols: []col{
		txt("key").searchable(), boo("enabled"), tim("updated_at"),
	}})
}

func (s *Service) settings(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		Key       string          `json:"key"`
		Value     json.RawMessage `json:"value"`
		UpdatedAt time.Time       `json:"updated_at"`
		UpdatedBy *string         `json:"updated_by"`
	}
	rows, err := list[row](c.Request.Context(), s.db, `SELECT s.key, s.value, s.updated_at, au.email::text AS updated_by
		FROM app.app_settings s LEFT JOIN app.admin_users au ON au.id = s.updated_by ORDER BY s.key`)
	return gin.H{"items": rows}, err
}

func (s *Service) admins(c *gin.Context, _ *Actor) (any, error) {
	type row struct {
		ID           uuid.UUID       `json:"id"`
		Email        string          `json:"email"`
		DisplayName  string          `json:"display_name"`
		Roles        json.RawMessage `json:"roles"`
		Status       string          `json:"status"`
		TotpEnrolled bool            `json:"totp_enrolled"`
		LastLoginAt  *time.Time      `json:"last_login_at"`
		CreatedAt    time.Time       `json:"created_at"`
		Sessions     int64           `json:"active_sessions"`
	}
	return runList[row](c, s.db, listing{from: `SELECT a.id, a.email::text AS email, a.display_name, to_jsonb(a.roles) AS roles,
		array_to_string(a.roles, ',') AS roles_text, a.status, a.totp_enc IS NOT NULL AS totp_enrolled, a.last_login_at, a.created_at,
		(SELECT count(*) FROM app.admin_sessions x WHERE x.admin_user_id = a.id AND x.revoked_at IS NULL AND x.expires_at > now()
			AND x.last_seen_at > now() - interval '30 minutes') AS sessions
		FROM app.admin_users a`, sort: "created_at", asc: true, cols: []col{
		txt("email").searchable(), txt("display_name").searchable(), txt("roles").as("roles_text").noSort(), txt("status"),
		boo("totp_enrolled"), tim("last_login_at").nullable(), tim("created_at"), num("active_sessions").as("sessions"),
	}})
}

// PublicConfig serves /v1/config from app_settings and feature_flags (remote config for clients).
func (s *Service) PublicConfig(ctx context.Context) (map[string]any, error) {
	type kv struct {
		Key   string
		Value json.RawMessage
	}
	settings, err := list[kv](ctx, s.db, `SELECT key, value FROM app.app_settings WHERE key IN ('maintenance','min_app_version')`)
	if err != nil {
		return nil, err
	}
	flags, err := list[kv](ctx, s.db, `SELECT key, rules AS value FROM app.feature_flags WHERE key LIKE 'feature.%'`)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"min_app_version": "0.1.0", "maintenance": map[string]any{"enabled": false, "message": ""}}
	for _, r := range settings {
		var v any
		if json.Unmarshal(r.Value, &v) == nil {
			out[r.Key] = v
		}
	}
	features := map[string]bool{}
	for _, f := range flags {
		var rules struct {
			Enabled bool `json:"enabled"`
		}
		_ = json.Unmarshal(f.Value, &rules)
		features[strings.TrimPrefix(f.Key, "feature.")] = rules.Enabled
	}
	out["features"] = features
	return out, nil
}
