# :core:database — Implementation Spec
> Folder: `android/core/database/` · Parent: 02 §15 · Screens: — · Backlog: APP-006, APP-104, APP-110 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:** the Room database `TthoronDatabase`:
  - entities, DAOs, type converters, the FTS table
  - `RemoteKey` tables for Paging
  - migrations and schema export
  - the cache retention policy
- **Does NOT own:** network calls or `RemoteMediator` logic (`:core:data` orchestrates both), DataStore data, and tokens (`:core:datastore`).
- Room is the **single source of truth** for UI (02 §15).

## 2. Package & file layout
```
ai.tthoron.core.database/
  TthoronDatabase.kt          @Database(version = 1, exportSchema = true) + TypeConverters
  di/DatabaseModule.kt        Hilt: Room.databaseBuilder(..."tthoron.db"), WAL, query/transaction executors
  converter/Converters.kt     Instant↔Long(ms), enums↔String(name), ImmutableList<String>↔JSON (kotlinx), parts↔JSON
  entity/                     ConversationEntity, ConversationFts, MessageEntity, OutboxEntity, ActiveStreamEntity, DraftEntity,
                              RemoteKeyEntity, SnapshotEntity, LedgerEntryEntity, AgentEntity, FileEntity, ImageEntity
  dao/                        ConversationDao, MessageDao, OutboxDao, ActiveStreamDao, DraftDao, RemoteKeyDao, SnapshotDao,
                              LedgerDao, AgentDao, FileDao, ImageDao, MaintenanceDao
  migration/                  Migrations.kt (manual), AutoMigrationSpecs.kt
schemas/                      exported JSON per version (committed)
```

## 3. Public API
- DAOs and entities are exposed to `:core:data` only. Feature modules cannot depend on this module (android/SPEC §4).
- `TthoronDatabase.clearAllTables()` is called through a `DatabaseWipeHook : WipeHook` (`:core:data` binds it into the set).

## 4. State model (schema)

| Entity (table) | Columns (type) | PK / indices |
|---|---|---|
| `ConversationEntity` (`conversations`) | `id` TEXT, `title` TEXT?, `mode` TEXT, `modelId` TEXT?, `agentId` TEXT?, `headMessageId` TEXT?, `pinned` INT, `archived` INT, `preview` TEXT, `createdAt` INT, `lastMessageAt` INT, `pendingDelete` INT (undo window), `pendingArchive` INT (undo window), `hidden` INT (agent test sessions; never listed), `serverVersion` INT, `cachedAt` INT | PK `id`. Idx `(archived, pendingDelete, hidden, lastMessageAt DESC)`, `(pinned, lastMessageAt DESC)`. All list queries filter `hidden = 0`. |
| `ConversationFts` (`conversations_fts`) | FTS4 `contentEntity = ConversationEntity`, columns `title`, `preview` | — |
| `MessageEntity` (`messages`) | `id` TEXT (server ID, or `localId` until the server assigns one), `localId` TEXT?, `conversationId` TEXT, `parentId` TEXT?, `role` TEXT, `text` TEXT, `partsJson` TEXT, `modelId` TEXT?, `fallbackFrom` TEXT?, `status` TEXT, `generationId` TEXT?, `lastEventId` INT, `creditsMc` INT?, `inTokens` INT?, `outTokens` INT?, `branchIndex` INT?, `branchCount` INT?, `siblingIdsJson` TEXT?, `errorCode` TEXT?, `errorMetaJson` TEXT?, `createdAt` INT, `pathOrder` INT | PK `id`. Idx `(conversationId, pathOrder DESC)`, unique `(localId)`, `(generationId)`. FK `conversationId → conversations.id` ON DELETE CASCADE. |
| `OutboxEntity` (`outbox`) | `localId` TEXT, `kind` TEXT (`send`/`regenerate`/`weave`/`image`), `conversationId` TEXT?, `payloadJson` TEXT, `idempotencyKey` TEXT, `state` TEXT (`queued`/`inflight`/`failed`), `attempts` INT, `lastErrorCode` TEXT?, `createdAt` INT | PK `localId`. Idx `(state, createdAt)`. |
| `ActiveStreamEntity` (`active_streams`) | `generationId` TEXT, `conversationId` TEXT?, `messageId` TEXT, `lane` INT, `lastEventId` INT, `startedAt` INT, `checkpointAt` INT | PK `generationId` |
| `DraftEntity` (`drafts`) | `key` TEXT (conversationId or `"new:<mode>"`), `text` TEXT, `attachmentIdsJson` TEXT, `updatedAt` INT | PK `key` |
| `RemoteKeyEntity` (`remote_keys`) | `scope` TEXT (`conversations`, `messages:<id>`, `ledger`, `images`, `files`), `nextCursor` TEXT?, `endReached` INT, `refreshedAt` INT | PK `scope` |
| `SnapshotEntity` (`snapshots`) | `kind` TEXT (`models`/`plans`/`products`/`config`/`wallet`/`profile`/`subscription`/`usage:<range>:<group>`/`tools`), `json` TEXT, `etag` TEXT?, `fetchedAt` INT | PK `kind` |
| `LedgerEntryEntity` (`ledger`) | `id`, `kind`, `amountMc`, `balanceAfterMc`, `source`?, `refType`?, `refId`?, `modelId`?, `createdAt` | PK `id`. Idx `(createdAt DESC)`. |
| `AgentEntity` (`agents`) | `id`, `scope` (`Mine`/`Workspace`/`Featured`), `json` TEXT (full `Agent`), `pinned` INT, `updatedAt` INT | PK `(id, scope)`. Idx `(scope, pinned, updatedAt DESC)`. |
| `FileEntity` (`files`) | `id`, `name`, `mime`, `sizeBytes`, `pages`?, `purpose`, `status` (incl. `Pending`), `rejectReason`?, `summary`?, `sourceUri`? (local content URI with persisted permission; never synced), `pendingDelete` INT, `createdAt` | PK `id`. Idx `(createdAt DESC)`, `(status)`. |
| `ImageEntity` (`images`) | `id`, `prompt`, `modelId`, `width`, `height`, `url`, `thumbUrl`, `blurhash`?, `urlExpiresAt`, `createdAt` | PK `id`. Idx `(createdAt DESC)`. |

