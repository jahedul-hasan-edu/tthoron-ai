# migrations — Implementation Spec

> Folder: `backend/migrations/` · Parent: 01 §5, §8.6, §8.8, §8.9 · Backlog: BE-005 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The schema of `app.*`: tables, constraints, indexes, partitions, roles, and grants.
- Supabase hardening.
- Seed reference data.

Migrations run only via `cmd/migrate` (role `app_migrator`), as a pre-deploy job (deploy spec).

**Does NOT own:**
- River's table definitions. River's own migrator (`rivermigrate`) runs from `cmd/migrate` **first**, into schema **`app`** (so `queue.InsertTx` works on the shared `search_path=app` connection), before any goose migration.
- Runtime data backfills. These are batched River jobs (01 §8.8).
- `AutoMigrate`, which is forbidden (01 §8.2).

## 2. Files to create

goose SQL, versioned `NNNNN_name.sql`. Each file has `-- +goose Up` and `-- +goose Down`. Index files use `-- +goose NO TRANSACTION`.

```
00001_extensions_schema.sql        00010_usage_trust_ops.sql
00002_roles_grants.sql             00011_partition_functions.sql
00003_identity.sql                 00012_ledger_guards.sql
00004_tenancy.sql                  00013_supabase_hardening.sql      (no-op unless Supabase roles exist)
00005_catalog.sql                  00014_seed_reference.sql
00006_billing.sql                  00100_idx_identity.sql            (NO TRANSACTION, CONCURRENTLY)
00007_credits.sql                  00101_idx_chat.sql                (NO TRANSACTION, CONCURRENTLY)
00008_chat.sql                     00102_idx_billing_credits.sql     (NO TRANSACTION, CONCURRENTLY)
00009_content.sql                  00103_idx_content.sql             (NO TRANSACTION, CONCURRENTLY)
                                   00104_idx_partitioned.sql         (parent indexes; non-concurrent by necessity)
00015…00029 module-owned additions (§3.1)  00105_idx_additions.sql (NO TRANSACTION, CONCURRENTLY)
Planned (Phase 2/3): 002xx_promos_referrals.sql, 003xx_byok_keys.sql
```

## 3. Domain model — baseline DDL

Conventions (01 §5.1):
- `id uuid` is app-generated v7. PG18 may use `DEFAULT uuidv7()`.
- `timestamptz DEFAULT now()`.
- `text` + `CHECK` for enums.
- `bigint` for `*_mc` and `*_poisha`.

