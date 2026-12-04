// Package credit owns wallets, grants, holds and the append-only ledger (00 §6, 01 §4.14, §5.5).
//
// Invariants:
//   - balance_mc = Σ remaining_mc of unexpired grants; held_mc ≤ balance_mc (DB CHECKs).
//   - Lock order everywhere: wallet → grants → holds → ledger (deadlock-free).
//   - Every ledger row carries a unique idempotency key, so re-driven settles are no-ops.
//   - Wallets never go negative: overage beyond the hold is absorbed by the platform.
package credit

import (
	"context"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

var Dhaka = mustLoc("Asia/Dhaka")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone("BDT", 6*3600) // Windows hosts without tzdata
	}
	return l
}

type Service struct{ db *db.DB }

func New(d *db.DB) *Service { return &Service{db: d} }

type wallet struct {
	ID        uuid.UUID
	BalanceMC int64
	HeldMC    int64
}

func (s *Service) EnsureWallet(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error) {
	err := s.db.Conn(ctx).Exec(`INSERT INTO app.credit_wallets (id, workspace_id) VALUES (?, ?) ON CONFLICT (workspace_id) DO NOTHING`,
		ids.New(), workspaceID).Error
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	return id, s.db.Conn(ctx).Raw(`SELECT id FROM app.credit_wallets WHERE workspace_id = ?`, workspaceID).Row().Scan(&id)
}

// lock loads the wallet FOR UPDATE and lazily expires due grants. Must run inside a tx.
func (s *Service) lock(ctx context.Context, workspaceID uuid.UUID) (wallet, error) {
	var w wallet
	res := s.db.Conn(ctx).Raw(`SELECT id, balance_mc, held_mc FROM app.credit_wallets WHERE workspace_id = ? FOR UPDATE`, workspaceID).Scan(&w)
	if res.Error != nil {
		return w, res.Error
	}
	if res.RowsAffected == 0 {
		return w, apperr.New(apperr.NotFound, "wallet not found")
	}
	var due []struct {
		ID          uuid.UUID
		RemainingMC int64
		Source      string
	}
	if err := s.db.Conn(ctx).Raw(`SELECT id, remaining_mc, source FROM app.credit_grants
		WHERE wallet_id = ? AND remaining_mc > 0 AND expires_at <= now() ORDER BY expires_at FOR UPDATE`, w.ID).Scan(&due).Error; err != nil {
		return w, err
	}
	for _, g := range due {
		amt := min(g.RemainingMC, w.BalanceMC-w.HeldMC) // never expire credits backing an active hold
		if amt <= 0 {
			break
		}
		w.BalanceMC -= amt
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_grants SET remaining_mc = remaining_mc - ? WHERE id = ?`, amt, g.ID).Error; err != nil {
			return w, err
		}
		if err := s.ledger(ctx, w.ID, "expire", -amt, w.BalanceMC, "Expired "+g.Source+" credits", "grant", &g.ID, fmt.Sprintf("expire:%s:%d", g.ID, w.BalanceMC)); err != nil {
			return w, err
		}
	}
	if len(due) > 0 {
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET balance_mc = ?, updated_at = now() WHERE id = ?`, w.BalanceMC, w.ID).Error; err != nil {
			return w, err
		}
	}
	return w, nil
}

