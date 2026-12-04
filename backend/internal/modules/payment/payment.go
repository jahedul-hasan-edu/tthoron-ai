// Package payment creates BDT payment intents and fulfils them exactly once (01 §4.13).
//
// MVP gateway: "fake" — a local hosted checkout page that simulates SSLCommerz's redirect +
// server-side validation. Real adapters (sslcommerz, bkash, nagad) plug into the Gateway port.
package payment

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/modules/subscription"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

const intentTTL = 30 * time.Minute

type Service struct {
	cfg config.Config
	db  *db.DB
	cat *catalog.Service
	crd *credit.Service
	sub *subscription.Service
}

func New(cfg config.Config, d *db.DB, cat *catalog.Service, crd *credit.Service, sub *subscription.Service) *Service {
	return &Service{cfg: cfg, db: d, cat: cat, crd: crd, sub: sub}
}

type CreateReq struct {
	Purpose      string `json:"purpose"`                 // topup | subscription
	RefID        string `json:"ref_id"`                  // product id ("custom" for a custom top-up) or plan id
	AmountPoisha int64  `json:"amount_poisha,omitempty"` // custom top-up only
	Gateway      string `json:"gateway"`
}

type Intent struct {
	ID               uuid.UUID `json:"id"`
	Purpose          string    `json:"purpose"`
	RefID            string    `json:"ref_id"`
	AmountPoisha     int64     `json:"amount_poisha"`
	CreditsMC        int64     `json:"credits_mc"`
	Gateway          string    `json:"gateway"`
	GatewayFeePoisha int64     `json:"gateway_fee_poisha"`
	Status           string    `json:"status"`
	CheckoutURL      string    `json:"checkout_url,omitempty" gorm:"-"`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
}