```sql
-- 00001
CREATE SCHEMA IF NOT EXISTS app;
CREATE EXTENSION IF NOT EXISTS citext; CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS vector;  -- pgvector ≥ 0.8 (halfvec, iterative scan)
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;  -- requires shared_preload_libraries (infra)

-- 00003 identity
CREATE TABLE app.users (id uuid PRIMARY KEY, display_name text CHECK (char_length(display_name) <= 80),
  email citext UNIQUE, phone_e164 text UNIQUE CHECK (phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
  locale text NOT NULL DEFAULT 'en' CHECK (locale IN ('en','bn')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','restricted','suspended','deleted')),
  risk_tier text NOT NULL DEFAULT 'standard' CHECK (risk_tier IN ('trusted','standard','limited')),
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz);
CREATE TABLE app.auth_identities (id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE,
  provider text NOT NULL CHECK (provider IN ('google','phone','email')), subject text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (provider, subject));
CREATE TABLE app.devices (id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE,
  install_id text NOT NULL, platform text NOT NULL DEFAULT 'android', app_version text, model text, push_token text,
  integrity jsonb, integrity_checked_at timestamptz, last_seen_at timestamptz NOT NULL DEFAULT now(), UNIQUE (user_id, install_id));
CREATE TABLE app.sessions (id uuid PRIMARY KEY, user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE,
  device_id uuid NOT NULL REFERENCES app.devices ON DELETE CASCADE, family_id uuid NOT NULL, refresh_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL, absolute_expires_at timestamptz NOT NULL, revoked_at timestamptz, replaced_by uuid,
  ip inet, created_at timestamptz NOT NULL DEFAULT now(), CHECK (expires_at <= absolute_expires_at));
ALTER TABLE app.sessions SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.01);

-- 00004 tenancy  (owner SET NULL: workspace + wallet + ledger outlive a deleted user, 01 §4.2)
CREATE TABLE app.workspaces (id uuid PRIMARY KEY, kind text NOT NULL CHECK (kind IN ('personal','team')),
  name text NOT NULL CHECK (char_length(name) <= 80), owner_id uuid REFERENCES app.users ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.workspace_members (workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE, role text NOT NULL CHECK (role IN ('owner','admin','member')),
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (workspace_id, user_id));

-- 00005 catalog
CREATE TABLE app.providers (id text PRIMARY KEY, name text NOT NULL,
  status text NOT NULL DEFAULT 'disabled' CHECK (status IN ('enabled','degraded','disabled')), config jsonb NOT NULL DEFAULT '{}');
CREATE TABLE app.models (id text PRIMARY KEY, provider_id text NOT NULL REFERENCES app.providers ON DELETE RESTRICT,
  provider_model_id text NOT NULL, display_name text NOT NULL, tier text NOT NULL CHECK (tier IN ('lite','standard','frontier')),
  modes text[] NOT NULL, capabilities jsonb NOT NULL DEFAULT '{}', context_window int NOT NULL CHECK (context_window > 0),
  max_output int NOT NULL CHECK (max_output > 0), status text NOT NULL DEFAULT 'disabled' CHECK (status IN ('enabled','degraded','disabled')),
  sort int NOT NULL DEFAULT 0, fallback_model_ids text[] NOT NULL DEFAULT '{}');
CREATE TABLE app.model_prices (id uuid PRIMARY KEY, model_id text NOT NULL REFERENCES app.models ON DELETE RESTRICT,
  effective_from timestamptz NOT NULL, in_mc_per_1k bigint NOT NULL CHECK (in_mc_per_1k >= 0),
  cached_in_mc_per_1k bigint NOT NULL CHECK (cached_in_mc_per_1k >= 0), out_mc_per_1k bigint NOT NULL CHECK (out_mc_per_1k >= 0),
  image_mc bigint NOT NULL DEFAULT 0, page_mc bigint NOT NULL DEFAULT 0, tool_mc bigint NOT NULL DEFAULT 0,
  provider_cost jsonb NOT NULL, UNIQUE (model_id, effective_from));
CREATE TABLE app.plans (id text PRIMARY KEY CHECK (id IN ('bronze','starter','pro','team')), name text NOT NULL,
  price_poisha bigint NOT NULL CHECK (price_poisha >= 0), period text NOT NULL CHECK (period IN ('day','month')),
  monthly_credits_mc bigint NOT NULL CHECK (monthly_credits_mc >= 0), entitlements jsonb NOT NULL, active bool NOT NULL DEFAULT true, version int NOT NULL DEFAULT 1);
CREATE TABLE app.products (id text PRIMARY KEY, kind text NOT NULL CHECK (kind = 'topup'), price_poisha bigint NOT NULL CHECK (price_poisha > 0),
  credits_mc bigint NOT NULL CHECK (credits_mc > 0), validity_days int NOT NULL CHECK (validity_days > 0), active bool NOT NULL DEFAULT true);
CREATE TABLE app.fx_rates (day date PRIMARY KEY, usd_bdt numeric(12,4) NOT NULL CHECK (usd_bdt > 0));

-- 00006 billing  (financial rows: RESTRICT on workspace; user SET NULL)
CREATE TABLE app.subscriptions (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE RESTRICT,
  plan_id text NOT NULL REFERENCES app.plans, status text NOT NULL CHECK (status IN ('active','past_due','expired')),
  current_period_start timestamptz NOT NULL, current_period_end timestamptz NOT NULL, cancel_at_period_end bool NOT NULL DEFAULT false,
  gateway text, agreement_ref bytea /* envelope-encrypted (01 §9.3) */, created_at timestamptz NOT NULL DEFAULT now(), CHECK (current_period_end > current_period_start));
CREATE UNIQUE INDEX subscriptions_one_live ON app.subscriptions (workspace_id) WHERE status IN ('active','past_due');
CREATE TABLE app.payment_intents (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE RESTRICT,
  user_id uuid REFERENCES app.users ON DELETE SET NULL, purpose text NOT NULL CHECK (purpose IN ('topup','subscription')), ref_id text NOT NULL,
  amount_poisha bigint NOT NULL CHECK (amount_poisha > 0), currency char(3) NOT NULL DEFAULT 'BDT' CHECK (currency = 'BDT'),
  gateway text NOT NULL CHECK (gateway IN ('bkash','sslcommerz','nagad','play')), gateway_ref text,
  status text NOT NULL CHECK (status IN ('created','pending','succeeded','failed','cancelled','refunded','disputed')),
  idempotency_key text NOT NULL, expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE (gateway, gateway_ref), UNIQUE (user_id, idempotency_key));
CREATE TABLE app.payment_events (id uuid PRIMARY KEY, gateway text NOT NULL, gateway_event_id text NOT NULL,
  intent_id uuid REFERENCES app.payment_intents ON DELETE RESTRICT, kind text NOT NULL, payload jsonb NOT NULL,
  verified bool NOT NULL, received_at timestamptz NOT NULL DEFAULT now(), UNIQUE (gateway, gateway_event_id));
CREATE TABLE app.invoice_counters (fy int PRIMARY KEY, last int NOT NULL DEFAULT 0);   -- sequential per BD fiscal year (pkg/clock)
CREATE TABLE app.invoices (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE RESTRICT,
  intent_id uuid NOT NULL UNIQUE REFERENCES app.payment_intents ON DELETE RESTRICT, number text NOT NULL UNIQUE,
  amount_poisha bigint NOT NULL, vat_poisha bigint NOT NULL CHECK (vat_poisha >= 0 AND vat_poisha <= amount_poisha),
  issued_at timestamptz NOT NULL DEFAULT now(), pdf_key text);

-- 00007 credits  (01 §5.5; wallet CHECKs are the last line of defence)
CREATE TABLE app.credit_wallets (id uuid PRIMARY KEY, workspace_id uuid NOT NULL UNIQUE REFERENCES app.workspaces ON DELETE RESTRICT,
  balance_mc bigint NOT NULL DEFAULT 0, held_mc bigint NOT NULL DEFAULT 0, updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (balance_mc >= 0), CHECK (held_mc >= 0 AND held_mc <= balance_mc)) WITH (fillfactor = 85);
CREATE TABLE app.credit_grants (id uuid PRIMARY KEY, wallet_id uuid NOT NULL REFERENCES app.credit_wallets ON DELETE RESTRICT,
  source text NOT NULL CHECK (source IN ('daily','plan','promo','referral','topup','refund','adjust')),
  amount_mc bigint NOT NULL CHECK (amount_mc > 0), remaining_mc bigint NOT NULL CHECK (remaining_mc >= 0 AND remaining_mc <= amount_mc),
  expires_at timestamptz NOT NULL, ref_id text, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.credit_holds (id uuid PRIMARY KEY, wallet_id uuid NOT NULL REFERENCES app.credit_wallets ON DELETE RESTRICT,
  generation_id uuid NOT NULL UNIQUE, amount_mc bigint NOT NULL CHECK (amount_mc > 0), price_id uuid REFERENCES app.model_prices,
  status text NOT NULL CHECK (status IN ('active','captured','released','expired')), expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.credit_ledger (id uuid PRIMARY KEY, wallet_id uuid NOT NULL REFERENCES app.credit_wallets ON DELETE RESTRICT,
  kind text NOT NULL CHECK (kind IN ('grant','debit','refund','expire','adjust','reversal')), amount_mc bigint NOT NULL CHECK (amount_mc <> 0),
  balance_after_mc bigint NOT NULL CHECK (balance_after_mc >= 0), ref_type text NOT NULL, ref_id uuid,
  idempotency_key text NOT NULL UNIQUE, actor_id uuid /* no FK: survives user deletion */, created_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE app.credit_holds SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.01);
ALTER TABLE app.credit_wallets SET (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.01);

-- 00008 chat  (content tables CASCADE from user/workspace)
CREATE TABLE app.conversations (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE, agent_version_id uuid, title text CHECK (char_length(title) <= 200),
  mode text NOT NULL CHECK (mode IN ('chat','write','code','image','docs','agent')), model_id text REFERENCES app.models ON DELETE SET NULL,
  head_message_id uuid, pinned bool NOT NULL DEFAULT false, archived bool NOT NULL DEFAULT false, summary text, summary_upto_id uuid,
  last_message_at timestamptz NOT NULL DEFAULT now(), created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz) WITH (fillfactor = 85);
CREATE TABLE app.messages (id uuid PRIMARY KEY, conversation_id uuid NOT NULL REFERENCES app.conversations ON DELETE CASCADE,
  parent_id uuid REFERENCES app.messages ON DELETE CASCADE, role text NOT NULL CHECK (role IN ('user','assistant','tool','system')),
  content text COMPRESSION lz4 NOT NULL DEFAULT '', parts jsonb, model_id text,
  status text NOT NULL CHECK (status IN ('complete','streaming','failed','cancelled','interrupted')), generation_id uuid,
  in_tokens int, out_tokens int, credits_mc bigint, created_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE app.conversations ADD CONSTRAINT conversations_head_fk FOREIGN KEY (head_message_id)
  REFERENCES app.messages ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE app.generations (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE, parent_id uuid REFERENCES app.generations ON DELETE CASCADE,
  kind text NOT NULL CHECK (kind IN ('chat','agent','compare','compare_lane','image','doc_ingest')), lane smallint, model_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('queued','running','complete','cancelled','failed','interrupted')),
  hold_id uuid, error_code text, fallback_from text, started_at timestamptz NOT NULL DEFAULT now(), first_token_at timestamptz, finished_at timestamptz);
ALTER TABLE app.generations SET (autovacuum_vacuum_scale_factor = 0.02);

-- 00009 content
CREATE TABLE app.files (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  user_id uuid REFERENCES app.users ON DELETE SET NULL, purpose text NOT NULL CHECK (purpose IN ('attachment','knowledge','image_input')),
  name text NOT NULL CHECK (char_length(name) <= 255), mime text NOT NULL, size_bytes bigint NOT NULL CHECK (size_bytes > 0),
  sha256 bytea NOT NULL CHECK (octet_length(sha256) = 32), storage_key text NOT NULL,
  status text NOT NULL CHECK (status IN ('uploaded','scanning','processing','ready','rejected','failed')), pages int, error text,
  created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz);
CREATE TABLE app.document_chunks (id uuid PRIMARY KEY, file_id uuid NOT NULL REFERENCES app.files ON DELETE CASCADE,
  workspace_id uuid NOT NULL, ord int NOT NULL, page_from int, page_to int, content text NOT NULL,
  tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED, embedding halfvec(1536), UNIQUE (file_id, ord));
CREATE TABLE app.images (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES app.users ON DELETE CASCADE, generation_id uuid, prompt text NOT NULL CHECK (char_length(prompt) <= 4000),
  model_id text NOT NULL, width int NOT NULL, height int NOT NULL, storage_key text NOT NULL, thumb_key text, blurhash text,
  safety jsonb, created_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz);
CREATE TABLE app.agents (id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES app.workspaces ON DELETE CASCADE,
  owner_id uuid REFERENCES app.users ON DELETE SET NULL, name text NOT NULL CHECK (char_length(name) <= 60), description text,
  avatar text, visibility text NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','workspace','public')),
  current_version_id uuid, status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','blocked')),
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.agent_versions (id uuid PRIMARY KEY, agent_id uuid NOT NULL REFERENCES app.agents ON DELETE CASCADE,
  version int NOT NULL CHECK (version > 0), instructions text NOT NULL CHECK (char_length(instructions) <= 8000),
  model_id text NOT NULL REFERENCES app.models, tools jsonb NOT NULL DEFAULT '[]', knowledge_file_ids uuid[] NOT NULL DEFAULT '{}',
  params jsonb NOT NULL DEFAULT '{}', starters text[] NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (agent_id, version));
ALTER TABLE app.agents ADD FOREIGN KEY (current_version_id) REFERENCES app.agent_versions ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE app.conversations ADD FOREIGN KEY (agent_version_id) REFERENCES app.agent_versions ON DELETE SET NULL;

-- 00010 usage, trust, ops  (no FKs on partitioned/evidence tables: cheap inserts, survive deletions)
CREATE TABLE app.usage_events (id uuid NOT NULL, occurred_at timestamptz NOT NULL, workspace_id uuid NOT NULL, user_id uuid,
  generation_id uuid NOT NULL, model_id text NOT NULL, provider text NOT NULL, mode text NOT NULL, in_tokens int NOT NULL DEFAULT 0,
  cached_in_tokens int NOT NULL DEFAULT 0, out_tokens int NOT NULL DEFAULT 0, reasoning_tokens int NOT NULL DEFAULT 0,
  images smallint NOT NULL DEFAULT 0, pages int NOT NULL DEFAULT 0, credits_mc bigint NOT NULL, provider_cost_usd_micros bigint NOT NULL,
  ttft_ms int, latency_ms int, status text NOT NULL, fallback_from text, app_version text, PRIMARY KEY (occurred_at, id)
) PARTITION BY RANGE (occurred_at);
CREATE TABLE app.usage_daily (workspace_id uuid NOT NULL, user_id uuid NOT NULL, day date NOT NULL, model_id text NOT NULL, mode text NOT NULL,
  requests int NOT NULL, in_tokens bigint NOT NULL, out_tokens bigint NOT NULL, images int NOT NULL, credits_mc bigint NOT NULL,
  PRIMARY KEY (workspace_id, user_id, day, model_id, mode));
CREATE TABLE app.moderation_events (id uuid PRIMARY KEY, user_id uuid NOT NULL, generation_id uuid,
  stage text NOT NULL CHECK (stage IN ('input','output','image')), categories jsonb NOT NULL, action text NOT NULL CHECK (action IN ('allow','warn','block')),
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.user_strikes (user_id uuid PRIMARY KEY REFERENCES app.users ON DELETE CASCADE, count int NOT NULL DEFAULT 0,
  last_at timestamptz, restricted_until timestamptz);
CREATE TABLE app.abuse_reports (id uuid PRIMARY KEY, reporter_id uuid, target_type text NOT NULL CHECK (target_type IN ('message','image','agent','user')),
  target_id uuid NOT NULL, reason text NOT NULL, note text CHECK (char_length(note) <= 1000),
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','actioned','dismissed')), created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE app.audit_logs (id uuid NOT NULL, created_at timestamptz NOT NULL, actor_type text NOT NULL CHECK (actor_type IN ('user','admin','system')),
  actor_id uuid, action text NOT NULL, target_type text, target_id text, ip inet, meta jsonb, PRIMARY KEY (created_at, id)) PARTITION BY RANGE (created_at);
CREATE TABLE app.idempotency_keys (user_id uuid NOT NULL, key text NOT NULL, route text NOT NULL, request_hash bytea NOT NULL,
  status int, response bytea, expires_at timestamptz NOT NULL, PRIMARY KEY (user_id, key));
CREATE TABLE app.feature_flags (key text PRIMARY KEY, rules jsonb NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
-- canonical admin_approvals (admin SPEC §5 flow uses exactly these columns)
CREATE TABLE app.admin_approvals (id uuid PRIMARY KEY, action text NOT NULL, payload jsonb NOT NULL, payload_hash bytea NOT NULL,
  reason text NOT NULL, requested_by uuid NOT NULL, requested_at timestamptz NOT NULL DEFAULT now(),
  status text NOT NULL CHECK (status IN ('pending','approved','rejected','executed','failed','expired')),
  decided_by uuid, decided_at timestamptz, executed_at timestamptz, expires_at timestamptz NOT NULL, error text,
  CHECK (decided_by IS NULL OR decided_by <> requested_by));  -- dual control (01 §4.20, BE-AB-15)
```

