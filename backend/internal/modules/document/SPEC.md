# document — Implementation Spec

> Folder: `backend/internal/modules/document/` · Parent: 01 §4.9, §5.2–5.3, §6.3, §10 (BE-AB-10/11) · Product: 00 §4 (PRD-F11), §5, §6 · Backlog: BE-202, BE-203 · Status: Draft v0.1

## 1. Purpose and boundaries

**Owns:**
- Turning a scanned file into searchable knowledge: inspect → charge → extract → chunk → embed → ready.
- The `documents` and `document_chunks` tables.
- Hybrid retrieval (vector + full-text, RRF).
- The per-turn choice between whole-doc and RAG mode.
- Citation payloads and auto-summaries.

**Does NOT own:**
- Upload, scan, and the files lifecycle (`file`; this module only moves `processing → ready|failed` through the file facade).
- Prompt assembly (`chat` ContextBuilder calls the `Retriever`).
- Embedding calls (`gateway.Router.Embed`). These go to an **open multilingual embedding model on Hugging Face** (e5/bge-class) for all tiers. Verify that HF Inference Providers serves the chosen model's embeddings, otherwise use a dedicated Inference Endpoint.
- Wallet math (`credit`).
- The extractor implementation, which runs as a sidecar container (contract in §4.3).

## 2. Files to create

```
document/
├── module.go
├── domain/
│   ├── entities.go     # Document, Chunk, Block, Page, Passage, ContextPlan, Query, Citation
│   ├── chunker.go      # pure, deterministic chunking algorithm (§5.3) — no I/O
│   ├── tokens.go       # TokenCounter port + script-aware heuristic default
│   ├── routing.go      # whole-doc vs RAG decision (pure)
│   ├── ports.go        # Extractor, Embedder, FileReader, Reserver, Repo
│   └── errors.go       # document.* codes
├── app/
│   ├── service.go              # facade: Retriever (Plan, Retrieve, RetrieveScoped), Summary
│   ├── usecase_ingest.go       # Inspect → Reserve → Extract → Chunk → persist (doc.extract body)
│   ├── usecase_embed.go        # doc.embed body
│   ├── usecase_summarize.go    # doc.summarize body
│   └── usecase_retrieve.go
├── infra/
│   ├── extractor_http.go       # sidecar client (NDJSON streaming)
│   ├── extract_inproc.go       # TXT / MD / CSV extraction in Go
│   ├── repo_gorm.go, models_gorm.go, queries.sql   # hybrid SQL kept as reviewed raw SQL
│   ├── jobs.go                 # doc.extract, doc.embed, doc.summarize
│   └── metrics.go
└── transport/   N/A in Phase 2 (status via GET /files/{id}; summary via files DTO extension)
```

## 3. Domain model

```go
type Document struct {
    FileID, WorkspaceID uuid.UUID; Pages int; Chars int64; Lang string; Title string
    EmbedModel string; NeedsOCR bool; Summary string; HoldID *uuid.UUID
    Status string // "inspecting"|"extracting"|"embedding"|"ready"|"failed"
}
type Block struct{ Kind string /* heading|paragraph|list|table|code */; Level int; Text string; Rows [][]string }
type Chunk struct{ ID, FileID, WorkspaceID uuid.UUID; Ord, PageFrom, PageTo int; Heading string; Content string; Tokens int }
type Passage struct{ N int; FileID uuid.UUID; FileName string; PageFrom, PageTo int; Text, Snippet string; Score float64 }
type Query struct{ FileIDs []uuid.UUID; Text string; K int /*default 8*/; MaxTokens int /*default 3000*/ }
type ContextPlan struct{ Mode string /* "whole_doc"|"rag"|"none" */; Parts []llm.Part; Passages []Passage; EstTokens int }
```

**Supported types:**

| Phase | Types |
|-------|-------|
| 2 | PDF (text layer), DOCX, TXT, MD, CSV |
| 2b | XLSX; scanned PDFs and images via vision-model OCR (`needs_ocr` set today, OCR path later) |

