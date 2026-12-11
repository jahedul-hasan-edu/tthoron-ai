// Package app is the composition root: it builds every module and wires the cross-module ports (backend/SPEC §4).
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/modules/admin"
	"tthoron/backend/internal/modules/auth"
	"tthoron/backend/internal/modules/catalog"
	"tthoron/backend/internal/modules/chat"
	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/modules/entitlement"
	"tthoron/backend/internal/modules/gateway"
	"tthoron/backend/internal/modules/payment"
	"tthoron/backend/internal/modules/subscription"
	"tthoron/backend/internal/modules/usage"
	"tthoron/backend/internal/modules/user"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
	"tthoron/backend/internal/platform/mailer"
	"tthoron/backend/internal/platform/phone"
	"tthoron/backend/internal/platform/redisx"
)

type App struct {
	cfg    config.Config
	log    *slog.Logger
	db     *db.DB
	rdb    redisx.Store
	credit *credit.Service
	admin  *admin.Service
	srv    *http.Server
	asrv   *http.Server
}

func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	d, err := db.Open(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	if err := d.EnsurePartitions(ctx); err != nil {
		log.Warn("partition maintenance failed (inserts still go to the default partition)", "err", err)
	}
	var r redisx.Store
	switch {
	case cfg.RedisURL == "" && cfg.StateStore == "memory":
		log.Warn("STATE_STORE=memory: using the in-memory store (single-instance local dev only)")
		r = redisx.NewMemory()
	case cfg.RedisURL == "":
		r = redisx.NewPostgres(d.Pool, log, 5*time.Minute)
	default:
		if r, err = redisx.OpenRedis(ctx, cfg.RedisURL); err != nil {
			return nil, err
		}
	}

	cat := catalog.New(d)
	crd := credit.New(d)
	sub := subscription.New(d, cat, crd)
	ent := entitlement.New(cat, sub, crd)
	usr := user.New(d, crd, ent)
	var chans auth.Channels
	if cfg.Mail.ResendKey != "" {
		chans.Mail = mailer.NewResend(cfg.Mail.ResendKey, cfg.Mail.From)
	}
	if cfg.Phone.SMSNetBDKey != "" {
		sms := phone.NewSMSNetBD(cfg.Phone.SMSNetBDKey, cfg.Phone.SMSSenderID, 5*time.Minute)
		chans.SMS = sms
		go func() { // startup check: catches a wrong key or an empty balance before users do
			cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if bal, err := sms.Balance(cctx); err != nil {
				log.Error("sms.net.bd balance check failed: SMS sign-in may not work", "err", err)
			} else if bal < 50 {
				log.Warn("sms.net.bd balance is low", "balance_bdt", bal)
			} else {
				log.Info("sms.net.bd ready", "balance_bdt", bal)
			}
		}()
	}
	if cfg.Phone.WAToken != "" {
		chans.WhatsApp = phone.NewWhatsApp(cfg.Phone.WAToken, cfg.Phone.WAPhoneID, cfg.Phone.WATemplate, cfg.Phone.WALang)
	}
	au := auth.New(cfg, d, r, chans, usr, log)
	pay := payment.New(cfg, d, cat, crd, sub)
	gw := gateway.New(cfg, log)
	ch := chat.New(d, r, cat, ent, crd, gw, log)
	use := usage.New(d)

	engine := httpx.NewEngine(log, cfg.WebOrigins, cfg.TrustedProxies)
	engine.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	engine.GET("/readyz", func(c *gin.Context) {
		cctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := d.Pool.Ping(cctx); err != nil {
			c.JSON(503, gin.H{"ok": false, "db": err.Error()})
			return
		}
		if err := r.Ping(cctx); err != nil {
			c.JSON(503, gin.H{"ok": false, "redis": err.Error()})
			return
		}
		c.JSON(200, gin.H{"ok": true})
	})

	v1 := engine.Group("/v1")
	authed := v1.Group("", httpx.Auth(au))

	ensureDaily := func(ctx context.Context, ws uuid.UUID, risk string) error {
		set, err := ent.For(ctx, ws, risk)
		if err != nil {
			return err
		}
		return crd.EnsureDaily(ctx, ws, set.DailyAllowanceMC)
	}

	au.Register(v1, authed)
	usr.Register(authed)
	cat.Register(v1, authed)
	crd.Register(authed, ensureDaily)
	sub.Register(authed)
	if cfg.IsLocal() {
		pay.Register(engine, authed) // fake gateway only outside staging/prod
	} else {
		log.Warn("no real payment gateway adapter is configured yet; payment routes are disabled")
	}
	ch.Register(authed)
	use.Register(authed)
	adm := admin.New(cfg, d, r, au, cat, crd, sub, log)
	v1.GET("/config", httpx.Handle(func(c *gin.Context) (any, error) { return adm.PublicConfig(c.Request.Context()) }))

	return &App{cfg: cfg, log: log, db: d, rdb: r, credit: crd, admin: adm,
		srv:  &http.Server{Addr: cfg.HTTPAddr, Handler: engine, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 120 * time.Second},
		asrv: &http.Server{Addr: cfg.Admin.Addr, Handler: adm.Engine(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 120 * time.Second}}, nil
}

// Run serves until ctx is cancelled, then drains (01 §7.8, simplified).
func (a *App) Run(ctx context.Context) error {
	go a.sweeper(ctx)
	errc := make(chan error, 2)
	for name, srv := range map[string]*http.Server{"api": a.srv, "admin api": a.asrv} {
		go func() {
			a.log.Info(name+" listening", "addr", srv.Addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	a.log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := errors.Join(a.srv.Shutdown(sctx), a.asrv.Shutdown(sctx))
	_ = a.rdb.Close()
	a.db.Close()
	return err
}

// sweeper releases holds left by crashed instances (00 §6.3 step 4).
func (a *App) sweeper(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := a.credit.SweepExpiredHolds(ctx); err != nil {
				a.log.Error("hold sweep failed", "err", err)
			} else if n > 0 {
				a.log.Warn("released expired holds", "count", n)
			}
			if n, err := a.admin.ExpireApprovals(ctx); err != nil {
				a.log.Error("approval expiry failed", "err", err)
			} else if n > 0 {
				a.log.Info("expired stale approvals", "count", n)
			}
			if time.Now().Minute() == 0 {
				if _, err := a.admin.PruneSessions(ctx); err != nil {
					a.log.Error("admin session prune failed", "err", err)
				}
			}
		}
	}
}