func (s *Service) ledger(ctx context.Context, walletID uuid.UUID, kind string, amount, after int64, label, refType string, refID *uuid.UUID, idem string) error {
	return s.db.Conn(ctx).Exec(`INSERT INTO app.credit_ledger (id, wallet_id, kind, amount_mc, balance_after_mc, label, ref_type, ref_id, idempotency_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, ids.New(), walletID, kind, amount, after, label, refType, refID, idem).Error
}

// Grant adds a credit bucket. Idempotent on (wallet, refID).
func (s *Service) Grant(ctx context.Context, workspaceID uuid.UUID, source string, amountMC int64, expires time.Time, refID, label string) error {
	return s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		gid := ids.New()
		res := s.db.Conn(ctx).Exec(`INSERT INTO app.credit_grants (id, wallet_id, source, amount_mc, remaining_mc, expires_at, ref_id)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (wallet_id, ref_id) DO NOTHING`, gid, w.ID, source, amountMC, amountMC, expires, refID)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error // already granted
		}
		bal := w.BalanceMC + amountMC
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET balance_mc = ?, updated_at = now() WHERE id = ?`, bal, w.ID).Error; err != nil {
			return err
		}
		return s.ledger(ctx, w.ID, "grant", amountMC, bal, label, "grant", &gid, "grant:"+refID+":"+w.ID.String())
	})
}

// EnsureDaily lazily grants today's free allowance (Asia/Dhaka day, no rollover). Cheap when already granted.
func (s *Service) EnsureDaily(ctx context.Context, workspaceID uuid.UUID, allowanceMC int64) error {
	if allowanceMC <= 0 {
		return nil
	}
	now := time.Now().In(Dhaka)
	day := now.Format("2006-01-02")
	var exists bool
	if err := s.db.Conn(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM app.credit_grants g JOIN app.credit_wallets w ON w.id = g.wallet_id
		WHERE w.workspace_id = ? AND g.ref_id = ?)`, workspaceID, "daily:"+day).Scan(&exists).Error; err != nil || exists {
		return err
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, Dhaka)
	return s.Grant(ctx, workspaceID, "daily", allowanceMC, midnight, "daily:"+day, "Daily free allowance")
}

type Hold struct {
	ID       uuid.UUID
	AmountMC int64
}

// Reserve places a hold for estimateMC. If the balance is short it holds what is available as long as
// that covers minMC (the caller then lowers max_output_tokens); otherwise credits.insufficient.
func (s *Service) Reserve(ctx context.Context, workspaceID, generationID uuid.UUID, estimateMC, minMC int64, priceID uuid.UUID, ttl time.Duration) (Hold, error) {
	var h Hold
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		avail := w.BalanceMC - w.HeldMC
		amt := min(estimateMC, avail)
		if amt < minMC {
			return apperr.New(apperr.CreditsInsufficent, "Not enough credits",
				map[string]any{"required_mc": minMC, "available_mc": avail})
		}
		h = Hold{ID: ids.New(), AmountMC: amt}
		if err := s.db.Conn(ctx).Exec(`INSERT INTO app.credit_holds (id, wallet_id, generation_id, amount_mc, price_id, status, expires_at)
			VALUES (?, ?, ?, ?, ?, 'active', ?)`, h.ID, w.ID, generationID, amt, priceID, time.Now().Add(ttl)).Error; err != nil {
			return err
		}
		return s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET held_mc = held_mc + ?, updated_at = now() WHERE id = ?`, amt, w.ID).Error
	})
	return h, err
}

