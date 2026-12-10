-- +goose Up
-- Short-lived state kept in Postgres so the API needs no Redis: rate-limit counters, OTP challenges,
-- idempotency markers and the session denylist (app.ephemeral), plus per-user concurrency slots
-- (app.ephemeral_slots). Rows carry their own expiry; readers ignore expired rows and the API sweeps
-- them periodically. Tables are logged (not UNLOGGED) so the session denylist survives a crash.
CREATE TABLE app.ephemeral (
  key        text PRIMARY KEY,
  val        text NOT NULL DEFAULT '',
  h          jsonb NOT NULL DEFAULT '{}'::jsonb,
  n          bigint NOT NULL DEFAULT 0,
  expires_at timestamptz NOT NULL
);
CREATE INDEX ephemeral_expires_idx ON app.ephemeral (expires_at);

CREATE TABLE app.ephemeral_slots (
  user_key   text NOT NULL,
  id         text NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (user_key, id)
);
CREATE INDEX ephemeral_slots_expires_idx ON app.ephemeral_slots (expires_at);

-- Same Supabase hardening as 0003 for the new tables.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    EXECUTE 'REVOKE ALL ON app.ephemeral, app.ephemeral_slots FROM anon, authenticated';
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE app.ephemeral ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.ephemeral_slots ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TABLE app.ephemeral_slots;
DROP TABLE app.ephemeral;