**Index files** (00100–00104, mirroring 01 §5.3 exactly). Each statement is `CREATE INDEX CONCURRENTLY IF NOT EXISTS`:

```sql
conversations_user_recent   ON app.conversations (user_id, last_message_at DESC) WHERE deleted_at IS NULL AND NOT archived
conversations_user_pinned   ON app.conversations (user_id) WHERE pinned AND deleted_at IS NULL
conversations_title_trgm    ON app.conversations USING gin (title gin_trgm_ops)
messages_conv_id            ON app.messages (conversation_id, id DESC)
messages_parent             ON app.messages (parent_id)
sessions_user_active        ON app.sessions (user_id) WHERE revoked_at IS NULL
sessions_family             ON app.sessions (family_id)
ledger_wallet_id            ON app.credit_ledger (wallet_id, id DESC)
grants_wallet_expiry        ON app.credit_grants (wallet_id, expires_at) WHERE remaining_mc > 0
holds_active_expiry         ON app.credit_holds (expires_at) WHERE status = 'active'
generations_user_live       ON app.generations (user_id) WHERE status IN ('queued','running')
intents_open                ON app.payment_intents (status, created_at) WHERE status IN ('created','pending')
files_dedupe (UNIQUE)       ON app.files (workspace_id, sha256, purpose) WHERE deleted_at IS NULL
chunks_hnsw                 ON app.document_chunks USING hnsw (embedding halfvec_cosine_ops) WITH (m = 16, ef_construction = 64)
chunks_tsv                  ON app.document_chunks USING gin (tsv)
chunks_ws                   ON app.document_chunks (workspace_id, file_id)
images_user_recent          ON app.images (user_id, id DESC) WHERE deleted_at IS NULL
moderation_user             ON app.moderation_events (user_id, created_at DESC)
reports_open                ON app.abuse_reports (status, created_at) WHERE status = 'open'
idem_expiry                 ON app.idempotency_keys (expires_at)
-- 00104 (partitioned parents; CONCURRENTLY unsupported on parents → plain CREATE INDEX, propagates to partitions):
usage_events_brin           ON app.usage_events USING brin (occurred_at)
usage_events_user           ON app.usage_events (user_id, occurred_at DESC)
audit_actor                 ON app.audit_logs (actor_id, created_at DESC)
audit_target                ON app.audit_logs (target_type, target_id)
```

