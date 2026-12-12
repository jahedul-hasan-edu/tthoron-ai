// Command migrate applies the embedded goose migrations: migrate [up|down|status|reset].
// It uses APP_CONFIG db.migrator_dsn (falls back to db.dsn). On Supabase use the direct or session
// connection (port 5432) for migrations, never the transaction pooler.
package main

import (
	"database/sql"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"tthoron/backend/internal/config"
	"tthoron/backend/migrations"
)

func main() {
	env, err := config.ReadEnv()
	if err != nil {
		fail(err)
	}
	dsn := env.MigratorDSN()
	if dsn == "" {
		fail(fmt.Errorf("set db.migrator_dsn or db.dsn in APP_CONFIG"))
	}
	cmd := "up"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	cc, err := pgx.ParseConfig(dsn)
	if err != nil {
		fail(err)
	}
	cc.DefaultQueryExecMode = pgx.QueryExecModeExec // safe behind any pooler
	var db *sql.DB = stdlib.OpenDB(*cc)
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	goose.SetTableName("app_goose_db_version")
	if err := goose.SetDialect("postgres"); err != nil {
		fail(err)
	}
	if err := goose.Run(cmd, db, "."); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "migrate:", err)
	os.Exit(1)
}