## 4. Ports and contracts

### 4.1 Facade (new, consumed by `chat` and `agent`)
```go
type Retriever interface {
    // Decide how a turn uses attached/knowledge files; called by chat's ContextBuilder once per turn.
    Plan(ctx context.Context, p principal.Principal, fileIDs []uuid.UUID, model catalog.Model, budgetTokens int, query string) (ContextPlan, error)
    // RAG over files in the caller's workspace (workspace predicate enforced in SQL).
    Retrieve(ctx context.Context, p principal.Principal, q Query) ([]Passage, error)
    // Agent knowledge (Phase 3 public agents): caller has already verified FileIDs ⊆ agent_version.knowledge_file_ids.
    RetrieveScoped(ctx context.Context, workspaceID uuid.UUID, q Query) ([]Passage, error)
}
func (s *Service) Summary(ctx context.Context, p principal.Principal, fileID uuid.UUID) (string, error)
```

> **Import note.** `chat` must import `document/domain`. This adds the edge `chat → document` to backend/SPEC §4. It is acyclic: chat is L4 and document is L2. chat consumes `Plan` through its own `DocumentContext` port, whose signature is identical (chat SPEC §4).

### 4.2 Consumed
- `file.Service`: `GetReady`, `GetReadyMany`, `Open`, `SetProcessedTx`, `MarkFailedTx`
- `gateway.Router.Embed`
- `credit.Reserve`, `credit.SettleTx`, `credit.Release`
- `catalog.Model`, `catalog.Price` (`PageMC`)
- `entitlement.For` (`FileMaxPages`)
- `usage.RecordTx`
- `notification.EnqueueTx`
- `generation.Manager.CreateExternalTx`/`FinishExternalTx` (canonical, backend/SPEC §5) with kind `"doc_ingest"`, so the hold has a `GenerationID`
- `db.TxManager`, `Enqueuer` (`InsertTx`/`Insert`, methods of `*queue.Client`)

**Citations hand-off.** `Plan` returns `Passages`. chat copies them into `llm.ChatRequest.Citations` (a new additive field, never sent to the provider). generation emits one `citation` event per passage right after `meta`:
```json
{"n":1,"file_id":"…","file_name":"Lease.pdf","page":4,"page_to":5,"snippet":"…≤240 chars…"}
```
`page`/`file_id`/`snippet` follow 01 §6.3; `file_name` and `page_to` are additive. When the message is finalized, chat keeps only the passages actually cited (`[n]` markers) in `messages.parts`.

### 4.3 Extractor sidecar (HTTP, private network only)
```
POST /v1/inspect   {"source_url":"<presigned GET, 5 min>","mime":"application/pdf"}
  → 200 {"pages":123,"encrypted":false,"has_text_layer":true,"title":"…","lang_hint":"bn"}
POST /v1/extract   {"source_url":"…","mime":"…","limits":{"max_pages":500,"max_chars":3000000,"timeout_ms":120000}}
  → 200 application/x-ndjson, one JSON object per line, streamed in page order:
     {"type":"meta","pages":123}
     {"type":"page","n":1,"blocks":[{"kind":"heading","level":1,"text":"…"},{"kind":"paragraph","text":"…"},
                                     {"kind":"table","rows":[["h1","h2"],["a","b"]]}]}
     …
     {"type":"done","chars":481233}
   | {"type":"error","code":"encrypted|corrupt|too_many_pages|too_large|timeout|unsupported"}
```

**Sidecar requirements:**
- **Runtime:** Python with `pypdfium2`/`pdfplumber`, `python-docx`, and `defusedxml`, or Apache Tika. The choice belongs to BE-D4.
- **Container:** CPU 1, memory 1 GiB, read-only FS, seccomp, no egress except object storage.
- **Workers:** one worker process per request, recycled every 50 requests.
- **Bomb guards:**
  - DOCX/ZIP: total uncompressed ≤ 200 MB, compression ratio ≤ 100×, ≤ 5,000 entries.
  - XML entity expansion disabled.
  - PDF: object count ≤ 2M, nesting ≤ 64.
  - Embedded images skipped.
  - `timeout_ms` hard-kills the worker.