func (s *Service) Create(ctx context.Context, userID, workspaceID uuid.UUID, idem string, req CreateReq) (Intent, error) {
	if idem == "" || len(idem) > 100 {
		return Intent{}, apperr.New(apperr.Validation, "Idempotency-Key header is required")
	}
	if req.Gateway == "" {
		req.Gateway = "fake"
	}
	if req.Gateway != "fake" {
		return Intent{}, apperr.New(apperr.Validation, "gateway not available yet", map[string]any{"available": []string{"fake"}})
	}
	// Replay: same key returns the same intent.
	var existing Intent
	if res := s.db.Conn(ctx).Raw(`SELECT id, purpose, ref_id, amount_poisha, credits_mc, gateway, gateway_fee_poisha, status, expires_at, created_at
		FROM app.payment_intents WHERE user_id = ? AND idempotency_key = ?`, userID, idem).Scan(&existing); res.Error != nil {
		return Intent{}, res.Error
	} else if res.RowsAffected == 1 {
		existing.CheckoutURL = s.checkoutURL(existing.ID)
		return existing, nil
	}

	var amount, credits int64
	switch req.Purpose {
	case "topup":
		if req.RefID == "custom" {
			if req.AmountPoisha < catalog.MinTopupPoisha {
				return Intent{}, apperr.New(apperr.AmountBelowMin, "Minimum top-up is ৳5", map[string]any{"min_poisha": catalog.MinTopupPoisha})
			}
			if req.AmountPoisha%100 != 0 || req.AmountPoisha > 5_000_000 {
				return Intent{}, apperr.New(apperr.Validation, "enter a whole taka amount up to ৳50,000")
			}
			amount, credits = req.AmountPoisha, req.AmountPoisha/100*catalog.CustomCreditsPerTakaMC
		} else {
			p, err := s.cat.Product(ctx, req.RefID)
			if err != nil {
				return Intent{}, err
			}
			amount, credits = p.PricePoisha, p.CreditsMC
		}
	case "subscription":
		var err error
		if amount, credits, err = s.sub.Quote(ctx, workspaceID, req.RefID); err != nil {
			return Intent{}, err
		}
	default:
		return Intent{}, apperr.New(apperr.Validation, "purpose must be topup or subscription")
	}

	var pending int64
	s.db.Conn(ctx).Raw(`SELECT count(*) FROM app.payment_intents WHERE user_id = ? AND status IN ('created','pending') AND expires_at > now()`, userID).Scan(&pending)
	if pending >= 5 { // ≤ 5 pending intents (03 §3)
		return Intent{}, apperr.New(apperr.RateLimited, "Too many open payments. Finish or cancel one first.")
	}

	in := Intent{ID: ids.New(), Purpose: req.Purpose, RefID: req.RefID, AmountPoisha: amount, CreditsMC: credits,
		Gateway: req.Gateway, Status: "pending", ExpiresAt: time.Now().Add(intentTTL), CreatedAt: time.Now()}
	if err := s.db.Conn(ctx).Exec(`INSERT INTO app.payment_intents (id, workspace_id, user_id, purpose, ref_id, amount_poisha, credits_mc, gateway, gateway_ref, status, idempotency_key, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		in.ID, workspaceID, userID, in.Purpose, in.RefID, in.AmountPoisha, in.CreditsMC, in.Gateway, "fake_"+in.ID.String(), idem, in.ExpiresAt).Error; err != nil {
		if db.IsUnique(err, "") {
			return Intent{}, apperr.New(apperr.IdemConflict, "duplicate request")
		}
		return Intent{}, err
	}
	in.CheckoutURL = s.checkoutURL(in.ID)
	return in, nil
}

func (s *Service) checkoutURL(id uuid.UUID) string {
	return s.cfg.PublicURL + "/pay/fake/" + id.String()
}

func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (Intent, error) {
	var in Intent
	res := s.db.Conn(ctx).Raw(`SELECT id, purpose, ref_id, amount_poisha, credits_mc, gateway, gateway_fee_poisha, status, expires_at, created_at
		FROM app.payment_intents WHERE id = ? AND user_id = ?`, id, userID).Scan(&in)
	if res.Error != nil {
		return in, res.Error
	}
	if res.RowsAffected == 0 {
		return in, apperr.New(apperr.NotFound, "not found")
	}
	return in, nil
}

// fulfil is the single idempotent fulfilment tx: conditional status flip, then grant/activate.
// Only the server-side verification path calls it; client redirects are hints.
func (s *Service) fulfil(ctx context.Context, intentID uuid.UUID, feePoisha int64, payload string) error {
	return s.db.WithTx(ctx, func(ctx context.Context) error {
		var in struct {
			WorkspaceID  uuid.UUID
			Purpose      string
			RefID        string
			CreditsMC    int64
			AmountPoisha int64
			Gateway      string
		}
		res := s.db.Conn(ctx).Raw(`UPDATE app.payment_intents SET status = 'succeeded', gateway_fee_poisha = ?, updated_at = now()
			WHERE id = ? AND status IN ('created','pending') AND expires_at > now()
			RETURNING workspace_id, purpose, ref_id, credits_mc, amount_poisha, gateway`, feePoisha, intentID).Scan(&in)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil // already fulfilled, cancelled or expired: no-op
		}
		if err := s.db.Conn(ctx).Exec(`INSERT INTO app.payment_events (id, gateway, gateway_event_id, intent_id, kind, payload, verified)
			VALUES (?, ?, ?, ?, 'validated', ?::jsonb, true) ON CONFLICT DO NOTHING`, ids.New(), in.Gateway, "val_"+intentID.String(), intentID, payload).Error; err != nil {
			return err
		}
		switch in.Purpose {
		case "topup":
			return s.crd.Grant(ctx, in.WorkspaceID, "topup", in.CreditsMC, time.Now().AddDate(0, 12, 0),
				"topup:"+intentID.String(), fmt.Sprintf("Top-up ৳%d", in.AmountPoisha/100))
		case "subscription":
			return s.sub.Fulfil(ctx, in.WorkspaceID, in.RefID, intentID, in.Gateway)
		}
		return errors.New("unknown purpose")
	})
}

func (s *Service) cancel(ctx context.Context, id uuid.UUID) error {
	return s.db.Conn(ctx).Exec(`UPDATE app.payment_intents SET status = 'cancelled', updated_at = now() WHERE id = ? AND status IN ('created','pending')`, id).Error
}

// ── HTTP ─────────────────────────────────────────────────────────────────

func (s *Service) Register(root *gin.Engine, authed *gin.RouterGroup) {
	authed.POST("/payments/intents", httpx.Handle(func(c *gin.Context) (Intent, error) {
		var req CreateReq
		if !httpx.Bind(c, &req) {
			return Intent{}, httpx.ErrHandled
		}
		p := httpx.P(c)
		return s.Create(c.Request.Context(), p.UserID, p.WorkspaceID, c.GetHeader("Idempotency-Key"), req)
	}))
	authed.GET("/payments/intents/:id", httpx.Handle(func(c *gin.Context) (Intent, error) {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return Intent{}, err
		}
		return s.Get(c.Request.Context(), httpx.P(c).UserID, id)
	}))
	authed.GET("/payments/intents", httpx.Handle(func(c *gin.Context) (any, error) {
		var items []Intent
		err := s.db.Conn(c.Request.Context()).Raw(`SELECT id, purpose, ref_id, amount_poisha, credits_mc, gateway, gateway_fee_poisha, status, expires_at, created_at
			FROM app.payment_intents WHERE user_id = ? ORDER BY id DESC LIMIT 30`, httpx.P(c).UserID).Scan(&items).Error
		if items == nil {
			items = []Intent{}
		}
		return gin.H{"items": items}, err
	}))

	// Fake hosted checkout (outside /v1, AuthNone). The intent id is the capability: unguessable UUIDv7
	// + short expiry; it can only pay what the owner already created.
	root.GET("/pay/fake/:id", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.String(http.StatusNotFound, "not found")
			return
		}
		var in Intent
		res := s.db.Conn(c.Request.Context()).Raw(`SELECT id, purpose, ref_id, amount_poisha, credits_mc, status, expires_at FROM app.payment_intents WHERE id = ?`, id).Scan(&in)
		if res.Error != nil || res.RowsAffected == 0 {
			c.String(http.StatusNotFound, "not found")
			return
		}
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.Header("Cache-Control", "no-store")
		_ = checkoutTpl.Execute(c.Writer, map[string]any{
			"ID": in.ID, "Taka": fmt.Sprintf("%.2f", float64(in.AmountPoisha)/100), "Purpose": in.Purpose,
			"Ref": strings.ToUpper(in.RefID[:1]) + in.RefID[1:], "Credits": in.CreditsMC / 1000, "Status": in.Status,
			"Open": in.Status == "pending" && time.Now().Before(in.ExpiresAt),
		})
	})
	root.POST("/pay/fake/:id", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			c.String(http.StatusNotFound, "not found")
			return
		}
		ctx := c.Request.Context()
		if c.PostForm("action") == "pay" {
			var amount int64
			s.db.Conn(ctx).Raw(`SELECT amount_poisha FROM app.payment_intents WHERE id = ?`, id).Scan(&amount)
			fee := (amount*15 + 999) / 1000 // simulate a 1.5% gateway fee (00 §6.2 cost component)
			err = s.fulfil(ctx, id, fee, fmt.Sprintf(`{"simulated":true,"fee_poisha":%d}`, fee))
		} else {
			err = s.cancel(ctx, id)
		}
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Redirect(http.StatusSeeOther, s.cfg.WebURL+"/wallet?intent="+id.String())
	})
}

var checkoutTpl = template.Must(template.New("checkout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Test checkout</title>
<style>
 body{font-family:system-ui,sans-serif;background:#f4f2ee;color:#1d1b29;display:grid;place-items:center;min-height:100vh;margin:0;padding:16px}
 .card{background:#fff;border-radius:16px;padding:28px;max-width:380px;width:100%;box-shadow:0 8px 30px rgba(0,0,0,.08)}
 .tag{display:inline-block;background:#fff3cd;color:#7a5b00;border-radius:999px;padding:2px 10px;font-size:12px;font-weight:600}
 h1{font-size:28px;margin:12px 0 4px} p{color:#5c5a6b;margin:4px 0 20px}
 button{width:100%;padding:14px;border-radius:12px;border:0;font-size:16px;font-weight:600;cursor:pointer;margin-top:8px}
 .pay{background:#3b3486;color:#fff}.cancel{background:#eee;color:#1d1b29}
</style></head><body><div class="card">
<span class="tag">TEST MODE · no real money</span>
<h1>৳{{.Taka}}</h1>
<p>{{if eq .Purpose "topup"}}Wallet top-up · {{.Credits}} credits{{else}}{{.Ref}} membership · 30 days{{end}}</p>
{{if .Open}}
<form method="post"><button class="pay" name="action" value="pay">Pay ৳{{.Taka}}</button>
<button class="cancel" name="action" value="cancel">Cancel</button></form>
{{else}}<p>This payment is {{.Status}}.</p>{{end}}
</div></body></html>`))
