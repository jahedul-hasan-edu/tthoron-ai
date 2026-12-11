-- +goose Up
-- Registered devices (push notifications). A user has many; users.device_id points at the primary
-- one by devices.id (our key), never by the platform's own identifier (devices.device_id).
CREATE TABLE app.devices (
  id          uuid PRIMARY KEY,
  user_id     uuid NOT NULL REFERENCES app.users(id) ON DELETE CASCADE,
  token       text NOT NULL DEFAULT '' CHECK (length(token) <= 4096),
  platform    text NOT NULL CHECK (platform IN ('android','ios')),
  device_id   text NOT NULL CHECK (length(device_id) BETWEEN 1 AND 200),
  is_active   boolean NOT NULL DEFAULT true,
  user_ip     inet,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, platform, device_id)
);
CREATE INDEX devices_user_idx ON app.devices (user_id, created_at DESC);
CREATE INDEX devices_token_idx ON app.devices (token) WHERE token <> '';

ALTER TABLE app.users ADD COLUMN device_id uuid REFERENCES app.devices(id) ON DELETE SET NULL;

-- A user's primary device must be one of that user's devices.
-- +goose StatementBegin
CREATE FUNCTION app.users_device_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.device_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM app.devices d WHERE d.id = NEW.device_id AND d.user_id = NEW.id) THEN
    RAISE EXCEPTION 'device % does not belong to user %', NEW.device_id, NEW.id USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER users_device_owner BEFORE INSERT OR UPDATE OF device_id ON app.users
  FOR EACH ROW EXECUTE FUNCTION app.users_device_owner();

-- A device never moves to another user (that would orphan someone's primary device).
-- +goose StatementBegin
CREATE FUNCTION app.devices_owner_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.user_id <> OLD.user_id THEN
    RAISE EXCEPTION 'a device cannot change owner' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER devices_owner_fixed BEFORE UPDATE OF user_id ON app.devices
  FOR EACH ROW EXECUTE FUNCTION app.devices_owner_fixed();

-- Same Supabase hardening as 0003.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    EXECUTE 'REVOKE ALL ON app.devices FROM anon, authenticated';
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE app.devices ENABLE ROW LEVEL SECURITY;

-- +goose Down
DROP TRIGGER users_device_owner ON app.users;
DROP FUNCTION app.users_device_owner();
ALTER TABLE app.users DROP COLUMN device_id;
DROP TABLE app.devices;
DROP FUNCTION app.devices_owner_fixed();
