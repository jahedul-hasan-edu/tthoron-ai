-- +goose Up
-- Catalog seed: Bronze · Silver · Gold (00 §5), wallet top-ups (min ৳5), providers, and a starter model lineup.
-- Prices are illustrative (00 §6.2) and live only in data, never in code.

INSERT INTO app.providers (id, name) VALUES
  ('openrouter',  'OpenRouter'),
  ('huggingface', 'Hugging Face');

-- Plans. entitlements keys are read by internal/modules/entitlement.
INSERT INTO app.plans (id, name, rank, price_poisha, monthly_credits_mc, entitlements) VALUES
 ('bronze', 'Bronze', 0, 0, 0, '{
   "features": {"text": true, "image": false, "video": false},
   "tiers": ["lite"], "upstreams": ["huggingface"],
   "daily_allowance_mc": 40000, "concurrency": 1, "rpm": 6, "max_input_tokens": 8000,
   "images_per_day": 0, "videos_per_day": 0, "weave_max": 0, "agents": 1, "devices": 2, "retention_days": 90}'),
 ('silver', 'Silver', 1, 44900, 5000000, '{
   "features": {"text": true, "image": true, "video": false},
   "tiers": ["lite","standard"], "upstreams": ["openrouter"],
   "daily_allowance_mc": 0, "concurrency": 2, "rpm": 20, "max_input_tokens": 32000,
   "images_per_day": 60, "videos_per_day": 0, "weave_max": 2, "agents": 5, "devices": 2, "retention_days": 0}'),
 ('gold', 'Gold', 2, 144900, 18000000, '{
   "features": {"text": true, "image": true, "video": true},
   "tiers": ["lite","standard","frontier"], "upstreams": ["openrouter"],
   "daily_allowance_mc": 0, "concurrency": 4, "rpm": 40, "max_input_tokens": 128000,
   "images_per_day": 200, "videos_per_day": 10, "weave_max": 3, "agents": 25, "devices": 3, "retention_days": 0}');

-- Wallet top-up packs (credits_mc = credits × 1000). Custom amounts ≥ ৳5 are priced at 10 credits per ৳1.
INSERT INTO app.products (id, kind, price_poisha, credits_mc) VALUES
  ('topup_5',    'topup',    500,     50000),
  ('topup_100',  'topup',  10000,   1000000),
  ('topup_300',  'topup',  30000,   3150000),
  ('topup_500',  'topup',  50000,   5400000),
  ('topup_1000', 'topup', 100000,  11200000);

-- Models. Bronze runs open-source models on Hugging Face; Silver/Gold reach premium models via OpenRouter.
INSERT INTO app.models (id, provider_id, provider_model_id, display_name, description, tier, capabilities, context_window, max_output, sort) VALUES
 ('hf-llama-3.1-8b', 'huggingface', 'meta-llama/Llama-3.1-8B-Instruct', 'Llama 3.1 8B', 'Fast open-source model', 'lite', '{"open_source": true, "bangla": false}', 32000, 2048, 10),
 ('hf-qwen-2.5-7b',  'huggingface', 'Qwen/Qwen2.5-7B-Instruct',        'Qwen 2.5 7B',  'Open-source, good at code', 'lite', '{"open_source": true, "code": true}', 32000, 2048, 11),
 ('or-gpt-4o-mini',  'openrouter',  'openai/gpt-4o-mini',               'GPT-4o mini',  'Fast and inexpensive', 'lite', '{"vision": true}', 128000, 4096, 20),
 ('or-gemini-flash', 'openrouter',  'google/gemini-2.0-flash-001',      'Gemini Flash', 'Fast multimodal model', 'lite', '{"vision": true, "bangla": true}', 128000, 4096, 21),
 ('or-claude-sonnet','openrouter',  'anthropic/claude-sonnet-4',        'Claude Sonnet','Balanced flagship model', 'standard', '{"vision": true, "code": true, "bangla": true}', 200000, 8192, 30),
 ('or-gpt-4o',       'openrouter',  'openai/gpt-4o',                    'GPT-4o',       'Mainstream flagship', 'standard', '{"vision": true}', 128000, 8192, 31),
 ('or-claude-opus',  'openrouter',  'anthropic/claude-opus-4',          'Claude Opus',  'Top reasoning model', 'frontier', '{"vision": true, "code": true, "reasoning": true, "bangla": true}', 200000, 8192, 40);

-- Model prices in millicredits per 1k tokens (1 credit ≈ ৳0.10).
INSERT INTO app.model_prices (id, model_id, effective_from, in_mc_per_1k, out_mc_per_1k) VALUES
 ('01930000-0000-7000-8000-000000000001', 'hf-llama-3.1-8b',  '2026-01-01', 300,   1500),
 ('01930000-0000-7000-8000-000000000002', 'hf-qwen-2.5-7b',   '2026-01-01', 300,   1500),
 ('01930000-0000-7000-8000-000000000003', 'or-gpt-4o-mini',   '2026-01-01', 400,   2000),
 ('01930000-0000-7000-8000-000000000004', 'or-gemini-flash',  '2026-01-01', 350,   1800),
 ('01930000-0000-7000-8000-000000000005', 'or-claude-sonnet', '2026-01-01', 3000, 12000),
 ('01930000-0000-7000-8000-000000000006', 'or-gpt-4o',        '2026-01-01', 2500, 10000),
 ('01930000-0000-7000-8000-000000000007', 'or-claude-opus',   '2026-01-01', 15000, 60000);

INSERT INTO app.feature_flags (key, rules) VALUES ('free_topup_unlocks_standard', '{"enabled": true}');

-- +goose Down
DELETE FROM app.feature_flags; DELETE FROM app.model_prices; DELETE FROM app.models;
DELETE FROM app.products; DELETE FROM app.plans; DELETE FROM app.providers;
