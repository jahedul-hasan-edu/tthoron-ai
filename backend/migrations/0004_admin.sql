-- +goose Up
-- Admin console (admin SPEC §7): admin identity, sessions, dual-control approvals, append-only audit log,
-- and app settings for remote config.

CREATE TABLE app.admin_users (
  id            uuid PRIMARY KEY,
  email         citext UNIQUE NOT NULL,
  display_name  text NOT NULL DEFAULT '',
  roles         text[] NOT NULL,
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
  totp_enc      bytea,              -- AES-GCM(ADMIN_TOTP_KEY, secret); NULL until enrolled
  totp_pending  bytea,              -- enrolment in progress
  last_login_at timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (roles <@ ARRAY['support','finance','trust_safety','catalog','superadmin']::text[] AND cardinality(roles) > 0)
);

CREATE TABLE app.admin_sessions (
  id            uuid PRIMARY KEY,
  admin_user_id uuid NOT NULL REFERENCES app.admin_users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_seen_at  timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL,
  revoked_at    timestamptz,
  ip            inet,
  user_agent    text NOT NULL DEFAULT ''
);
CREATE INDEX admin_sessions_user ON app.admin_sessions (admin_user_id) WHERE revoked_at IS NULL;

CREATE TABLE app.admin_approvals (
  id           uuid PRIMARY KEY,
  action       text NOT NULL,
  payload      jsonb NOT NULL,
  payload_hash bytea NOT NULL,
  reason       text NOT NULL,
  requested_by uuid NOT NULL REFERENCES app.admin_users(id),
  requested_at timestamptz NOT NULL DEFAULT now(),
  status       text NOT NULL CHECK (status IN ('pending','approved','rejected','expired','executed','failed')),
  decided_by   uuid REFERENCES app.admin_users(id),
  decided_at   timestamptz,
  decision_note text,
  executed_at  timestamptz,
  expires_at   timestamptz NOT NULL,
  error        text,
  CHECK (decided_by IS NULL OR decided_by <> requested_by)   -- dual control, enforced in the DB too
);
CREATE INDEX admin_approvals_queue ON app.admin_approvals (status, requested_at DESC) WHERE status IN ('pending','failed');

CREATE TABLE app.audit_logs (
  id          uuid NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  actor_type  text NOT NULL CHECK (actor_type IN ('user','admin','system')),
  actor_id    uuid,
  action      text NOT NULL,
  target_type text NOT NULL DEFAULT '',
  target_id   text NOT NULL DEFAULT '',
  ip          inet,
  meta        jsonb NOT NULL DEFAULT '{}',
  PRIMARY KEY (created_at, id)
) PARTITION BY RANGE (created_at);
CREATE TABLE app.audit_logs_default PARTITION OF app.audit_logs DEFAULT;
CREATE INDEX audit_logs_actor  ON app.audit_logs (actor_id, created_at DESC);
CREATE INDEX audit_logs_target ON app.audit_logs (target_type, target_id, created_at DESC);
CREATE INDEX audit_logs_action ON app.audit_logs (action, created_at DESC);

-- Append-only: block UPDATE/DELETE for everyone (role grants do the same in managed deployments).
-- +goose StatementBegin
CREATE FUNCTION app.audit_logs_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'audit_logs is append-only'; END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_logs_no_update BEFORE UPDATE OR DELETE ON app.audit_logs
  FOR EACH ROW EXECUTE FUNCTION app.audit_logs_immutable();

CREATE TABLE app.app_settings (
  key        text PRIMARY KEY,
  value      jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by uuid
);
INSERT INTO app.app_settings (key, value) VALUES
  ('maintenance',      '{"enabled": false, "message": ""}'),
  ('min_app_version',  '"0.1.0"'),
  ('payment_gateways', '{"fake": true, "sslcommerz": false, "bkash": false, "nagad": false}');

INSERT INTO app.feature_flags (key, rules) VALUES
  ('feature.image', '{"enabled": false}'),
  ('feature.video', '{"enabled": false}'),
  ('feature.weave', '{"enabled": false}')
ON CONFLICT (key) DO NOTHING;

ALTER TABLE app.users ADD COLUMN suspended_until timestamptz;

-- RLS deny-all on new tables (0003 rationale).
ALTER TABLE app.admin_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.admin_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.admin_approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.app_settings ENABLE ROW LEVEL SECURITY;

-- +goose Down
ALTER TABLE app.users DROP COLUMN suspended_until;
DROP TABLE app.app_settings;
DROP TABLE app.audit_logs;
DROP FUNCTION app.audit_logs_immutable();
DROP TABLE app.admin_approvals;
DROP TABLE app.admin_sessions;
DROP TABLE app.admin_users;
DELETE FROM app.feature_flags WHERE key IN ('feature.image','feature.video','feature.weave');
