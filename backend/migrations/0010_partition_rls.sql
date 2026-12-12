-- +goose Up
-- Partitions keep their own RLS flag: a partition queried directly ignores its parent's setting.
-- Enable RLS (no policies = no rows for non-owner roles) on every app partition that lacks it:
-- audit_logs_default and the monthly usage_events partitions. db.EnsurePartitions does the same
-- for partitions it creates later. The API connects as the owner, so its queries are unaffected.
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN
    SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'app' AND c.relispartition AND c.relkind IN ('r', 'p') AND NOT c.relrowsecurity
  LOOP
    EXECUTE format('ALTER TABLE app.%I ENABLE ROW LEVEL SECURITY', r.relname);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- Intentionally empty: turning RLS off again would only weaken access control.
SELECT 1;