### 3.1 Module-owned additions (migration order)

Module specs own the *meaning* of these objects (see each module SPEC §7); this folder owns the DDL. Applied as expand-only files **after** the baseline (00001–00014) and **before** the index files that reference them. River tables are created by `rivermigrate` before 00001 (§1).

| File | Objects | Owner SPEC |
|------|---------|-----------|
| `00015_identity_additions.sql` | `users` + `prefs jsonb NOT NULL DEFAULT '{}'`, `deletion_requested_at`, `purge_after`, `phone_hmac bytea`; status CHECK widened to include `'purged'` (tombstone); `devices` + `risk_tier text NOT NULL DEFAULT 'standard'` | user, auth |
| `00016_workspace_invites.sql` | `workspace_invites` (P3 use; created now, empty) | workspace |
| `00017_entitlement_remoteconfig.sql` | `entitlement_overrides`; `remote_settings`; `feature_flags` + `updated_by uuid` | entitlement, remoteconfig |
| `00018_notifications.sql` | `notifications` (+ `(user_id, id DESC)`, unique partial `dedupe_key`) | notification |
| `00019_admin.sql` | `admin_users`, `admin_sessions` (`admin_approvals` is in baseline 00010, canonical) | admin |
| `00020_catalog_additions.sql` | `models` + `family text`, `speed smallint`, `quality smallint`, `max_duration_s int DEFAULT 600` | catalog |
| `00021_chat_additions.sql` | `message_feedback`; `generations` + `conversation_id uuid`, `message_id uuid`, `idempotency_key text` (the baseline `generations.kind` CHECK already lists `chat, agent, compare, compare_lane, image, doc_ingest`) | chat, generation |
| `00022_moderation_additions.sql` | `moderation_events` + `source`, `scores jsonb`, `input_sha256 bytea`, `input_kind`; **`moderation_evidence`** (no grant to `app_api`; `SELECT, INSERT` to `app_worker`; read only via a `SECURITY DEFINER` function for the `trust_safety` admin role) | moderation |
| `00023_credit_additions.sql` | `credit_grants` + `idempotency_key text NOT NULL UNIQUE`, generated `source_rank`; `credit_holds` + `captured_mc`, `settled_at`, `release_reason`; `credit_ledger` + `meta jsonb`; `credit_reconcile_issues` | credit |
| `00024_payment_additions.sql` | `payment_intents` + `vat_poisha`, `snapshot jsonb`, `request_hash`, `checkout_url`, `gateway_txn_id`, `paid_at`, `last_verified_at`, `error_code`; status CHECK adds `review`, `partially_refunded`; `invoices` + `fiscal_year int`, `kind`, `original_invoice_id`; `payment_refunds`, `payment_holds`, `payment_reconcile_issues` | payment |
| `00025_subscription_additions.sql` | `subscriptions` + `grace_until`, `scheduled_plan_id`, `renewal_attempts`, `version` (`agreement_ref` is already `bytea` in baseline 00006); `subscription_periods`, `subscription_changes`, `subscription_reminders` | subscription |
| `00026_usage_additions.sql` | `usage_events` + `plan_id`, `price_id`, `occurred_at DEFAULT now()`; `usage_daily` + `pages`, `provider_cost_usd_micros`; `usage_rollup_state`, `margin_daily`; **`client_events`** (partitioned monthly by `received_at`; registered with `partitions.maintain`) | usage |
| `00027_content_additions.sql` | `files` + `class`, `error_code`, `updated_at`; file status CHECK adds `pending`; `images` + `display_key`, `quality`, `style`, `aspect`, `idx`, unique `(generation_id, idx)`; `documents`; `document_chunks` + `heading text`, `tokens int` (FK `file_id → files ON DELETE CASCADE`) | file, image, document |
| `00028_agent_additions.sql` | `agents` + `draft jsonb`, `draft_rev`, `featured_rank`; visibility CHECK adds `featured`; status CHECK; `agent_versions` + `kind (release\|preview)`; `agent_reviews` (P3) | agent |
| `00029_misc_additions.sql` | `abuse_reports.note` (already in baseline; no-op guard), `audit_logs` per-partition index template `(action, created_at DESC)` | admin |
| `00105_idx_additions.sql` (NO TRANSACTION) | `conversations (user_id, last_message_at DESC, id DESC)` × {archived, not archived}; `conversations (deleted_at) WHERE deleted_at IS NOT NULL`; `messages (conversation_id) WHERE status='streaming'`; `generations (parent_id) WHERE parent_id IS NOT NULL`, `(finished_at) WHERE finished_at IS NOT NULL`; `credit_grants (wallet_id, source_rank, expires_at, id) WHERE remaining_mc > 0`, then `DROP INDEX CONCURRENTLY IF EXISTS app.grants_wallet_expiry` (superseded); `credit_grants (ref_id)`; `payment_intents (workspace_id, created_at DESC)`; `payment_events (intent_id)`; unique `payment_holds (workspace_id) WHERE cleared_at IS NULL`; `invoices (workspace_id, issued_at DESC)`; unique `subscriptions (workspace_id) WHERE status IN ('active','past_due')`; `subscriptions (status, current_period_end)`; `usage_daily (workspace_id, day)`; unique `usage_events (generation_id, occurred_at)` (parent, non-concurrent → 00104); `users (purge_after) WHERE status='deleted'`, `users (phone_hmac)`; unique `devices (push_token) WHERE push_token IS NOT NULL`; `workspace_invites (workspace_id) WHERE accepted_at IS NULL AND revoked_at IS NULL`; `images (generation_id)`, `images (deleted_at) WHERE deleted_at IS NOT NULL`; `document_chunks (file_id, ord) WHERE embedding IS NULL`; `agents (workspace_id, updated_at DESC, id DESC) WHERE status <> 'archived'`, `agents (featured_rank) WHERE visibility='featured' AND status='published'` | various |

