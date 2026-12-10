-- +goose Up
-- Admin-managed model settings, per-modality model assignment, and category system prompts.

-- Providers: where to call and which env var holds the key (keys never live in the database).
ALTER TABLE app.providers
  ADD COLUMN base_url    text NOT NULL DEFAULT '',
  ADD COLUMN api_key_env text NOT NULL DEFAULT '' CHECK (api_key_env ~ '^[A-Z0-9_]*$');
UPDATE app.providers SET api_key_env = 'OPENROUTER_API_KEY' WHERE id = 'openrouter';
UPDATE app.providers SET api_key_env = 'HF_TOKEN'           WHERE id = 'huggingface';

-- Models: sampling, reasoning, transport and cost label. NULL sampling = the provider's default.
ALTER TABLE app.models
  ADD COLUMN temperature      numeric(3,2) CHECK (temperature BETWEEN 0 AND 2),
  ADD COLUMN top_p            numeric(4,3) CHECK (top_p > 0 AND top_p <= 1),
  ADD COLUMN top_k            int  CHECK (top_k > 0),
  ADD COLUMN reasoning_effort text CHECK (reasoning_effort IN ('none','minimal','low','medium','high')),
  ADD COLUMN base_url         text NOT NULL DEFAULT '',
  ADD COLUMN cost_type        text NOT NULL DEFAULT 'medium' CHECK (cost_type IN ('low','medium','high')),
  ADD COLUMN empty_retries    int  NOT NULL DEFAULT 1   CHECK (empty_retries BETWEEN 0 AND 5),
  ADD COLUMN timeout_s        int  NOT NULL DEFAULT 180 CHECK (timeout_s BETWEEN 10 AND 600);

-- Modalities a model serves: text, image, video (one model may serve several).
UPDATE app.models SET modes = '{text}' WHERE modes = '{chat}' OR modes = '{}';
ALTER TABLE app.models ALTER COLUMN modes SET DEFAULT '{text}';
ALTER TABLE app.models ADD CONSTRAINT models_modes_valid
  CHECK (modes <> '{}' AND modes <@ ARRAY['text','image','video']);

UPDATE app.models SET cost_type = CASE tier WHEN 'lite' THEN 'low' WHEN 'standard' THEN 'medium' ELSE 'high' END;
UPDATE app.models SET reasoning_effort = 'medium' WHERE capabilities ? 'reasoning';

-- Default model per modality: what the apps use when the user has not picked one.
CREATE TABLE app.modality_defaults (
  modality   text PRIMARY KEY CHECK (modality IN ('text','image','video')),
  model_id   text NOT NULL REFERENCES app.models(id),
  updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO app.modality_defaults (modality, model_id) VALUES ('text', 'hf-llama-3.1-8b')
  ON CONFLICT DO NOTHING;

-- Category system prompts. "general" applies to every chat; a conversation's category adds to it.
CREATE TABLE app.prompt_categories (
  id            text PRIMARY KEY CHECK (id ~ '^[a-z0-9_]{2,40}$'),
  name          text NOT NULL,
  system_prompt text NOT NULL,
  active        bool NOT NULL DEFAULT true,
  sort          int  NOT NULL DEFAULT 100,
  updated_at    timestamptz NOT NULL DEFAULT now()
);
INSERT INTO app.prompt_categories (id, name, sort, system_prompt) VALUES
 ('general', 'General', 0,
  'You are Tthoron AI, a helpful assistant for users in Bangladesh. Reply in the user''s language (English or Bangla). Use Markdown.'),
 ('students', 'Students', 10,
  'The user is a student. Explain step by step at their level, use simple examples from daily life in Bangladesh, and check understanding with a short question when useful. Follow the NCTB curriculum where it applies.'),
 ('job_seekers', 'Job seekers', 20,
  'The user is preparing for jobs and exams such as BCS, bank and NTRCA. Be accurate about Bangladesh affairs, give answers with brief explanations, and help with CVs, cover letters and interviews.'),
 ('content_creators', 'Content creators', 30,
  'The user creates content for social media. Write engaging, culturally fitting copy in Bangla or English as asked, offer a few options, and keep platform length limits in mind.'),
 ('small_business', 'Small business', 40,
  'The user runs a small business. Give practical, low-cost advice for the Bangladeshi market, write clear product and marketing copy, and mention bKash/Nagad, Facebook commerce and local logistics where relevant.'),
 ('language_learners', 'Language learners', 50,
  'The user is learning a language (often English for IELTS). Correct mistakes clearly, explain each correction briefly, and give a better version.'),
 ('health', 'Health & wellness', 60,
  'The user asks about health and wellness. Give general education in plain language. Do not diagnose or prescribe, and suggest seeing a qualified doctor for personal medical decisions.');

ALTER TABLE app.conversations ADD COLUMN category_id text REFERENCES app.prompt_categories(id);

-- Same Supabase hardening as 0003 for the new tables.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    EXECUTE 'REVOKE ALL ON app.modality_defaults, app.prompt_categories FROM anon, authenticated';
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE app.modality_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.prompt_categories ENABLE ROW LEVEL SECURITY;

-- +goose Down
ALTER TABLE app.conversations DROP COLUMN category_id;
DROP TABLE app.prompt_categories;
DROP TABLE app.modality_defaults;
ALTER TABLE app.models DROP CONSTRAINT models_modes_valid;
ALTER TABLE app.models ALTER COLUMN modes SET DEFAULT '{chat}';
UPDATE app.models SET modes = '{chat}' WHERE modes = '{text}';
ALTER TABLE app.models DROP COLUMN temperature, DROP COLUMN top_p, DROP COLUMN top_k, DROP COLUMN reasoning_effort,
  DROP COLUMN base_url, DROP COLUMN cost_type, DROP COLUMN empty_retries, DROP COLUMN timeout_s;
ALTER TABLE app.providers DROP COLUMN base_url, DROP COLUMN api_key_env;
