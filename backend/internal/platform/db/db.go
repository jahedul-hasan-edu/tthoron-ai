// Package db owns the single pgxpool per process, GORM on top of it, and the TxManager (01 §8, platform/db SPEC).
//
// Portability: nothing here is Supabase-specific. The only knob that changes between hosts is
// the pooler mode, inferred from the DSN or set with DB_POOLER_MODE:
//   - none/session (direct Postgres on any cloud, Supabase :5432): cached prepared statements.
//   - transaction (Supabase/PgBouncer :6543): unnamed statements, GORM PrepareStmt off.
//
// All SQL is schema-qualified (app.*), so no search_path is needed — poolers drop startup params.
package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tthoron/backend/internal/config"
	"tthoron/backend/internal/pkg/apperr"
)

type DB struct {
	Pool *pgxpool.Pool
	Gorm *gorm.DB
}

func Open(ctx context.Context, cfg config.Config, log *slog.Logger) (*DB, error) {
	pc, err := pgxpool.ParseConfig(cfg.DB.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse db.dsn: %w", err)
	}
	pc.MaxConns = cfg.DB.MaxConns
	pc.MinConns = 1
	pc.MaxConnLifetime = 45 * time.Minute
	pc.MaxConnLifetimeJitter = 5 * time.Minute
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.HealthCheckPeriod = 30 * time.Second
	if cfg.DB.Pooler == config.PoolerTransaction {
		pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	} else {
		pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheStatement
		pc.ConnConfig.StatementCacheCapacity = 512
	}
	if cfg.DB.Pooler == config.PoolerNone {
		// Role-level guards (01 §8.4). Behind a pooler these must be set with ALTER ROLE instead.
		pc.ConnConfig.RuntimeParams["statement_timeout"] = "3000"
		pc.ConnConfig.RuntimeParams["lock_timeout"] = "2000"
		pc.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "10000"
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db ping: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	g, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		SkipDefaultTransaction: true,
		PrepareStmt:            false, // pgx's statement cache already prepares per connection (BE-STD-14)
		Logger:                 logger.Default.LogMode(logger.Warn),
		TranslateError:         true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}
	log.Info("db connected", "pooler_mode", cfg.DB.Pooler, "max_conns", cfg.DB.MaxConns)
	return &DB{Pool: pool, Gorm: g}, nil
}

func (d *DB) Close() { d.Pool.Close() }

// ── TxManager (backend/SPEC §6) ─────────────────────────────────────────────────

type txKey struct{}

// Conn returns the ambient transaction if there is one, otherwise base. Repositories always call this.
func (d *DB) Conn(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx
	}
	return d.Gorm.WithContext(ctx)
}

// WithTx runs fn in a READ COMMITTED transaction, joining an ambient one if present.
// Serialization failures and deadlocks (40001, 40P01) are retried up to 3 times with jitter.
func (d *DB) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = d.Gorm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(context.WithValue(ctx, txKey{}, tx))
		})
		if !retryable(err) {
			return err
		}
		time.Sleep(time.Duration(10+rand.IntN(40)) * time.Millisecond)
	}
	return err
}

func retryable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01")
}

// IsUnique reports a unique-violation, optionally on a named constraint.
func IsUnique(err error, constraint string) bool {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" {
		return errors.Is(err, gorm.ErrDuplicatedKey) && constraint == ""
	}
	return constraint == "" || pe.ConstraintName == constraint
}

// NotFound maps gorm.ErrRecordNotFound to apperr.NotFound.
func NotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.New(apperr.NotFound, "not found")
	}
	return err
}

// EnsurePartitions creates monthly usage_events partitions 3 months ahead (01 §5.4).
// It is idempotent and safe to run at every boot; a real deployment also runs it as a periodic job.
func (d *DB) EnsurePartitions(ctx context.Context) error {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= 3; i++ {
		from := start.AddDate(0, i, 0)
		to := from.AddDate(0, 1, 0)
		name := fmt.Sprintf("usage_events_%04d%02d", from.Year(), from.Month())
		var exists bool
		if err := d.Pool.QueryRow(ctx, `SELECT to_regclass('app.'||$1) IS NOT NULL`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		// A row for this month may already sit in the default partition; skip rather than fail.
		var inDefault bool
		if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM app.usage_events_default WHERE occurred_at >= $1 AND occurred_at < $2)`, from, to).Scan(&inDefault); err != nil {
			return err
		}
		if inDefault {
			continue
		}
		sql := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS app.%s PARTITION OF app.usage_events FOR VALUES FROM ('%s') TO ('%s')`,
			name, from.Format(time.RFC3339), to.Format(time.RFC3339))
		if _, err := d.Pool.Exec(ctx, sql); err != nil {
			return err
		}
		// A partition does not inherit its parent's RLS flag (see migration 0010).
		if _, err := d.Pool.Exec(ctx, fmt.Sprintf(`ALTER TABLE app.%s ENABLE ROW LEVEL SECURITY`, name)); err != nil {
			return err
		}
	}
	return nil
}