**Role settings** (00002, re-asserted idempotently): `ALTER ROLE app_api|app_worker SET statement_timeout / lock_timeout / idle_in_transaction_session_timeout / search_path = app` (§7). `app_api` gets **INSERT only** on `river_job`.

**Partition registry** (read by `partitions.maintain`, platform/db): `usage_events` (24 mo), `audit_logs` (36 mo), `client_events` (retention per usage SPEC).

## 4. Ports & contracts

| Object | Contract |
|--------|----------|
| `app.ensure_partitions(parent regclass, months_ahead int)` | **Canonical name** (shared with platform/db SPEC). `SECURITY DEFINER`, owned by `app_migrator`, `EXECUTE` granted to `app_worker`. Creates monthly `<parent>_yYYYYmMM` for the current month through +N. Idempotent. **No DEFAULT partition**, so attaching partitions stays cheap. |
| `app.drop_partitions_older_than(parent regclass, months int)` | `DETACH … CONCURRENTLY` then `DROP`. `SECURITY DEFINER`. Retention per 01 §5.4: usage 24, audit 36. |
| `app.next_invoice_number(fy int) returns text` | `INSERT … ON CONFLICT DO UPDATE SET last = last+1 RETURNING` → `INV-{fy}-{last:06d}`. Gap-free within the transaction (used by `payment`). |
| Trigger `credit_ledger_immutable` | `BEFORE UPDATE OR DELETE ON app.credit_ledger` → `RAISE EXCEPTION`. Defence in depth on top of grants. |
| Trigger `payment_events_immutable` | Same, on `payment_events` |