- **Encrypted PDFs** → `encrypted`. These are never decrypted.

TXT, MD, and CSV skip the sidecar (`extract_inproc.go`):
- Must be valid UTF-8 (BOM stripped), else rejected.
- MD headings map to heading blocks.
- CSV rows go into table blocks. The header row is repeated per chunk.

## 5. Use-cases

### 5.1 Ingest — `doc.extract` job
1. Load the file (`processing`) and upsert `documents{status:"inspecting"}`.
2. **Inspect** (sidecar, or in-process for text types).
   - `pages > ent.FileMaxPages` → `MarkFailedTx(file, "plan.limit_exceeded")`.
   - `encrypted` → `MarkFailedTx("document.encrypted")` (status `rejected`).
3. **Charge:**
   - `price := catalog.Price(DOC_EMBED_MODEL_ID)`.
   - `CreateExternalTx(kind "doc_ingest")`.
   - `credit.Reserve{FullMC = MinMC = pages × price.PageMC, TTL 30m}`.
   - Insufficient → `MarkFailedTx("credits.insufficient")` and push `job_done{status:"failed"}`.
4. **Extract:** stream the NDJSON. For each page, feed its blocks to the **streaming chunker** (§5.3). Flush chunks to the DB in batches of 500 (`CreateInBatches`, `embedding NULL`). Memory stays bounded at about 1 page plus one pending chunk.
5. **Sparse text:** if > 50% of pages have < 20 chars, set `needs_ocr = true`. Phase 2 fails with `document.needs_ocr`. Phase 2b routes these to the OCR path instead.
6. In one tx: `documents.status = "embedding"`, `pages`, `chars`, `lang`, then `enq.InsertTx(doc.embed{file_id})`.
7. **On any failure:** `credit.Release`, `MarkFailedTx(code)`, `FinishExternalTx(failed)`. Partial chunks are deleted in the same tx.

### 5.2 Embed — `doc.embed` job
1. Loop:
   ```sql
   SELECT id, content FROM app.document_chunks
   WHERE file_id = $1 AND embedding IS NULL
   ORDER BY ord LIMIT 512;
   ```
   Process the result in batches of 64. Up to **16 batches run concurrently per process**, bounded by a semaphore shared by all `doc.embed` jobs.
2. `Router.Embed(EmbedRequest{Model: DOC_EMBED_MODEL_ID, Inputs: batch})`. Write the results back with one statement per batch:
   ```sql
   UPDATE app.document_chunks c SET embedding = v.e
   FROM unnest($1::uuid[], $2::halfvec[]) AS v(id, e) WHERE c.id = v.id;
   ```
   Encode vectors with `pgvector-go` `HalfVector`.
3. This is **resumable and idempotent**: only `NULL` rows are processed. Retries are exponential, up to 8 attempts.
4. When no `NULL` rows remain, one **settle tx** runs:
   - `documents.status = "ready"` and `embed_model`.
   - `file.SetProcessedTx(id, pages)`.
   - `credit.SettleTx{ActualMC: pages × PageMC}`.
   - `usage.RecordTx{Mode:"docs", Pages}`.
   - `FinishExternalTx(complete)`.
   - `InsertTx(doc.summarize)`.
   - `notification.EnqueueTx(job_done)` for files with > 30 pages.

### 5.3 Chunking algorithm (`domain/chunker.go`, pure and table-tested)

