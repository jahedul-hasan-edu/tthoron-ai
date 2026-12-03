// Command migrate applies the embedded goose migrations: migrate [up|down|status|reset].
// It uses DB_MIGRATOR_DSN (falls back to DB_DSN). On Supabase use the direct or session
// connection (port 5432) for migrations, never the transaction pooler.
package main

import (
	"database/sql"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"

	"tthoron/backend/migrations"
)

func main() {
	_ = godotenv.Load()
	dsn := os.Getenv("DB_MIGRATOR_DSN")
	if dsn == "" {
		dsn = os.Getenv("DB_DSN")
	}
	if dsn == "" {
		fail(fmt.Errorf("set DB_MIGRATOR_DSN or DB_DSN"))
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