## 5. Use-cases

| Use-case | Rule |
|----------|------|
| New migration | `goose create name sql`. One concern per file. Indexes go in their own `NO TRANSACTION` file using `CONCURRENTLY IF NOT EXISTS`. |
| Expand / contract | Add nullable column or table (deploy N) → backfill job → add `NOT NULL` via `CHECK … NOT VALID` + `VALIDATE` (deploy N+1) → drop old (deploy N+2). Renames are forbidden. |
| Lock safety | Every migration sets `SET lock_timeout = '2s'; SET statement_timeout = '60s'` (except index files). PR template requires a "lock impact" line (01 §8.8). |
| Down migrations | Required, and must be reversible except for data-destroying contracts, which are marked `-- irreversible` with a reason. CI runs `up → down → up` (§13). |

## 6. Transport

N/A.

## 7. Persistence — roles and grants (00002, 00013)

**Roles** are created with `IF NOT EXISTS` via a `DO` block. Passwords are set by IaC, never in SQL.

| Role | Rights |
|------|--------|
| `app_migrator` | Owns schema `app` and all objects |
| `app_api` | `SELECT, INSERT, UPDATE, DELETE` on content and operational tables. Only `SELECT, INSERT` on `credit_ledger`, `payment_events`, `usage_events`, `audit_logs`, `moderation_events`. **`INSERT` only on `river_job`** (insert-only River client). No access to `moderation_evidence`. `EXECUTE app.next_invoice_number`. `ALTER ROLE app_api SET statement_timeout='3s', lock_timeout='2s', idle_in_transaction_session_timeout='10s', search_path=app`. |
| `app_worker` | As `app_api`, plus full River table rights, `SELECT, INSERT` on `moderation_evidence`, and `EXECUTE` partition functions. `ALTER ROLE app_worker SET statement_timeout='60s', lock_timeout='2s', idle_in_transaction_session_timeout='10s', search_path=app`. |
| `app_readonly` | `SELECT` on all of `app`. Used for replica analytics and admin search. |

