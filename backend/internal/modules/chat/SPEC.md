# chat — Implementation Spec

> Folder: `backend/internal/modules/chat/` · Parent: 01 §4.7, §5.2–5.4, §6.2 · 00 §5 (retention), PRD-F01–F08 · Backlog: BE-109, BE-110, BE-206 (routes) · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The `conversations` and `messages` tables, branching (`parent_id` + `head_message_id`), trash and undo, and title search.
- The HTTP routes for sending, regenerating, comparing (Weave), keeping a lane, feedback, and branch switching.
- Implementations of `generation/domain.ContextBuilder`, `TurnWriter`, and `Finalizer`.
- Jobs: `conversation.title`, `conversation.summarize`, `conversation.purge` (trash plus Bronze 90-day retention).

**Does NOT own:**
- Running generations (`generation.Manager`), holds, provider calls, or moderation.
- File bytes (`file`) and document retrieval (`document`, through the `DocumentContext` port).
- Agent definitions (`agent/domain` types, read-only).

## 2. Files to create

```
chat/
├── module.go
├── domain/
│   ├── entities.go        # Conversation, Message, Role, MsgStatus, Parts (jsonb schema), BranchInfo, Feedback
│   ├── ports.go           # ConversationRepo, MessageRepo, FeedbackRepo, Generations, Entitlements, Catalog, Files,
│   │                      # Agents, DocumentContext, TokenEstimator, Slots, Enqueuer, LiteCompleter, RetentionPolicy
│   ├── policy.go          # limits (title ≤ 60, content caps, attachments ≤ 10), retention, summary thresholds
│   └── errors.go
├── app/
│   ├── service.go
│   ├── usecase_conversations.go   # list/create/get/patch/delete/restore
│   ├── usecase_messages.go        # list along head path, feedback, switch head
│   ├── usecase_send.go            # SendMessage, Regenerate
│   ├── usecase_compare.go         # Compare, Keep
│   ├── context_builder.go         # implements generation.ContextBuilder
│   ├── turn_writer.go             # implements generation.TurnWriter (BeginTx)
│   ├── finalizer.go               # implements generation.Finalizer (FinalizeTx)
│   └── jobs.go                    # title, summarize, purge workers
├── infra/ repo_gorm.go, models_gorm.go, queries.go (raw SQL for path/branch CTEs), metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Role string      // "user" | "assistant" | "system" | "tool"
type MsgStatus string // "complete" | "streaming" | "failed" | "cancelled" | "interrupted"
type Conversation struct {
    ID, WorkspaceID, UserID uuid.UUID; AgentVersionID *uuid.UUID; Title *string; Mode, ModelID string
    HeadMessageID *uuid.UUID; Pinned, Archived bool; Summary *string; SummaryUptoID *uuid.UUID
    LastMessageAt, CreatedAt time.Time; DeletedAt *time.Time
}
type Message struct {
    ID, ConversationID uuid.UUID; ParentID *uuid.UUID; Role Role; Content string; Parts Parts
    ModelID *string; Status MsgStatus; GenerationID *uuid.UUID; InTokens, OutTokens int; CreditsMC credits.MC; CreatedAt time.Time
}
type Parts struct { // messages.parts jsonb — omitempty everywhere
    Attachments []Attachment `json:"attachments,omitempty"` // {file_id, kind:image|document, name, mime}
    Citations   []Citation   `json:"citations,omitempty"`   // {n, file_id, page, snippet}
    Tools       []ToolTrace  `json:"tools,omitempty"`       // {call_id, name, state, summary}
    Error       *PartError   `json:"error,omitempty"`       // {code}
    FallbackFrom string      `json:"fallback_from,omitempty"`
    CompareID   *uuid.UUID   `json:"compare_id,omitempty"`; Lane *int `json:"lane,omitempty"`; Mode string `json:"mode,omitempty"`
}
type BranchInfo struct{ Index, Count int; SiblingIDs []uuid.UUID }
```

**Invariants:**
- The message tree is rooted. A child's `parent_id` points to the same conversation.
- `head_message_id` is always a leaf of the active path.
- At most **one `streaming` assistant message per conversation**, except Weave lanes, which share a single `compare_id`.
- Soft-deleted conversations: `GET` returns 404. Restore is possible for 7 days. Messages are never soft-deleted individually.

## 4. Ports & contracts

