-- +goose Up
-- Baseline schema for the Core MVP slice (01 §5.2). Portable: plain PostgreSQL ≥ 14,
-- no extensions beyond citext and pg_trgm (both available on every major managed Postgres).
CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE SCHEMA IF NOT EXISTS app;

-- identity ------------------------------------------------------------------
CREATE TABLE app.users (
  id            uuid PRIMARY KEY,
  display_name  text NOT NULL DEFAULT '',
  email         citext UNIQUE,
  phone_e164    text UNIQUE,
  locale        text NOT NULL DEFAULT 'en' CHECK (locale IN ('en','bn')),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','restricted','suspended','deleted')),
  risk_tier     text NOT NULL DEFAULT 'standard' CHECK (risk_tier IN ('trusted','standard','limited')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  deleted_at    timestamptz
);

CREATE TABLE app.sessions (
  id                  uuid PRIMARY KEY,
  user_id             uuid NOT NULL REFERENCES app.users(id),
  device_id           uuid NOT NULL,
  family_id           uuid NOT NULL,
  refresh_hash        bytea NOT NULL UNIQUE,
  user_agent          text NOT NULL DEFAULT '',
  expires_at          timestamptz NOT NULL,
  absolute_expires_at timestamptz NOT NULL,
  revoked_at          timestamptz,
  replaced_by         uuid,
  ip                  inet,
  created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_active ON app.sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_family ON app.sessions (family_id);

-- tenancy -------------------------------------------------------------------
CREATE TABLE app.workspaces (
  id         uuid PRIMARY KEY,
  kind       text NOT NULL CHECK (kind IN ('personal','team')),
  name       text NOT NULL,
  owner_id   uuid NOT NULL REFERENCES app.users(id),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workspaces_one_personal ON app.workspaces (owner_id) WHERE kind = 'personal';
CREATE TABLE app.workspace_members (
  workspace_id uuid NOT NULL REFERENCES app.workspaces(id),
  user_id      uuid NOT NULL REFERENCES app.users(id),
  role         text NOT NULL CHECK (role IN ('owner','admin','member')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, user_id)
);

-- catalog -------------------------------------------------------------------
CREATE TABLE app.providers (
  id     text PRIMARY KEY,
  name   text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  config jsonb NOT NULL DEFAULT '{}'
);
CREATE TABLE app.models (
  id                 text PRIMARY KEY,
  provider_id        text NOT NULL REFERENCES app.providers(id),
  provider_model_id  text NOT NULL,
  display_name       text NOT NULL,
  description        text NOT NULL DEFAULT '',
  tier               text NOT NULL CHECK (tier IN ('lite','standard','frontier')),
  modes              text[] NOT NULL DEFAULT '{chat}',
  capabilities       jsonb NOT NULL DEFAULT '{}',
  context_window     int NOT NULL,
  max_output         int NOT NULL,
  status             text NOT NULL DEFAULT 'active' CHECK (status IN ('active','degraded','disabled')),
  sort               int NOT NULL DEFAULT 100,
  fallback_model_ids text[] NOT NULL DEFAULT '{}'
);
CREATE TABLE app.model_prices (
  id                  uuid PRIMARY KEY,
  model_id            text NOT NULL REFERENCES app.models(id),
  effective_from      timestamptz NOT NULL,
  in_mc_per_1k        bigint NOT NULL,
  cached_in_mc_per_1k bigint NOT NULL DEFAULT 0,
  out_mc_per_1k       bigint NOT NULL,
  image_mc            bigint NOT NULL DEFAULT 0,
  page_mc             bigint NOT NULL DEFAULT 0,
  tool_mc             bigint NOT NULL DEFAULT 0,
  provider_cost       jsonb NOT NULL DEFAULT '{}',
  UNIQUE (model_id, effective_from)
);

-- plans & billing -----------------------------------------------------------
CREATE TABLE app.plans (
  id                 text PRIMARY KEY,
  name               text NOT NULL,
  rank               int NOT NULL,
  price_poisha       bigint NOT NULL,
  period             text NOT NULL DEFAULT 'month',
  monthly_credits_mc bigint NOT NULL DEFAULT 0,
  entitlements       jsonb NOT NULL,
  active             bool NOT NULL DEFAULT true,
  version            int NOT NULL DEFAULT 1
);
CREATE TABLE app.products (
  id            text PRIMARY KEY,
  kind          text NOT NULL CHECK (kind IN ('topup')),
  price_poisha  bigint NOT NULL,
  credits_mc    bigint NOT NULL,
  validity_days int NOT NULL DEFAULT 365,
  active        bool NOT NULL DEFAULT true
);
CREATE TABLE app.subscriptions (
  id                   uuid PRIMARY KEY,
  workspace_id         uuid NOT NULL REFERENCES app.workspaces(id),
  plan_id              text NOT NULL REFERENCES app.plans(id),
  status               text NOT NULL CHECK (status IN ('active','past_due','cancelled','expired')),
  current_period_start timestamptz NOT NULL,
  current_period_end   timestamptz NOT NULL,
  cancel_at_period_end bool NOT NULL DEFAULT false,
  gateway              text NOT NULL,
  agreement_ref        text,
  created_at           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX subscriptions_one_live ON app.subscriptions (workspace_id) WHERE status IN ('active','past_due');

CREATE TABLE app.payment_intents (
  id                uuid PRIMARY KEY,
  workspace_id      uuid NOT NULL REFERENCES app.workspaces(id),
  user_id           uuid NOT NULL REFERENCES app.users(id),
  purpose           text NOT NULL CHECK (purpose IN ('topup','subscription')),
  ref_id            text NOT NULL,
  amount_poisha     bigint NOT NULL CHECK (amount_poisha >= 500),   -- minimum wallet purchase ৳5 (00 §5)
  credits_mc        bigint NOT NULL DEFAULT 0,
  currency          char(3) NOT NULL DEFAULT 'BDT',
  gateway           text NOT NULL,
  gateway_ref       text,
  gateway_fee_poisha bigint NOT NULL DEFAULT 0,
  status            text NOT NULL CHECK (status IN ('created','pending','succeeded','failed','cancelled','expired','review','refunded','partially_refunded','disputed')),
  idempotency_key   text NOT NULL,
  expires_at        timestamptz NOT NULL,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (gateway, gateway_ref),
  UNIQUE (user_id, idempotency_key)
);
CREATE INDEX payment_intents_reconcile ON app.payment_intents (status, created_at) WHERE status IN ('created','pending');
CREATE TABLE app.payment_events (
  id               uuid PRIMARY KEY,
  gateway          text NOT NULL,
  gateway_event_id text NOT NULL,
  intent_id        uuid REFERENCES app.payment_intents(id),
  kind             text NOT NULL,
  payload          jsonb NOT NULL,
  verified         bool NOT NULL,
  received_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (gateway, gateway_event_id)
);

-- credits -------------------------------------------------------------------
CREATE TABLE app.credit_wallets (
  id           uuid PRIMARY KEY,
  workspace_id uuid NOT NULL UNIQUE REFERENCES app.workspaces(id),
  balance_mc   bigint NOT NULL DEFAULT 0,
  held_mc      bigint NOT NULL DEFAULT 0,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (balance_mc >= 0),
  CHECK (held_mc >= 0 AND held_mc <= balance_mc)
) WITH (fillfactor = 85);
CREATE TABLE app.credit_grants (
  id           uuid PRIMARY KEY,
  wallet_id    uuid NOT NULL REFERENCES app.credit_wallets(id),
  source       text NOT NULL CHECK (source IN ('daily','plan','promo','topup','adjust')),
  amount_mc    bigint NOT NULL,
  remaining_mc bigint NOT NULL CHECK (remaining_mc >= 0),
  expires_at   timestamptz NOT NULL,
  ref_id       text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (wallet_id, ref_id)
);
CREATE INDEX credit_grants_consume ON app.credit_grants (wallet_id, expires_at) WHERE remaining_mc > 0;
CREATE TABLE app.credit_holds (
  id            uuid PRIMARY KEY,
  wallet_id     uuid NOT NULL REFERENCES app.credit_wallets(id),
  generation_id uuid NOT NULL UNIQUE,
  amount_mc     bigint NOT NULL,
  price_id      uuid,
  status        text NOT NULL CHECK (status IN ('active','captured','released','expired')),
  expires_at    timestamptz NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX credit_holds_sweep ON app.credit_holds (expires_at) WHERE status = 'active';
CREATE TABLE app.credit_ledger (
  id               uuid PRIMARY KEY,
  wallet_id        uuid NOT NULL REFERENCES app.credit_wallets(id),
  kind             text NOT NULL CHECK (kind IN ('grant','debit','refund','expire','adjust','reversal')),
  amount_mc        bigint NOT NULL,
  balance_after_mc bigint NOT NULL,
  label            text NOT NULL DEFAULT '',
  ref_type         text NOT NULL,
  ref_id           uuid,
  idempotency_key  text NOT NULL UNIQUE,
  actor_id         uuid,
  created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX credit_ledger_page ON app.credit_ledger (wallet_id, id DESC);

-- chat ----------------------------------------------------------------------
CREATE TABLE app.conversations (
  id              uuid PRIMARY KEY,
  workspace_id    uuid NOT NULL REFERENCES app.workspaces(id),
  user_id         uuid NOT NULL REFERENCES app.users(id),
  title           text NOT NULL DEFAULT '',
  mode            text NOT NULL DEFAULT 'chat',
  model_id        text REFERENCES app.models(id),
  head_message_id uuid,
  pinned          bool NOT NULL DEFAULT false,
  archived        bool NOT NULL DEFAULT false,
  last_message_at timestamptz NOT NULL DEFAULT now(),
  created_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at      timestamptz
) WITH (fillfactor = 85);
CREATE INDEX conversations_desk ON app.conversations (user_id, last_message_at DESC) WHERE deleted_at IS NULL AND NOT archived;
CREATE INDEX conversations_title_trgm ON app.conversations USING gin (title gin_trgm_ops);

CREATE TABLE app.messages (
  id              uuid PRIMARY KEY,
  conversation_id uuid NOT NULL REFERENCES app.conversations(id),
  parent_id       uuid,
  role            text NOT NULL CHECK (role IN ('system','user','assistant','tool')),
  content         text NOT NULL DEFAULT '',
  parts           jsonb NOT NULL DEFAULT '[]',
  model_id        text,
  status          text NOT NULL CHECK (status IN ('complete','streaming','cancelled','interrupted','failed','blocked')),
  generation_id   uuid,
  in_tokens       int NOT NULL DEFAULT 0,
  out_tokens      int NOT NULL DEFAULT 0,
  credits_mc      bigint NOT NULL DEFAULT 0,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX messages_history ON app.messages (conversation_id, id DESC);
CREATE INDEX messages_parent ON app.messages (parent_id);

CREATE TABLE app.generations (
  id             uuid PRIMARY KEY,
  workspace_id   uuid NOT NULL,
  user_id        uuid NOT NULL,
  conversation_id uuid,
  message_id     uuid,
  kind           text NOT NULL CHECK (kind IN ('chat','image','video','compare')),
  model_id       text NOT NULL,
  status         text NOT NULL CHECK (status IN ('queued','running','complete','cancelled','interrupted','failed')),
  hold_id        uuid,
  error_code     text,
  fallback_from  text,
  started_at     timestamptz NOT NULL DEFAULT now(),
  first_token_at timestamptz,
  finished_at    timestamptz
);
CREATE INDEX generations_live ON app.generations (user_id) WHERE status IN ('queued','running');

-- usage ---------------------------------------------------------------------
CREATE TABLE app.usage_events (
  id                       uuid NOT NULL,
  occurred_at              timestamptz NOT NULL,
  workspace_id             uuid NOT NULL,
  user_id                  uuid NOT NULL,
  generation_id            uuid,
  model_id                 text NOT NULL,
  provider                 text NOT NULL,
  mode                     text NOT NULL,
  in_tokens                int NOT NULL DEFAULT 0,
  out_tokens               int NOT NULL DEFAULT 0,
  credits_mc               bigint NOT NULL DEFAULT 0,
  provider_cost_usd_micros bigint NOT NULL DEFAULT 0,
  ttft_ms                  int,
  latency_ms               int,
  status                   text NOT NULL,
  PRIMARY KEY (occurred_at, id)
) PARTITION BY RANGE (occurred_at);
-- Monthly partitions are created ahead by the app at boot (platform/db partitions); the default
-- partition guarantees inserts never fail if the job is late.
CREATE TABLE app.usage_events_default PARTITION OF app.usage_events DEFAULT;
CREATE INDEX usage_events_user ON app.usage_events (user_id, occurred_at DESC);

-- ops -----------------------------------------------------------------------
CREATE TABLE app.idempotency_keys (
  user_id      uuid NOT NULL,
  key          text NOT NULL,
  route        text NOT NULL,
  request_hash bytea NOT NULL,
  status       int NOT NULL,
  response     bytea NOT NULL,
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (user_id, key)
);
CREATE TABLE app.feature_flags (
  key        text PRIMARY KEY,
  rules      jsonb NOT NULL DEFAULT '{}',
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE app.fx_rates (
  day                date PRIMARY KEY,
  usd_bdt            numeric(12,4) NOT NULL,
  effective_usd_bdt  numeric(12,4) NOT NULL,   -- mid-market + exchange spread + bank charges (00 §6.2)
  openrouter_fee_pct numeric(5,2) NOT NULL DEFAULT 5.5
);
CREATE TABLE app.infra_costs (
  month                 date PRIMARY KEY,
  storage_vm_bdt_poisha bigint NOT NULL
);

-- +goose Down
DROP SCHEMA app CASCADE;