- **Target size:** 800 tokens. **Hard max:** 1,200. **Overlap:** 15% (≈120 tokens), taken from the tail of the previous chunk at a sentence boundary.
- **Token counter** (until calibrated against `DOC_EMBED_MODEL_ID`'s tokenizer):
  - Latin text: `ceil(runes/4)`.
  - Bengali text (U+0980–U+09FF): `ceil(runes/2.2)`.
  - Other text: `ceil(runes/3)`.
- **Structure-aware rules:**
  1. Accumulate blocks in order. Never split inside a block unless the block alone exceeds 1,200 tokens.
  2. Split oversized blocks at sentence ends: `. ? !`, the Bangla danda `।`, `॥`, and newlines.
  3. A heading starts a new chunk if the current chunk has ≥ 400 tokens.
  4. A table is kept whole when ≤ 1,200 tokens. Otherwise it is split into row groups with the header row repeated.
  5. Each chunk carries `Heading` (the path `H1 › H2`, ≤ 120 chars), prefixed as `[{heading}]\n` at embed and prompt time. The prefix is not counted toward overlap.
- `PageFrom`/`PageTo` are the min/max page of the included blocks. `Ord` is sequential from 0.
- **Determinism:** the same input always produces identical chunks (golden-file tests).

### 5.4 Plan — whole-doc vs RAG (`domain/routing.go`, 01 §4.9)

```
docTokens = Σ documents.chars → tokens (heuristic)
whole_doc  iff  model.capabilities.files  AND  Σ pages ≤ ent.FileMaxPages
              AND docTokens ≤ 0.30 × model.context_window  AND docTokens ≤ budgetTokens
              AND every file is pdf/docx/txt/md (not csv > 2k rows)
```

- **whole_doc** returns `Parts` as native file parts (`llm.Part{Kind:File, FileID, MIME}`) for PDFs on models with native PDF input. Otherwise it returns the full extracted text, reassembled from chunks in `ord` order with the overlap removed. No citations are emitted, because page anchors are unreliable.
- **rag** returns `Passages` from `Retrieve` with `K=8` and `MaxTokens=min(3000, budgetTokens)`. They are formatted as:
  ```
  <source n="1" file="Lease.pdf" pages="4-5">…</source>
  ```
  with the instruction "cite as [n]".
- **none** is returned when no file is ready. The caller gets `conflict.state{file_not_ready}` if the user explicitly attached a file that isn't ready.

### 5.5 Retrieve — hybrid SQL (`infra/queries.sql`, run in a read-only tx)

```sql
-- $1 workspace_id, $2 file_ids uuid[], $3 query halfvec, $4 query text, $5 candidates (40), $6 k (8)
SET LOCAL hnsw.ef_search = 80;                 -- 40–100 per 01 §8.5
SET LOCAL hnsw.iterative_scan = relaxed_order; -- pgvector ≥ 0.8: filtered queries still return enough rows
WITH vec AS (
  SELECT id, row_number() OVER (ORDER BY dist) AS r FROM (
    SELECT id, embedding <=> $3 AS dist FROM app.document_chunks
    WHERE workspace_id = $1 AND file_id = ANY($2) AND embedding IS NOT NULL
    ORDER BY embedding <=> $3 LIMIT $5) s
), txt AS (
  SELECT id, row_number() OVER (ORDER BY rank DESC) AS r FROM (
    SELECT id, ts_rank_cd(tsv, q) AS rank FROM app.document_chunks, websearch_to_tsquery('simple', $4) q
    WHERE workspace_id = $1 AND file_id = ANY($2) AND tsv @@ q
    ORDER BY rank DESC LIMIT $5) t
), fused AS (
  SELECT id, sum(1.0 / (60 + r)) AS score FROM (SELECT id, r FROM vec UNION ALL SELECT id, r FROM txt) u GROUP BY id
)
SELECT c.id, c.file_id, c.ord, c.page_from, c.page_to, c.content, f.score
FROM fused f JOIN app.document_chunks c USING (id) ORDER BY f.score DESC LIMIT $6;
```

- **Query embedding:** `Router.Embed` with a single input. It is cached in an in-process LRU keyed by `sha256(model|text)` for 10 minutes. TTFT impact target: p95 < 150 ms.
- **Planner:** for small file sets, the planner may pick `(file_id, ord)` plus an exact scan. That is acceptable and accurate. Verify both paths with `EXPLAIN (ANALYZE, BUFFERS)` in the PR.
- **Post-processing:**
  - Drop passages scoring < 25% of the top score.
  - Merge adjacent chunks (`ord` ±1) from the same file.
  - Trim to `MaxTokens`.
  - Number passages 1..n in score order.
  - `Snippet` is the best-matching sentence (highest query-term overlap), ≤ 240 chars.

### 5.6 Summarize — `doc.summarize` job
- Runs on a Lite model with the first ~6k tokens plus all headings, producing ≤ 120 words.
- Written in the document's language (`lang`). Stored in `documents.summary` and exposed via `GET /files/{id}` (additive `summary` field).
- Charge: included in the page rate (the platform absorbs it). Skipped for files over 500 pages and for CSV files.

## 6. Transport

N/A. This module adds no routes in Phase 2. Status, pages, and summary are surfaced through the `file` DTO (additive `summary`, `needs_ocr`). Retrieval is only reached through chat and agent turns.

## 7. Persistence

```sql
CREATE TABLE app.documents (
  file_id uuid PRIMARY KEY REFERENCES app.files(id) ON DELETE CASCADE, workspace_id uuid NOT NULL,
  status text NOT NULL CHECK (status IN ('inspecting','extracting','embedding','ready','failed')),
  pages int, chars bigint, lang text, title text, embed_model text, needs_ocr bool DEFAULT false,
  summary text, hold_id uuid, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL);
-- document_chunks per 01 §5.2 plus: heading text, tokens int; FK file_id → files(id) ON DELETE CASCADE
CREATE INDEX CONCURRENTLY dc_embedding_hnsw ON app.document_chunks USING hnsw (embedding halfvec_cosine_ops) WITH (m = 16, ef_construction = 64);
CREATE INDEX CONCURRENTLY dc_tsv_gin ON app.document_chunks USING gin (tsv);
CREATE INDEX CONCURRENTLY dc_file_ord ON app.document_chunks (file_id, ord);
CREATE INDEX CONCURRENTLY dc_unembedded ON app.document_chunks (file_id, ord) WHERE embedding IS NULL;
```

- Autovacuum on `document_chunks`: `autovacuum_vacuum_scale_factor = 0.05` (bulk inserts followed by bulk updates).
- **Embedding-model change** (BE-D5): add a new column with the new dimension, re-embed in the background with `doc.embed{reembed:true}`, swap readers by `documents.embed_model`, then drop the old column. This is expand/contract.
- **Transactions:** the chunk-batch inserts, the embed-batch updates, and the settle tx are each short. Sidecar and provider calls always happen outside a tx.

## 8. Jobs

| Kind | Queue | Max attempts | Idempotency |
|------|-------|--------------|-------------|
| `doc.extract` | docs (`NumCPU` workers) | 3 (sidecar 5xx/timeout only) | Restarts delete existing chunks for the file first (same tx as the status reset) |
| `doc.embed` | docs | 8 | Only processes `embedding IS NULL` rows |
| `doc.summarize` | default | 2 | Skips if `summary` is already set |

## 9. Concurrency and performance

- **Sidecar concurrency** per worker process: `DOC_EXTRACT_CONCURRENCY` (default 4, semaphore). Scale sidecar replicas with the `docs` queue depth.
- **Embedding:** global semaphore of 16 in-flight batches per process, 64 inputs per batch. Provider rate limits are handled by the gateway key pools.
- **Memory:**
  - The NDJSON decoder reads line by line (`bufio.Reader`, max line 4 MB, enforced).
  - The chunker holds at most about 1,200 tokens of overlap state.
  - Vectors are encoded straight into `halfvec` binary.
- **Retrieval budget:** p95 < 40 ms SQL (≤ 50k chunks per workspace filter) + embed cache miss < 150 ms.
- **Throughput target:** a 300-page PDF is ready in < 90 s (p95) on the reference deployment.

## 10. Security and abuse

- **BE-AB-10 (prompt injection):**
  - Retrieved text always reaches models inside `<source>` wrappers labeled as untrusted document content.
  - Every retrieval query has a `workspace_id` predicate. `RetrieveScoped` requires the caller to have checked agent ownership and grants.
  - No cross-tenant retrieval is possible through `Retrieve`.
- **BE-AB-11 (malicious documents):** the sidecar sandbox, bomb guards, page and char limits, plan page caps, and per-page charges.
- Extracted text and chunks are never logged.
- On deletion, `ON DELETE CASCADE` from `files` removes documents and chunks.

## 11. Config

| Key | Default |
|-----|---------|
| `DOC_EXTRACTOR_URL` | `http://extractor:8080` |
| `DOC_EXTRACT_TIMEOUT` | `120s` |
| `DOC_EXTRACT_CONCURRENCY` | `4` |
| `DOC_EMBED_MODEL_ID` | catalog id (BE-D5) |
| `DOC_EMBED_DIM` | `1536` (must match the column) |
| `DOC_EMBED_BATCH` | `64` |
| `DOC_EMBED_INFLIGHT` | `16` |
| `DOC_CHUNK_TARGET` / `MAX` / `OVERLAP` | `800` / `1200` / `0.15` |
| `DOC_RAG_K` | `8` |
| `DOC_RAG_CANDIDATES` | `40` |
| `DOC_HNSW_EF_SEARCH` | `80` |
| `DOC_WHOLE_DOC_RATIO` | `0.30` |

## 12. Observability

- **Metrics:**
  - `doc_ingest_seconds{stage=inspect|extract|embed}`
  - `doc_pages_total`
  - `doc_ingest_result_total{result}`
  - `doc_embed_batch_seconds`
  - `doc_embed_inflight`
  - `doc_retrieve_seconds{mode}`
  - `doc_plan_mode_total{mode=whole_doc|rag|none}`
  - `doc_passages_returned`
  - `doc_sidecar_errors_total{code}`
- **Spans:** `doc.extract` (children: `sidecar.inspect`, `sidecar.extract`, `db.chunks_insert`), `doc.embed`, `doc.retrieve` (`embed.query`, `db.hybrid`).
- **Log fields:** `file_id`, `pages`, `chunks`, `mode`, `result`. Never content.

## 13. Tests and acceptance checklist

- [ ] Chunker golden files (EN, BN, mixed, tables, giant paragraph, heading-dense) are deterministic. Every chunk ≤ 1,200 tokens. Overlap ≈ 15%. Page spans are correct.
- [ ] Bangla sentence split on `।` never cuts a grapheme cluster.
- [ ] Inspect: pages over the plan limit → `failed{plan.limit_exceeded}`, no hold. Encrypted → `rejected`.
- [ ] Insufficient credits at reserve → failed, file not ready, push sent.
- [ ] Sidecar killed mid-stream → retry restarts cleanly (no duplicate `ord`), hold kept, final charge correct.
- [ ] `doc.embed` crash after 3 of 10 batches → resume embeds only the remaining batches. Exactly one ledger debit.
- [ ] Hybrid SQL against a fixture corpus: recall@8 ≥ baseline. The keyword-only query (exact term) is found via the tsv path. A filter to 1 file returns k rows (iterative scan).
- [ ] Cross-workspace: `Retrieve` with another workspace's file IDs → 0 rows.
- [ ] Routing table tests: whole_doc vs rag across model windows and capabilities.
- [ ] Citations: `Plan` passages map to `citation` events with `n`, `file_id`, `page`, and a snippet ≤ 240 chars.
- [ ] DOCX zip-bomb and billion-laughs fixtures → `corrupt`/`too_large` within limits, sidecar memory stays < 1 GiB.
- [ ] Perf: 300-page PDF ingest p95 < 90 s. Retrieval SQL p95 < 40 ms on a 50k-chunk workspace. `-race` and `goleak` clean.
