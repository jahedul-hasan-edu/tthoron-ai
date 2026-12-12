// Command admin bootstraps console operators (there is no self-signup):
//
//	go run ./cmd/admin create --email you@example.com --roles superadmin [--name "Your Name"]
//	go run ./cmd/admin list
//	go run ./cmd/admin reset-totp --email you@example.com
//
// Later admins are created from the console, where role grants need a second admin's approval.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tthoron/backend/internal/config"
)

var roles = []string{"support", "finance", "trust_safety", "catalog", "superadmin"}

func main() {
	env, err := config.ReadEnv()
	if err != nil {
		fail(err)
	}
	if len(os.Args) < 2 {
		usage()
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, env.DBDSN)
	if err != nil {
		fail(err)
	}
	defer conn.Close(ctx)

	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	email := fs.String("email", "", "admin email")
	name := fs.String("name", "", "display name")
	roleList := fs.String("roles", "", "comma-separated: "+strings.Join(roles, ","))
	_ = fs.Parse(os.Args[2:])
	*email = strings.ToLower(strings.TrimSpace(*email))

	switch os.Args[1] {
	case "create":
		rs := strings.Split(*roleList, ",")
		for _, r := range rs {
			if !slices.Contains(roles, r) {
				fail(fmt.Errorf("unknown role %q (want %s)", r, strings.Join(roles, ",")))
			}
		}
		if !strings.Contains(*email, "@") {
			fail(fmt.Errorf("--email is required"))
		}
		id, _ := uuid.NewV7()
		if _, err := conn.Exec(ctx, `INSERT INTO app.admin_users (id, email, display_name, roles) VALUES ($1, $2, $3, $4)`, id, *email, *name, rs); err != nil {
			fail(err)
		}
		audit(ctx, conn, "admin.bootstrap_create", id.String(), map[string]any{"roles": rs})
		fmt.Printf("created admin %s (%s) roles=%s\nSign in at /admin: email code, then enrol an authenticator app.\n", *email, id, strings.Join(rs, ","))
	case "reset-totp":
		tag, err := conn.Exec(ctx, `UPDATE app.admin_users SET totp_enc = NULL, totp_pending = NULL WHERE email = $1`, *email)
		if err != nil {
			fail(err)
		}
		if tag.RowsAffected() == 0 {
			fail(fmt.Errorf("no admin with that email"))
		}
		_, _ = conn.Exec(ctx, `UPDATE app.admin_sessions SET revoked_at = now() WHERE revoked_at IS NULL AND admin_user_id = (SELECT id FROM app.admin_users WHERE email = $1)`, *email)
		audit(ctx, conn, "admin.bootstrap_reset_totp", *email, nil)
		fmt.Println("authenticator reset; the next sign-in enrols a new one")
	case "list":
		rows, err := conn.Query(ctx, `SELECT email::text, array_to_string(roles, ','), status, totp_enc IS NOT NULL FROM app.admin_users ORDER BY created_at`)
		if err != nil {
			fail(err)
		}
		for rows.Next() {
			var e, r, st string
			var enrolled bool
			if err := rows.Scan(&e, &r, &st, &enrolled); err != nil {
				fail(err)
			}
			fmt.Printf("%-36s %-28s %-8s totp=%v\n", e, r, st, enrolled)
		}
	default:
		usage()
	}
}

func audit(ctx context.Context, conn *pgx.Conn, action, target string, meta map[string]any) {
	if meta == nil {
		meta = map[string]any{}
	}
	id, _ := uuid.NewV7()
	_, err := conn.Exec(ctx, `INSERT INTO app.audit_logs (id, actor_type, action, target_type, target_id, meta) VALUES ($1, 'system', $2, 'admin', $3, $4)`,
		id, action, target, meta)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: audit write failed:", err)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: admin create --email E --roles r1,r2 [--name N] | admin list | admin reset-totp --email E")
	os.Exit(2)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "admin:", err)
	os.Exit(1)
}