- `ALTER DEFAULT PRIVILEGES FOR ROLE app_migrator IN SCHEMA app` mirrors the above for future tables.
- `REVOKE ALL ON SCHEMA public FROM PUBLIC`.

**Supabase hardening (00013).** It runs only if the role `anon` exists, otherwise it is a no-op:
1. `REVOKE ALL ON ALL TABLES/SEQUENCES/FUNCTIONS IN SCHEMA app FROM anon, authenticated` (plus default privileges).
2. `REVOKE USAGE ON SCHEMA app FROM anon, authenticated`.
3. Enable RLS on every `app` table. One permissive policy `app_roles_all … TO app_api, app_worker, app_readonly USING (true) WITH CHECK (true)`, with no policy for any other role, which makes it **deny-all** for Supabase client roles (01 §8.9).
4. Confirm schema `app` is **not** in the Data API's exposed schemas (deploy checklist).

**Seed (00014),** idempotent upserts:
- `plans` with 00 §5 illustrative values and `entitlements` JSON keys matching `entitlement.Set` (backend/SPEC §5).
- `products` (topup_100/300/500/1000).
- `providers` (`openai`, `anthropic`, `google`, `oss`) with `status='disabled'` until keys are configured.
- **No models.** These are added via the admin API with prices.

## 8. Jobs