// Settle captures min(actual, hold) and releases the rest. Idempotent: a second call is a no-op.
// Returns the amount actually charged.
func (s *Service) Settle(ctx context.Context, workspaceID, holdID uuid.UUID, actualMC int64, label string) (int64, error) {
	var charged int64
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		var hold struct {
			AmountMC     int64
			GenerationID uuid.UUID
		}
		res := s.db.Conn(ctx).Raw(`UPDATE app.credit_holds SET status = 'captured' WHERE id = ? AND status = 'active'
			RETURNING amount_mc, generation_id`, holdID).Scan(&hold)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error // already settled or released
		}
		charged = max(0, min(actualMC, hold.AmountMC))
		if err := s.debitGrants(ctx, w.ID, charged); err != nil {
			return err
		}
		bal := w.BalanceMC - charged
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET balance_mc = ?, held_mc = held_mc - ?, updated_at = now() WHERE id = ?`,
			bal, hold.AmountMC, w.ID).Error; err != nil {
			return err
		}
		if charged == 0 {
			return nil
		}
		return s.ledger(ctx, w.ID, "debit", -charged, bal, label, "generation", &hold.GenerationID, "settle:"+hold.GenerationID.String())
	})
	return charged, err
}

// debitGrants consumes grants in order: daily → plan → promo → top-up, each FIFO by expiry (00 §6.4).
func (s *Service) debitGrants(ctx context.Context, walletID uuid.UUID, amount int64) error {
	if amount == 0 {
		return nil
	}
	var grants []struct {
		ID          uuid.UUID
		RemainingMC int64
	}
	if err := s.db.Conn(ctx).Raw(`SELECT id, remaining_mc FROM app.credit_grants
		WHERE wallet_id = ? AND remaining_mc > 0 AND expires_at > now()
		ORDER BY CASE source WHEN 'daily' THEN 0 WHEN 'plan' THEN 1 WHEN 'promo' THEN 2 WHEN 'topup' THEN 3 ELSE 4 END, expires_at
		FOR UPDATE`, walletID).Scan(&grants).Error; err != nil {
		return err
	}
	left := amount
	for _, g := range grants {
		if left == 0 {
			break
		}
		take := min(left, g.RemainingMC)
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_grants SET remaining_mc = remaining_mc - ? WHERE id = ?`, take, g.ID).Error; err != nil {
			return err
		}
		left -= take
	}
	if left > 0 {
		return apperr.Wrap(fmt.Errorf("grants short by %d mc", left), "ledger invariant")
	}
	return nil
}

// Release frees a hold without charging (failure before the first token, moderation block).
func (s *Service) Release(ctx context.Context, workspaceID, holdID uuid.UUID) error {
	return s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		var amt int64
		res := s.db.Conn(ctx).Raw(`UPDATE app.credit_holds SET status = 'released' WHERE id = ? AND status = 'active' RETURNING amount_mc`, holdID).Scan(&amt)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		return s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET held_mc = held_mc - ?, updated_at = now() WHERE id = ?`, amt, w.ID).Error
	})
}

// SweepExpiredHolds releases holds whose owner crashed (01 §6.3 step 4). Run periodically.
func (s *Service) SweepExpiredHolds(ctx context.Context) (int, error) {
	var holds []struct {
		ID          uuid.UUID
		WorkspaceID uuid.UUID
	}
	if err := s.db.Conn(ctx).Raw(`SELECT h.id, w.workspace_id FROM app.credit_holds h JOIN app.credit_wallets w ON w.id = h.wallet_id
		WHERE h.status = 'active' AND h.expires_at < now() LIMIT 500`).Scan(&holds).Error; err != nil {
		return 0, err
	}
	for _, h := range holds {
		if err := s.Release(ctx, h.WorkspaceID, h.ID); err != nil {
			return 0, err
		}
	}
	return len(holds), nil
}

func (s *Service) TopupMC(ctx context.Context, workspaceID uuid.UUID) (int64, error) {
	var mc int64
	err := s.db.Conn(ctx).Raw(`SELECT COALESCE(SUM(g.remaining_mc), 0) FROM app.credit_grants g JOIN app.credit_wallets w ON w.id = g.wallet_id
		WHERE w.workspace_id = ? AND g.source = 'topup' AND g.expires_at > now()`, workspaceID).Scan(&mc).Error
	return mc, err
}

// ── read API ──────────────────────────────────────────────────────────────

type Bucket struct {
	Source      string    `json:"source"`
	RemainingMC int64     `json:"remaining_mc"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type WalletView struct {
	BalanceMC   int64    `json:"balance_mc"`
	HeldMC      int64    `json:"held_mc"`
	AvailableMC int64    `json:"available_mc"`
	Buckets     []Bucket `json:"buckets"`
}

func (s *Service) Wallet(ctx context.Context, workspaceID uuid.UUID) (WalletView, error) {
	var v WalletView
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID) // also expires due grants
		if err != nil {
			return err
		}
		v.BalanceMC, v.HeldMC, v.AvailableMC = w.BalanceMC, w.HeldMC, w.BalanceMC-w.HeldMC
		return s.db.Conn(ctx).Raw(`SELECT source, SUM(remaining_mc) AS remaining_mc, MIN(expires_at) AS expires_at
			FROM app.credit_grants WHERE wallet_id = ? AND remaining_mc > 0 AND expires_at > now()
			GROUP BY source ORDER BY MIN(expires_at)`, w.ID).Scan(&v.Buckets).Error
	})
	if v.Buckets == nil {
		v.Buckets = []Bucket{}
	}
	return v, err
}

