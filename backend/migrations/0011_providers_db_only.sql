-- +goose Up
-- Providers are managed only in this table (admin console): no env fallbacks. The two seeded
-- providers got their base URL from env until now, so store it here, then drop the column that
-- named an env variable holding the key. Keys live sealed in api_key_enc (migration 0009).
UPDATE app.providers SET base_url = 'https://openrouter.ai/api/v1'      WHERE id = 'openrouter'  AND base_url = '';
UPDATE app.providers SET base_url = 'https://router.huggingface.co/v1'  WHERE id = 'huggingface' AND base_url = '';
ALTER TABLE app.providers DROP COLUMN api_key_env;

-- +goose Down
ALTER TABLE app.providers ADD COLUMN api_key_env text NOT NULL DEFAULT '' CHECK (api_key_env ~ '^[A-Z0-9_]*$');
UPDATE app.providers SET api_key_env = 'OPENROUTER_API_KEY' WHERE id = 'openrouter';
UPDATE app.providers SET api_key_env = 'HF_TOKEN'           WHERE id = 'huggingface';