**Implements:**
- `generation/domain.ContextBuilder.Build`
- `generation/domain.TurnWriter.BeginTx` (added contract, see the generation spec)
- `generation/domain.Finalizer.FinalizeTx`
- `image/domain.ThreadSink` (`RecordImageTurnTx`, `CompleteImageTurnTx`; see image SPEC §4): records an Image-mode turn as a user message + assistant placeholder whose `parts.images[]` are filled on completion. Wired in `internal/app`; chat imports `image/domain` types only through that adapter, so no new import edge is needed.

**Consumed** (chat's own interfaces, wired in `internal/app`):
```go
type Generations interface {
    Start(ctx, generation.StartRequest) (generation.Handle, error)
    StartCompare(ctx, generation.CompareRequest) (generation.Handle, error)
}
type Entitlements    interface{ For(ctx, principal.Principal) (entitlement.Set, error) }        // via adapter
type Catalog         interface{ Model(ctx, id string) (catalog.Model, error); CheapestCapable(...) }
type Files           interface{ GetReady(ctx, p principal.Principal, id uuid.UUID) (file.File, error); SignedURL(ctx, f file.File, ttl time.Duration) (string, error) }
type Agents          interface{ Version(ctx, p principal.Principal, versionID uuid.UUID) (agent.Version, error) }
type DocumentContext interface{ // impl: document.Retriever (identical signature; see document SPEC §4.1)
    Plan(ctx context.Context, p principal.Principal, fileIDs []uuid.UUID, model catalog.Model, budgetTokens int, query string) (document.ContextPlan, error)
}   // ContextPlan{Mode whole_doc|rag|none; Parts []llm.Part; Passages []document.Passage; EstTokens int}
    // chat copies Passages into llm.ChatRequest.Citations (pre-numbered; never sent to the provider)
type TokenEstimator  interface{ EstimateText(modelID, text string) int }                          // impl: gateway
type Slots           interface{ AcquireSlots(ctx context.Context, p principal.Principal, n int) ([]generation.SlotLease, error) } // impl: platform/guard Guard.AcquireSlots (extra Weave slots)
type Enqueuer        interface{ InsertTx(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error
                                Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error } // impl: *queue.Client
type LiteCompleter   interface{ Complete(ctx, task string, system, user string, maxTokens int, locale string) (string, error) } // impl: internal/app (gateway + platform usage record, credits 0)
type RetentionPolicy interface{ FreeWorkspaces(ctx, afterID uuid.UUID, limit int) ([]uuid.UUID, error) } // impl: subscription
```

## 5. Use-cases

### 5.1 SendMessage (`POST /v1/conversations/{id}/messages`)
1. **Bind and validate:** `{content, parts?, model_id, mode, parent_id?, attachments[] (file_ids ≤ 10)}`.
   - `content` must be non-empty unless attachments are present, and ≤ 200k chars (hard cap).
   - The plan token cap is checked in step 3.
2. **Load the conversation** with `WHERE id=$1 AND user_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, else `not_found`.
3. **Check entitlements** with `ent := Entitlements.For(p)`:
   - `model.Tier ∉ ent.Tiers` → `plan.model_not_allowed {required_plan}`. If `ent.Restricted`, only Lite is allowed.
   - The model must support `mode`, and every attachment kind must have its capability (image → `Vision`, document → `Files|NativePDF` or RAG available), else `validation.failed`.
   - `TokenEstimator.EstimateText(content) > ent.MaxInputTokens` → `plan.limit_exceeded {limit:"max_input_tokens"}`.
   - Attachments: `Files.GetReady` for each (ownership plus `ready`), else `not_found` / `conflict.state`.
4. **Resolve the parent:**
   - If `parent_id` is present, it is an *edit*. The new user message becomes a sibling of the edited one, so `parent_id` must reference that message's parent, which is validated to be in the conversation.
   - Otherwise the parent is `conversation.head_message_id`.
5. **Slot:** `lease, ok := guard.TakeLease(ctx)` — this **transfers ownership** (httpx will not release it at request end). It must be present (RateClass `gen`), else 500. If any later step fails before `Generations.Start` returns, the handler calls `lease.Release()`.
6. **Build the request:**
   ```
   StartRequest{Principal: p, Kind: chat|agent, ModelID, Turn{…, MaxInputTokens: ent.MaxInputTokens, Locale},
                AllowFallback: user pref, AllowedTiers: ent.Tiers, Priority: paid|free, ModMode: moderation.ModeFor(subj), Slot: lease}
   ```
7. `h, err := Generations.Start(ctx, req)`. Errors are returned as problem+json before any stream bytes (402/403/409/429/503).
8. `httpx.StreamSSE(c, h.Events, httpx.SSEOptions{})`. Returning early on client disconnect is fine, because the generation continues.

### 5.2 Regenerate (`POST /v1/messages/{id}/regenerate {model_id?}`)
- Target must be an assistant message the caller owns, in a non-deleted conversation, and not `streaming`.
- `Turn{RegenerateOf: id, ParentMessageID: target.parent_id}`.
- Model defaults to `target.model_id`. A different model is the "ask another model" case.
- Then follow the same steps as SendMessage from step 3. The new assistant placeholder is a sibling of the target, so the knot appears.

### 5.3 Compare / Weave (`POST /v1/compare`, `POST /v1/compare/{id}/keep`)
- **Compare** takes `{conversation_id?, content, model_ids[2..3]}`.
  - `ent.WeaveMax == 0` → `plan.limit_exceeded {limit:"weave"}`. `len(model_ids) > ent.WeaveMax` → the same error. Every model must pass the tier check.
  - If `conversation_id` is absent, create a conversation (mode `chat`, model = first lane) in the same request.
  - Slots: lane 0 uses `guard.TakeLease(ctx)`. Lanes 1..n-1 call `Slots.AcquireSlots(ctx, p, n-1)` (→ `Guard.AcquireSlots`); on failure release all leases and return `concurrency_limited`.
  - `Generations.StartCompare(...)`, then stream. Lanes are persisted as **sibling assistant messages under one user message** (`parts.compare_id`, `parts.lane`); the `meta` event per lane carries `parent_id` (= compare id).
  - The head is set to lane 0's placeholder until a Keep. Unkept lanes stay reachable as knots (`BranchInfo`).
  - **Lane retry** is `POST /v1/messages/{laneMessageId}/regenerate` (§5.2); there is no compare-level retry endpoint.
- **Keep** takes `{lane}`. Look up the lane generation's `message_id`, then set the head to the leaf under that message (§5.5). Response: `{conversation_id, head_message_id}`. Unknown compare or lane → `not_found`. A still-streaming lane is allowed (the head moves; streaming continues).

### 5.4 Conversations CRUD
- **List** (`GET /v1/conversations?cursor&limit≤100&q&pinned&archived`): keyset on `(last_message_at, id)`. `q` (≥ 2 chars) uses the trigram index. Default `archived=false`.
- **Create** (`POST`, idempotent): `{mode, model_id, agent_id?}`.
  - If `agent_id` is set, resolve `agents.current_version_id` through `Agents`, which pins the version.
  - Returns the conversation without messages. The title is `null` until the title job runs.
- **PATCH** `{title?, pinned?, archived?, deleted?: false}`. `deleted:false` is **restore**, valid only within 7 days of `deleted_at`, else `not_found`. Titles are trimmed to ≤ 60 chars.
- **DELETE**: soft delete. Sets `deleted_at = now()` and returns `204`. The client offers undo via PATCH restore.

### 5.5 Messages along the head path, branching
- **List** (`GET /v1/conversations/{id}/messages?cursor&limit≤50`): walk the path up from `cursor` (an opaque message ID) or from `head_message_id`, newest first. Each item includes `branch: BranchInfo` (only when `Count > 1`). `next_cursor` is the `parent_id` of the last item.
- **Switch head** (`PUT /v1/conversations/{id}/head {message_id}`): `message_id` (any node, typically a sibling) must be in the conversation. The head becomes the **newest-leaf descendant** of that node (CTE in §7). Returns `{head_message_id}`.
- **Feedback** (`POST /v1/messages/{id}/feedback {rating: -1|1, reason?≤200}`): upsert into `message_feedback`. Only assistant messages the caller owns.

### 5.6 ContextBuilder.Build(Turn) — token budgeting
```
B  = min(Turn.MaxInputTokens, model.ContextWindow − reserveOut)    // reserveOut = min(model.MaxOutput, 4096)
1. system  = platform preamble (versioned template; locale en|bn; ~300 tok)                       [always]
2. agent   = agent.Version.Instructions                                                           [always if agent]
3. tools   = (counted by generation, reserve ToolRuntime.Specs size estimate)                     [always if agent]
4. current = user content + attachments:
     images    → llm.Part{Kind:image, FileID, MIME, URL: Files.SignedURL(10m)}
     documents → DocumentContext.Plan(p, fileIDs, model, budget = 40% of remaining B, content)
                 (whole-doc vs RAG decided inside document; Parts appended, Passages → req.Citations) [always]
5. summary = conversation.Summary iff SummaryUptoID is an ancestor of the turn's parent            [if valid]
6. history = path from parent upward (§7 CTE), stop at SummaryUptoID; add newest→oldest while tokens fit  [best effort]
reverse(history) → messages = [summary-as-system-note?] + history + current
CacheBreakpoints = [-1 (end of system+agent), index after summary]
```
- Prior attachments in the history are referenced by text placeholders (`[image: name]`) and are not re-sent, to save cost. Documents in the history are re-attached only if they are still listed in `Turn.AttachmentIDs`.
- **Summary trigger:** if the un-summarized history tokens exceed 0.6 × B, `enq.Insert(conversation.summarize{conversation_id})` with River `UniqueOpts{ByArgs, ByPeriod: 5m}`. This happens outside any tx and on a best-effort basis.
- **Budget:** ≤ 4 ms p95. One path CTE (≤ 60 PK hops) and estimator calls on cached per-message token counts. Assistant messages use `out_tokens`; user messages use `in_tokens` from creation.

### 5.7 TurnWriter.BeginTx / Finalizer.FinalizeTx
- **BeginTx**, inside generation's tx#1:
  1. `SELECT … FROM conversations WHERE id=$1 FOR UPDATE`.
  2. Reject if a `streaming` message exists outside this compare: `conflict.state`, using the partial index.
  3. Insert the user message (unless `RegenerateOf`) with `status='complete'` and `in_tokens` = estimate.
  4. Insert the N assistant placeholders (`status='streaming'`, `model_id`, `generation_id`, `parts.compare_id/lane`).
  5. `UPDATE conversations SET head_message_id=<placeholder lane 0>, last_message_at=now(), model_id, mode`.
- **FinalizeTx(Result):**
  ```sql
  UPDATE app.messages SET content=$c, parts=$p, status=$s, model_id=$used, in_tokens=$in, out_tokens=$out, credits_mc=$cr
  WHERE id=$m AND status='streaming'
  ```
  Rowcount 0 means a no-op (idempotent).
  - Bump `last_message_at`.
  - If `title IS NULL` and the status is `complete`, `enq.InsertTx(conversation.title{conversation_id})`.
  - Status mapping: `complete|cancelled|interrupted` keep the content. `failed` sets `parts.error.code`.

## 6. Transport

| Method | Path | Auth | RateClass | Idem | Timeout | Notes |
|--------|------|------|-----------|------|---------|-------|
| GET | `/v1/conversations` | Required | read | — | 5 s | Keyset |
| POST | `/v1/conversations` | Required | write | IdemRedis | 5 s | |
| GET | `/v1/conversations/{id}` | Required | read | — | 5 s | |
| PATCH | `/v1/conversations/{id}` | Required | write | — | 5 s | Includes restore |
| DELETE | `/v1/conversations/{id}` | Required | write | — | 5 s | 204 |
| GET | `/v1/conversations/{id}/messages` | Required | read | — | 5 s | Head path |
| POST | `/v1/conversations/{id}/messages` | Required | gen | IdemRedis | Streaming | SSE |
| POST | `/v1/messages/{id}/regenerate` | Required | gen | IdemRedis | Streaming | SSE |
| POST | `/v1/messages/{id}/feedback` | Required | write | — | 5 s | |
| PUT | `/v1/conversations/{id}/head` | Required | write | — | 5 s | |
| POST | `/v1/compare` | Required | gen | IdemRedis | Streaming | SSE, multiplexed `lane` |
| POST | `/v1/compare/{id}/keep` | Required | write | — | 5 s | |

**DTOs:**
- `ConversationDTO{id, title, mode, model_id, agent_id?, pinned, archived, last_message_at, created_at}`
- `MessageDTO{id, parent_id, role, content, parts, model_id, status, generation_id?, credits_mc?, created_at, branch?}`

`credits_mc` is only on assistant messages. Validation uses `validator` tags plus domain checks. Unknown JSON fields are ignored.

## 7. Persistence

**Tables:** `conversations`, `messages` (01 §5.2), plus **added** `message_feedback(message_id uuid, user_id uuid, rating smallint check (rating in (-1,1)), reason text, created_at timestamptz, primary key(message_id, user_id))`.

**Indexes** (01 §5.3, with additions):
- `conversations (user_id, last_message_at DESC, id DESC) WHERE deleted_at IS NULL AND NOT archived` (adds `id` as a tie-breaker).
- `conversations (user_id, last_message_at DESC, id DESC) WHERE deleted_at IS NULL AND archived`.
- `conversations (user_id) WHERE pinned AND deleted_at IS NULL`.
- `GIN (title gin_trgm_ops)`.
- `conversations (deleted_at) WHERE deleted_at IS NOT NULL`.
- `messages (conversation_id, id DESC)`.
- `messages (parent_id)`.
- **added:** `messages (conversation_id) WHERE status = 'streaming'`.
- FK `messages.conversation_id → conversations ON DELETE CASCADE`.
- `fillfactor = 85` on conversations.

**Key queries:**
```sql
-- list (keyset)
SELECT id, title, mode, model_id, agent_version_id, pinned, archived, last_message_at, created_at
FROM app.conversations
WHERE user_id=$1 AND workspace_id=$2 AND deleted_at IS NULL AND archived=$3
  AND ($4::timestamptz IS NULL OR (last_message_at, id) < ($4, $5))
  AND ($6::text IS NULL OR title ILIKE '%' || $6 || '%')          -- $6 LIKE-escaped; trigram index
ORDER BY last_message_at DESC, id DESC LIMIT $7;

-- head path (newest → oldest)
WITH RECURSIVE path AS (
  SELECT m.*, 1 AS depth FROM app.messages m WHERE m.id = $start AND m.conversation_id = $conv
  UNION ALL
  SELECT p.*, path.depth + 1 FROM app.messages p JOIN path ON p.id = path.parent_id WHERE path.depth < $limit
) SELECT id, parent_id, role, content, parts, model_id, status, generation_id, in_tokens, out_tokens, credits_mc, created_at
  FROM path ORDER BY depth;

-- siblings for branch info (one query per page)
SELECT parent_id, array_agg(id ORDER BY id) FROM app.messages
WHERE conversation_id=$1 AND parent_id = ANY($2) GROUP BY parent_id;               -- plus roots: parent_id IS NULL

-- newest-leaf descendant (switch head)
WITH RECURSIVE down AS (
  SELECT id, 0 AS d FROM app.messages WHERE id=$x AND conversation_id=$conv
  UNION ALL
  SELECT c.id, down.d + 1 FROM down
  JOIN LATERAL (SELECT id FROM app.messages WHERE parent_id = down.id ORDER BY id DESC LIMIT 1) c ON true
) SELECT id FROM down ORDER BY d DESC LIMIT 1;
```

**Tx boundaries:**
- `BeginTx` and `FinalizeTx` run inside generation's tx.
- CRUD writes are single statements, so no explicit tx is needed.
- The purge job uses one tx per batch.

## 8. Jobs

| Kind | Queue | Args | Behavior | Retry |
|------|-------|------|----------|-------|
| `conversation.title` | default | `{conversation_id}` | First user message plus first assistant reply (≤ 2k chars each) → `LiteCompleter.Complete("title", …, maxTokens 24, locale)` → sanitize (strip quotes and newlines, ≤ 60 chars) → `UPDATE … SET title=$t WHERE id=$1 AND title IS NULL`. Platform-absorbed (credits 0). | 3 |
| `conversation.summarize` | default | `{conversation_id}` (unique 5 min) | Path from head, keeping the last 6 messages verbatim. Summarize older ones (plus the previous summary) via `LiteCompleter("summary", maxTokens 600)`. `UPDATE summary, summary_upto_id`. Platform-absorbed. | 3 |
| `conversation.purge` *(added)* | maintenance | — (daily 04:00 Asia/Dhaka) | (a) Hard-delete conversations with `deleted_at < now() − 7 days`. (b) For `RetentionPolicy.FreeWorkspaces`, hard-delete conversations with `last_message_at < now() − 90 days`. Batches of 1,000 `DELETE … WHERE id IN (SELECT … LIMIT 1000)`; messages cascade. | default |

The Lite model for titles and summaries comes from config `CHAT_UTILITY_MODEL_ID`, which is a catalog row ID, not a code literal.

## 9. Concurrency & performance

- The send path holds **no locks except** the conversation row `FOR UPDATE` inside tx#1 (a few milliseconds). Concurrent sends to the same conversation serialize there, and the second one gets `conflict.state`.
- Context build uses cached per-message token counts. Only the current input is estimated, so there is no history re-tokenization.
- List endpoints have `limit ≤ 100` and encode with pooled encoders. History is read from the primary for 5 s after a write (read-your-writes flag). Older pages may use the replica (01 §8.7).
- Path CTE p95 ≤ 2 ms at 60 hops. The page query count is fixed at 2 (path plus siblings), with no N+1.

## 10. Security & abuse

- Every query is scoped by `user_id` + `workspace_id`. Foreign IDs return 404 (BE-AB-12). Cursors are opaque and HMAC-signed (`pkg/cursor`).
- One streaming message per conversation, plus plan input caps and attachment caps (BE-AB-04/05).
- `content` is stored as is. It is never logged, and titles are never logged. Agent instructions are not echoed in the message DTOs.
- Restore is limited to 7 days. Purge is irreversible, and the app copy says so.

## 11. Config

| Key | Default |
|-----|---------|
| `CHAT_UTILITY_MODEL_ID` | — (required; a Lite catalog ID) |
| `CHAT_MAX_CONTENT_CHARS` | `200000` |
| `CHAT_MAX_ATTACHMENTS` | `10` |
| `CHAT_RESERVE_OUT_TOKENS` | `4096` |
| `CHAT_SUMMARY_TRIGGER_RATIO` / `CHAT_SUMMARY_KEEP_LAST` | `0.6` / `6` |
| `CHAT_DOC_BUDGET_RATIO` | `0.4` |
| `CHAT_TRASH_DAYS` / `CHAT_FREE_RETENTION_DAYS` | `7` / `90` |
| `CHAT_PREAMBLE_VERSION` | `v1` |

## 12. Observability

- **Metrics:**
  - `chat_send_total{mode,tier,outcome}`
  - `chat_context_build_seconds`
  - `chat_context_tokens{part=system|agent|docs|summary|history}`
  - `chat_history_truncated_total`
  - `chat_summarize_enqueued_total`
  - `chat_conflict_streaming_total`
  - `chat_purge_deleted_total{reason}`
  - `chat_title_seconds`
- **Spans:** `chat.send` (children `entitlement`, `context.build`, `generation.start`), `chat.list`, `chat.path`.
- **Logs:** `conversation_id`, `message_id`, `model_id`, `mode`. **No content.**

## 13. Tests & acceptance checklist

- [ ] Keyset list: stable ordering with equal `last_message_at`, no duplicates or skips across pages, `q` uses the trigram index (EXPLAIN in the PR).
- [ ] Authz matrix: a foreign conversation or message on every route → 404.
- [ ] Send: tier gate → 403 with `required_plan`. Capability mismatch → 400. Input over the plan cap → 403 `plan.limit_exceeded`. Second concurrent send → 409.
- [ ] Edit (`parent_id`) creates a sibling, and the knot appears in `branch`. Regenerate creates an assistant sibling. "Ask another model" uses a different `model_id`.
- [ ] Switch head picks the newest leaf. The message list follows the new path.
- [ ] Context builder: budget respected with each part's priority. The summary is ignored when not an ancestor. Cache breakpoints are set. Images use signed URLs.
- [ ] The summary trigger enqueues once per 5 minutes per conversation (unique job).
- [ ] FinalizeTx is idempotent (double call yields one update). The title job is enqueued only once, only on a `complete` first reply.
- [ ] Compare: `WeaveMax` gate, extra slots acquired and released on failure, Keep moves the head, lanes are siblings.
- [ ] Restore within 7 days works. After that it returns 404. Purge deletes the trash and Bronze conversations older than 90 days, never paid ones.
- [ ] A client disconnect during SSE doesn't cancel the generation, and the message is finalized (integration with the fake provider).
- [ ] Hot path: send pre-provider p95 ≤ 15 ms (tx#1 + context) under the k6 `gen` scenario.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Conversation creates ≤500/day per user; regenerate same message ≤10/h; search class (q 2–64 chars, ≤8 terms, statement_timeout 500 ms); Weave ≤10/h per user. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

The messages route accepts multipart (`json` plus ≤3 `image` parts, 6 MB route body cap). Image parts are persisted as placeholders `{kind:image, local_ref, sha256, width, height, mime, bytes, caption}`. On later turns, ContextBuilder uses verified `reattach_images` bytes, or the stored caption (generated on the first turn by the utility model). A sha256 mismatch returns `validation.failed` `image_mismatch`.