**Decisions:**
- **Small singleton/catalog data is stored as JSON snapshots** (`SnapshotEntity`). Models, plans, config, and wallet are each well under 50 KB. Parsing one blob is cheaper than normalized joins and keeps ETags next to the data.
- **FTS: yes, titles and previews only** (FTS4, default tokenizer). It gives instant offline search over cached threads (APP-SCR-29). The default tokenizer treats non-ASCII as token characters, so space-separated Bangla words match. Prefix queries use `term*`. Message bodies are **not** indexed (size and battery). The server-side trigram search stays authoritative, and results are merged in `:core:data`.
- `pathOrder` holds the position along the active branch path as returned by the server. Paging orders by it, so branch switches don't need timestamp hacks. The order resets when `headMessageId` changes.

### 4.1 Key DAO signatures
```kotlin
@Dao interface ConversationDao {
  @Query("SELECT * FROM conversations WHERE archived = 0 AND pendingDelete = 0 ORDER BY lastMessageAt DESC LIMIT :limit")
  fun observeRecent(limit: Int): Flow<List<ConversationEntity>>
  @Query("SELECT * FROM conversations WHERE pinned = 1 AND pendingDelete = 0 ORDER BY lastMessageAt DESC") fun observePinned(): Flow<List<ConversationEntity>>
  @Query("SELECT * FROM conversations WHERE archived = :archived AND pendingDelete = 0 AND (:mode IS NULL OR mode = :mode) ORDER BY lastMessageAt DESC")
  fun pagingSource(archived: Boolean, mode: String?): PagingSource<Int, ConversationEntity>
  @Query("SELECT c.* FROM conversations c JOIN conversations_fts f ON c.rowid = f.rowid WHERE conversations_fts MATCH :q AND c.pendingDelete = 0 ORDER BY c.lastMessageAt DESC LIMIT 50")
  fun search(q: String): Flow<List<ConversationEntity>>
  @Upsert suspend fun upsertAll(items: List<ConversationEntity>)
  @Query("UPDATE conversations SET pendingDelete = :pending WHERE id = :id") suspend fun setPendingDelete(id: String, pending: Boolean)
}
@Dao interface MessageDao {
  @Query("SELECT * FROM messages WHERE conversationId = :cid ORDER BY pathOrder DESC") fun pagingSource(cid: String): PagingSource<Int, MessageEntity>
  @Query("SELECT * FROM messages WHERE generationId = :gid") suspend fun byGeneration(gid: String): MessageEntity?
  @Query("UPDATE messages SET text = :text, lastEventId = :lastEventId WHERE id = :id") suspend fun checkpoint(id: String, text: String, lastEventId: Long)
  @Transaction suspend fun replacePath(cid: String, items: List<MessageEntity>)   // delete non-pending for cid, insert path
  @Query("UPDATE messages SET id = :serverId WHERE localId = :localId") suspend fun bindServerId(localId: String, serverId: String)
}
@Dao interface OutboxDao { @Query("SELECT * FROM outbox WHERE state IN ('queued','failed') ORDER BY createdAt") suspend fun pending(): List<OutboxEntity>
  @Insert suspend fun insert(e: OutboxEntity); @Query("UPDATE outbox SET state=:s, attempts=attempts+1, lastErrorCode=:err WHERE localId=:id") suspend fun mark(id: String, s: String, err: String?)
  @Query("DELETE FROM outbox WHERE localId = :id") suspend fun delete(id: String) }
@Dao interface ActiveStreamDao { @Upsert suspend fun upsert(e: ActiveStreamEntity); @Query("SELECT * FROM active_streams") suspend fun all(): List<ActiveStreamEntity>
  @Query("DELETE FROM active_streams WHERE generationId = :gid") suspend fun delete(gid: String) }
@Dao interface MaintenanceDao {   // retention (§4.2)
  @Query("""DELETE FROM messages WHERE conversationId NOT IN (SELECT id FROM conversations ORDER BY lastMessageAt DESC LIMIT 30)
            AND status NOT IN ('Pending','Streaming')""") suspend fun pruneColdThreads()
  @Query("""DELETE FROM messages WHERE id IN (SELECT id FROM messages m WHERE m.status = 'Complete' AND
            (SELECT COUNT(*) FROM messages n WHERE n.conversationId = m.conversationId AND n.pathOrder > m.pathOrder) >= 200)""") suspend fun capPerThread()
  @Query("DELETE FROM images WHERE createdAt < :before") suspend fun pruneImages(before: Long)
}
```