`partitions.maintain` (owned by platform/db; worker, daily) calls `app.ensure_partitions('app.usage_events', 3)`, `…('app.audit_logs', 3)`, and the retention drops via `app.drop_partitions_older_than`. 00011 bootstraps the current month plus 3 ahead at migration time.

## 9. Concurrency & performance

- `fillfactor = 85` on `credit_wallets` and `conversations` (HOT updates). Aggressive autovacuum on high-churn tables (01 §8.6).
- `lz4` TOAST compression on `messages.content`. Fallback: if the server lacks lz4 (`SHOW default_toast_compression` test), the migration uses `pglz` and logs it.
- **FK policy:**
  - No FKs on partitioned or evidence tables (`usage_events`, `audit_logs`, `moderation_events`, `abuse_reports`), which keeps inserts cheap and lets rows outlive deletions.
  - Financial tables are `RESTRICT`.
  - Content tables `CASCADE` from user and workspace.
  - Every FK column used in joins or cascades has an index (generated check in CI).

## 10. Security & abuse

- Ledger and payment events are append-only through **both** grants and triggers (BE-AB-07).
- Dual control is enforced in SQL by `admin_approvals.approved_by <> requested_by` (BE-AB-15).
- No secrets appear in migrations. Role passwords and DSNs come from IaC and the secret manager.

## 11. Config

| Key | Default |
|-----|---------|
| `DB_MIGRATOR_DSN` (secret ref) | required |
| `MIGRATE_LOCK_TIMEOUT` / `MIGRATE_STATEMENT_TIMEOUT` | `2s` / `60s` |
| `RIVER_SCHEMA` | `app` |

## 12. Observability

`cmd/migrate` logs each version applied with its duration. The deploy job fails the release on any error. `pg_stat_statements` is enabled by 00001 (infra must preload it).

## 13. Tests & acceptance checklist

- [ ] CI: a fresh Postgres 18 + pgvector container runs `up` (all) → `down` to 0 → `up` with zero errors.
- [ ] `00013` is a no-op on vanilla Postgres. On a Supabase-like container (roles `anon`/`authenticated` created), `anon` gets `permission denied` on `SELECT * FROM app.users`.
- [ ] Grants test: as `app_api`, `UPDATE app.credit_ledger` and `DELETE FROM app.payment_events` both fail. As the owner, the trigger blocks UPDATE.
- [ ] CHECK tests: wallet `held_mc > balance_mc` rejected, `balance_mc < 0` rejected, `admin_approvals` self-approval rejected.
- [ ] Partition functions: idempotent. They create exactly the expected partitions across a year boundary. Drop retains the boundary month.
- [ ] Every index in 01 §5.3 exists (catalog query compares names). Every FK column has a covering index.
- [ ] `next_invoice_number` is gap-free under 50 concurrent transactions within one fiscal year.

## Device-only images (overrides earlier sections)

Add migration `00030_device_only_images.sql`: drop `images.storage_key`, `thumb_key`, `display_key`; add `images.status` with `expired_undelivered`; drop `image_input` from the `files.purpose` CHECK; add `moderation_evidence.phash`.
