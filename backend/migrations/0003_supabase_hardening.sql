-- +goose Up
-- 01 §8.9: on Supabase, keep app tables away from the auto-generated Data API.
-- This is conditional, so the same migration runs unchanged on any other Postgres
-- (RDS, Cloud SQL, Azure, Neon, self-hosted) where the anon/authenticated roles do not exist.
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    EXECUTE 'REVOKE ALL ON SCHEMA app FROM anon, authenticated';
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA app FROM anon, authenticated';
  END IF;
  -- RLS with no policies = deny-all for any role that is not the table owner (defense in depth).
  FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = 'app' LOOP
    EXECUTE format('ALTER TABLE app.%I ENABLE ROW LEVEL SECURITY', r.tablename);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = 'app' LOOP
    EXECUTE format('ALTER TABLE app.%I DISABLE ROW LEVEL SECURITY', r.tablename);
  END LOOP;
END $$;
-- +goose StatementEnd