type LedgerRow struct {
	ID             uuid.UUID  `json:"id"`
	Kind           string     `json:"kind"`
	AmountMC       int64      `json:"amount_mc"`
	BalanceAfterMC int64      `json:"balance_after_mc"`
	Label          string     `json:"label"`
	RefType        string     `json:"ref_type"`
	RefID          *uuid.UUID `json:"ref_id"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Ledger is keyset-paginated on the UUIDv7 id (newest first).
func (s *Service) Ledger(ctx context.Context, workspaceID uuid.UUID, cursor *uuid.UUID, limit int) ([]LedgerRow, *uuid.UUID, error) {
	q := s.db.Conn(ctx).Table("app.credit_ledger l").
		Select("l.id, l.kind, l.amount_mc, l.balance_after_mc, l.label, l.ref_type, l.ref_id, l.created_at").
		Joins("JOIN app.credit_wallets w ON w.id = l.wallet_id").Where("w.workspace_id = ?", workspaceID)
	if cursor != nil {
		q = q.Where("l.id < ?", *cursor)
	}
	var rows []LedgerRow
	if err := q.Order("l.id DESC").Limit(limit + 1).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	var next *uuid.UUID
	if len(rows) > limit {
		rows = rows[:limit]
		next = &rows[limit-1].ID
	}
	if rows == nil {
		rows = []LedgerRow{}
	}
	return rows, next, nil
}

// DailyEnsurer lets the HTTP layer top up today's allowance before showing the wallet.
type DailyEnsurer func(ctx context.Context, workspaceID uuid.UUID, riskTier string) error

func (s *Service) Register(authed *gin.RouterGroup, ensureDaily DailyEnsurer) {
	authed.GET("/credits/wallet", httpx.Handle(func(c *gin.Context) (WalletView, error) {
		p := httpx.P(c)
		if err := ensureDaily(c.Request.Context(), p.WorkspaceID, p.RiskTier); err != nil {
			return WalletView{}, err
		}
		return s.Wallet(c.Request.Context(), p.WorkspaceID)
	}))
	authed.GET("/credits/ledger", httpx.Handle(func(c *gin.Context) (any, error) {
		var cur *uuid.UUID
		if v := c.Query("cursor"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return nil, apperr.New(apperr.Validation, "bad cursor")
			}
			cur = &id
		}
		items, next, err := s.Ledger(c.Request.Context(), httpx.P(c).WorkspaceID, cur, 30)
		return gin.H{"items": items, "next_cursor": next}, err
	}))
}

// ── Admin operations (admin SPEC §4: AdjustTx, reversal) ─────────────────

// ledgerDone reports whether a ledger row with this idempotency key exists (re-driven admin actions are no-ops).
func (s *Service) ledgerDone(ctx context.Context, idem string) (bool, error) {
	var ok bool
	err := s.db.Conn(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM app.credit_ledger WHERE idempotency_key = ?)`, idem).Row().Scan(&ok)
	return ok, err
}

