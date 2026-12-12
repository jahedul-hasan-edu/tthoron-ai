-- +goose Up
-- Provider API keys entered in the admin console, sealed with AES-256-GCM (PROVIDER_KEYS_KEY) by the
-- API before they reach the database. Only ciphertext is stored; the API never returns it. When
-- empty, the gateway falls back to the env var named in api_key_env.
ALTER TABLE app.providers ADD COLUMN api_key_enc bytea CHECK (api_key_enc IS NULL OR octet_length(api_key_enc) BETWEEN 29 AND 8192);

-- +goose Down
ALTER TABLE app.providers DROP COLUMN api_key_enc;