### 4.2 Retention policy (`CachePruneWorker` in `:core:data` calls `MaintenanceDao` daily, idle + charging)
- **Messages:** keep the newest **200 per conversation** for the **30 most recent conversations**. Older or colder messages are dropped (re-fetched on demand). `Pending`/`Streaming` rows and anything referenced by `outbox` or `active_streams` are **never** pruned.
- **Conversation metadata:** kept for all cached conversations. Rows the server reports as gone (404 or a retention purge) are deleted.
- **Ledger:** newest 500 rows. **Images and files metadata:** 90 days.
- **Snapshots:** overwritten in place, never pruned.

### 4.3 Paging
- `PagingConfig(pageSize = 30, prefetchDistance = 10, initialLoadSize = 60, enablePlaceholders = false)`.
- The `RemoteMediator` implementations (`:core:data`) use `RemoteKeyEntity.scope`. Keyset cursors are opaque strings from the API (01 §6.1).
- **Messages:** newest-first source. The UI uses `reverseLayout = true`.

### 4.4 Migrations
- `exportSchema = true`. Schema JSON lives in `android/core/database/schemas/` and is reviewed in PRs.
- **Additive changes** use `@AutoMigration`. Renames and drops use `AutoMigrationSpec` or a manual `Migration`.
- **`fallbackToDestructiveMigration` is forbidden.** The outbox and drafts can hold unsent user data.
- Cache-only tables (`snapshots`, `remote_keys`, `ledger`, `images`, `files`, `agents`) may be dropped and recreated inside a manual migration, because they refill from the network.
- Every version bump adds a `MigrationTestHelper` test from every prior shipped version.

## 5. UI composition
N/A.

## 6. Interactions & states
N/A.

## 7. Data & dependencies
- Dependencies: Room (runtime, ktx, paging) via KSP, `:core:model` (enums), `:core:common`, kotlinx-serialization-json (converters).
- Consumers: `:core:data` only.

## 8. Accessibility & localization
- No strings are stored for display except server-provided titles and previews.
- `preview` is computed with `graphemeSafeTake(140)` from `:core:common`.

## 9. Performance
- **WAL mode** (default). The query executor is limited to 4 threads. The transaction executor is a single thread.
- **No queries on the main thread:** `allowMainThreadQueries` is never used, and StrictMode in debug catches violations.
- **Streaming writes are checkpoints, not per token:** `MessageDao.checkpoint` runs at most every 2 s per generation (02 §14 step 6). The final write happens once on `Done`.
- Snapshot JSON is parsed off-main and cached in memory by repositories.
- Hot-query indices are listed in §4. `EXPLAIN QUERY PLAN` is asserted in DAO tests for `observeRecent`, `pagingSource`, and `search`.

## 10. Security & abuse
- The database file `tthoron.db` is **excluded from cloud backup and device transfer** (`dataExtractionRules`, APP-SEC-06).
- At-rest protection relies on file-based encryption plus the app sandbox. SQLCipher is not used (02 §15 decision).
- No tokens, keys, or full phone numbers are stored.
- `clearAllTables()` runs on sign-out, `AuthReuse`, and account deletion (APP-SEC-16).

## 11. Analytics
N/A.

## 12. Tests & acceptance checklist
- [ ] DAO tests (Robolectric, in-memory DB) for every query in §4.1, including `search()` with English and Bangla titles.
- [ ] `replacePath` keeps `Pending`/`Streaming` rows and replaces the rest atomically.
- [ ] Retention: 35 conversations × 250 messages → after pruning, the cold threads hold 0 messages and hot threads hold 200. Pending, streaming, and outbox-linked rows survive.
- [ ] `EXPLAIN QUERY PLAN` uses an index (no `SCAN TABLE`) for the recent, pinned, and message paging queries.
- [ ] Schema JSON for v1 is committed. A CI check fails if an entity changes without a version bump plus migration.
- [ ] `MigrationTestHelper` scaffold exists and is exercised as soon as v2 is introduced.
- [ ] Wipe: `clearAllTables()` empties every table, including FTS shadow tables.

## Device-only images (overrides earlier sections)

New table `local_images(localRef PK, conversationId, messageId, path, sha256, w, h, bytes, createdAt, source)` with indexes on conversationId and createdAt.