func (s *Service) adminLedger(ctx context.Context, walletID uuid.UUID, kind string, amount, after int64, label, refType string, refID *uuid.UUID, idem string, actor uuid.UUID) error {
	return s.db.Conn(ctx).Exec(`INSERT INTO app.credit_ledger (id, wallet_id, kind, amount_mc, balance_after_mc, label, ref_type, ref_id, idempotency_key, actor_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, ids.New(), walletID, kind, amount, after, label, refType, refID, idem, actor).Error
}

// Adjust applies a signed manual adjustment. Positive amounts create an 'adjust' grant valid for
// validity; negative amounts consume available (unheld) credits. Idempotent on idem.
func (s *Service) Adjust(ctx context.Context, workspaceID uuid.UUID, amountMC int64, label string, validity time.Duration, actor uuid.UUID, idem string) (int64, error) {
	if amountMC == 0 {
		return 0, apperr.New(apperr.Validation, "amount must not be zero")
	}
	var bal int64
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		bal = w.BalanceMC
		if done, err := s.ledgerDone(ctx, idem); err != nil || done {
			return err
		}
		var ref *uuid.UUID
		if amountMC > 0 {
			gid := ids.New()
			ref = &gid
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.credit_grants (id, wallet_id, source, amount_mc, remaining_mc, expires_at, ref_id)
				VALUES (?, ?, 'adjust', ?, ?, ?, ?)`, gid, w.ID, amountMC, amountMC, time.Now().Add(validity), idem).Error; err != nil {
				return err
			}
		} else {
			if avail := w.BalanceMC - w.HeldMC; -amountMC > avail {
				return apperr.New(apperr.Validation, "Deduction exceeds the available balance", map[string]any{"available_mc": avail})
			}
			if err := s.debitGrants(ctx, w.ID, -amountMC); err != nil {
				return err
			}
		}
		bal = w.BalanceMC + amountMC
		if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET balance_mc = ?, updated_at = now() WHERE id = ?`, bal, w.ID).Error; err != nil {
			return err
		}
		return s.adminLedger(ctx, w.ID, "adjust", amountMC, bal, label, "admin", ref, idem, actor)
	})
	return bal, err
}

// Reverse claws back the unused remainder of the grant identified by grantRef (refunds).
// Returns the amount reversed. Idempotent on idem.
// Reverse takes back unused credits of one grant. num/den scale the grant's original amount
// (1/1 = all of it, refunded/paid for a partial refund); the result is capped by what is unused and available.
func (s *Service) Reverse(ctx context.Context, workspaceID uuid.UUID, grantRef, label string, num, den int64, actor uuid.UUID, idem string) (int64, error) {
	if den <= 0 || num <= 0 || num > den {
		return 0, fmt.Errorf("credit.Reverse: bad fraction %d/%d", num, den)
	}
	var amt int64
	err := s.db.WithTx(ctx, func(ctx context.Context) error {
		w, err := s.lock(ctx, workspaceID)
		if err != nil {
			return err
		}
		if done, err := s.ledgerDone(ctx, idem); err != nil || done {
			return err
		}
		var g struct {
			ID          uuid.UUID
			AmountMC    int64
			RemainingMC int64
		}
		res := s.db.Conn(ctx).Raw(`SELECT id, amount_mc, remaining_mc FROM app.credit_grants WHERE wallet_id = ? AND ref_id = ? FOR UPDATE`, w.ID, grantRef).Scan(&g)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			share := (g.AmountMC*num + den - 1) / den // round up: never leave a fraction of refunded credit behind
			amt = max(0, min(share, g.RemainingMC, w.BalanceMC-w.HeldMC))
		}
		if amt > 0 {
			if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_grants SET remaining_mc = remaining_mc - ? WHERE id = ?`, amt, g.ID).Error; err != nil {
				return err
			}
			if err := s.db.Conn(ctx).Exec(`UPDATE app.credit_wallets SET balance_mc = balance_mc - ?, updated_at = now() WHERE id = ?`, amt, w.ID).Error; err != nil {
				return err
			}
		}
		var ref *uuid.UUID
		if res.RowsAffected > 0 {
			ref = &g.ID
		}
		return s.adminLedger(ctx, w.ID, "reversal", -amt, w.BalanceMC-amt, label, "grant", ref, idem, actor)
	})
	return amt, err
}
