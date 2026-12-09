# SQLite port guide (F2)

7 December 2026. How every package moves from PostgreSQL (pgx) to SQLite. Follows
[decision 0012](decisions/0012-local-first-markdown-files.md). This is the working rulebook for F2. F3 later moves the
notes themselves into files. Until then the notes tables stay in SQLite exactly as they are in PostgreSQL today.

## Choices

- **Driver:** `modernc.org/sqlite` v1.58.0 (SQLite 3.53), pure Go, through `database/sql`. No cgo, so
  `scripts/build.sh` and cross-builds stay unchanged.
- **One file:** `$MINDMAX_DATA_DIR/mindmax.db`. The environment variable `MINDMAX_DATABASE_PATH` overrides it, and
  `:memory:` is accepted in tests. Every connection sets `journal_mode=WAL`, `foreign_keys=ON`, `busy_timeout=10000`
  and `synchronous=NORMAL`. Write transactions start with `BEGIN IMMEDIATE` (`_txlock=immediate`). Read-only
  transactions use plain `BEGIN`.
- **One writer:** a separate `*sql.DB` for writes with `MaxOpenConns(1)`, and a read pool with `MaxOpenConns(4)`.
  `BEGIN IMMEDIATE` on the single writer connection serialises every write transaction, which replaces each
  `FOR UPDATE`, `FOR SHARE`, `SKIP LOCKED` and advisory lock. Under one writer they are not needed. Remove them
  rather than emulate them, and leave a short comment where a lock used to carry meaning.
- **PostgreSQL stays in the code base, not in the binary path.** `db/migrations/` (PostgreSQL) is kept read-only for
  F11. The new line is `db/sqlite/NNNN_*.sql`, which starts at `0001_schema.sql`: the final PostgreSQL schema
  translated (`/tmp/pg-final-schema.sql` was dumped after migration 0040), plus schema version 6. The same ledger
  rules apply: append-only, sha256 checksums in `mindmax_schema_migrations`, fail closed on drift or a newer unknown
  version.
- **Migrations still run only with `mindmax migrate`.** `serve` checks the ledger as today (readiness), so behaviour
  and messages stay the same.

## The `internal/database` API every package uses

```go
type DB struct{ /* writer *sql.DB, reader *sql.DB */ }
func (d *DB) Write(ctx, func(tx *Tx) error) error   // BEGIN IMMEDIATE on the writer; commit on nil, rollback otherwise
func (d *DB) Read(ctx, func(tx *Tx) error) error    // read-only snapshot transaction on the reader pool
func (d *DB) Exec / Query / QueryRow(ctx, sql, args...)   // single statements: Exec on the writer, Query/QueryRow on the reader
type Tx struct{ /* *sql.Tx */ }                      // Exec / Query / QueryRow with the same shapes
var ErrNoRows = sql.ErrNoRows
func IsUnique(err) bool; func IsForeignKey(err) bool  // replace pgconn.PgError code checks
```

- Feature packages take `*database.DB` where they took `*pgxpool.Pool`, and `*database.Tx` where they took `pgx.Tx`.
  The exported cross-package helpers in `notes` (CreateChild, ReplaceIfRevision, Move, Trash, …),
  `meetings.PurgeNotes` and `attachments.PurgeNotes` keep their names and only change the transaction type.
- Explicit `pool.Begin(ctx)` / `defer tx.Rollback` / `tx.Commit` blocks may stay in that shape through
  `d.Begin(ctx) (*Tx, error)` and `d.BeginRead(ctx)`, so ports stay mechanical. Write transactions must go through
  the writer.
- `pgx.CollectRows` / `RowTo…` have small generic helpers in `database` (`Collect[T]`).

## Types

| PostgreSQL | SQLite column | Go side |
| --- | --- | --- |
| `uuid` | `TEXT` (lowercase canonical form) | `string`. Drop `::uuid` casts. Where a cast validated input, validate in Go (`validUUID`) |
| `text`, `varchar` | `TEXT` | unchanged |
| `jsonb` | `TEXT` with `CHECK (json_valid(col))` | `[]byte`/`json.RawMessage` or `string`. Content is stored as the canonical JSON the code already produces |
| `bytea` | `BLOB` | `[]byte` |
| `boolean` | `INTEGER` 0/1 with `CHECK (col IN (0,1))` | `bool` (database/sql converts) |
| `integer`, `bigint` | `INTEGER` | unchanged |
| `real`, `double` | `REAL` | unchanged |
| `timestamptz` | `TEXT`, written as UTC `YYYY-MM-DDTHH:MM:SS.sssZ` | `time.Time` through `database.Time` (Scanner/Valuer). Never compare a Go `time.Time` argument with a stored text column unless it was formatted the same way. Pass `database.TS(t)` |
| `halfvec` | `BLOB` of little-endian float32 | packed and unpacked in Go. Scoring runs in Go (exact inner product, as in decision 0006) |
| `tsvector` generated columns | removed. FTS5 tables plus triggers instead (below) | |
| `text[]`/`uuid[]` parameters (`= ANY($1)`) | `IN (SELECT value FROM json_each(?))` with a JSON array argument | `database.JSONList(ids)` |

Every table is `STRICT` except where a column must hold JSON text or a timestamp default. Those are still
`STRICT`, because `TEXT` columns accept both.

## Expressions

| PostgreSQL | SQLite |
| --- | --- |
| `now()`, `CURRENT_TIMESTAMP`, `clock_timestamp()` | `mm_now()`, a deterministic-per-call scalar registered by `database` that returns the canonical UTC text form. Column defaults use `(strftime('%Y-%m-%dT%H:%M:%fZ','now'))` |
| `now() - interval '30 days'`, `$1::interval` | compute the cutoff in Go and pass `database.TS(cutoff)`. Where SQL must do it, use `strftime('%Y-%m-%dT%H:%M:%fZ','now','-30 days')` |
| `extract(epoch from x)` | `unixepoch(x)`, or compute in Go |
| `RETURNING`, `ON CONFLICT … DO UPDATE`, `WITH RECURSIVE`, `COALESCE`, `NULLS LAST`, `FILTER (WHERE …)`, window functions | supported as is |
| `DISTINCT ON (a) … ORDER BY a, b` | `ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) = 1` in a subquery |
| `greatest`/`least` | `max(a,b)`/`min(a,b)` (scalar forms) |
| `bool_or(x)` | `max(x)` |
| `string_agg(x, ',')` | `group_concat(x, ',')` |
| `x ~ 'regex'` in CHECK | `x GLOB 'blob-[0-9a-f]*' AND length(x)=69`-style checks, or validate in Go and drop the CHECK. Keep the same rule |
| `char_length(x)` | `length(x)` (characters for TEXT). `octet_length(x)` becomes `length(CAST(x AS BLOB))`, or `length(x)` for BLOB |
| `IS DISTINCT FROM` / `IS NOT DISTINCT FROM` | `IS NOT` / `IS` |
| `$n::text`, `$n::bigint` casts | drop them. Use `CAST(? AS INTEGER)` only where needed |
| `public.` schema prefix | drop it (`mindmax_notes`, not `public.mindmax_notes`) |
| `$1, $2` placeholders | keep them. SQLite accepts `$1`, and reuse of `$1` works |
| `pg_catalog.set_config('mindmax.editor', …, true)` + trigger | the trigger stays as `mindmax_note_editor` (AFTER UPDATE OF revision) and reads the one-row `mindmax_editor_context`. The shared save does `INSERT OR REPLACE INTO mindmax_editor_context VALUES (1, editor)` before its UPDATE and `DELETE FROM mindmax_editor_context` after, in the same write transaction. No row gives NULL |
| `mindmax_project_branch(id)`, `mindmax_project_lineage(id)` | inline `WITH RECURSIVE` CTEs, or one Go helper in `projects`/`sharing` returning the SQL fragment |
| `mindmax_note_text(content)` | `mm_note_text(content)`, registered by `database` (see Search) |

## Triggers kept as SQLite triggers

- `mindmax_record_note_change` (sync feed, AFTER INSERT and AFTER UPDATE with a `WHEN` clause that lists the same
  columns compared with `IS NOT`) and `mindmax_record_note_purge` (AFTER DELETE). Use the counter upsert, then
  `INSERT … SELECT current_cursor FROM mindmax_sync_counters WHERE …`.
- `mindmax_enqueue_embedding` (AFTER INSERT/UPDATE with WHEN).

## Search (FTS5)

- `mindmax_notes_fts(title, body)` (external content is not used; a plain FTS5 table keyed by `rowid` =
  `mindmax_notes.rowid`), `tokenize="unicode61 remove_diacritics 0"`. It is kept in sync by **SQLite triggers**
  (AFTER INSERT, AFTER UPDATE OF title, content, deleted_at, AFTER DELETE), exactly as the generated `tsvector`
  column was: a live note has a row, a trashed note has none. The body is `mm_note_text(content)`, a deterministic
  SQL function that `database` registers on every connection and that calls `notes`-independent Go code in
  `internal/database/notetext.go` (every `text` string in order, joined by one space, cut to 250,000 characters,
  the same as `jsonb_path_query(doc,'strict $.**.text')`). No Go write path has to remember the index.
- FTS rowids are not the source tables' implicit rowids (VACUUM may renumber those for TEXT-keyed tables): `mindmax_notes_search_keys` and `mindmax_attachment_text_search_keys` give each row a stable integer `id`, and searches join `fts.rowid = keys.id AND keys.note_id = n.id`.
- `mindmax_attachment_text_fts(body)`, the same, by triggers, for `status='indexed'` rows.
- English stemming: a second column set with `tokenize="porter unicode61 remove_diacritics 0"` replaces
  PostgreSQL's `simple || english` pair. Two FTS tables per source, `_fts` (unicode61) and `_fts_en` (porter), are
  queried together. Title matches weigh more through `bm25(fts, 2.0, 1.0)`.
- Query parsing: the current `websearch_to_tsquery` semantics (quoted phrases, `-not`, `or`) map to an FTS5 query
  string built in Go. Escape every term as a quoted FTS5 string.
- Highlights: `snippet()` / `highlight()` instead of `ts_headline`, with the same markers the API returns today.
- Devanagari and Roman Hinglish tokenisation was checked on 7 December 2026: `unicode61` keeps Devanagari words with
  their matras (`मीटिंग`, `चर्चा`, `बजट` all match, prefix `मीटि*` matches). F2's gate re-runs the Hindi query fixtures.

## Tests

- Integration tests no longer need Docker or an environment URL. Each package's integration test opens a fresh
  database in `t.TempDir()` through `database.OpenTest(t)`, which migrates it and returns a `*DB`. The
  `MINDMAX_*_TEST_DATABASE_URL` skips go away, so these tests now always run in `go test ./...`. Raw seed SQL in tests
  is translated with the same rules.
- `pg_catalog` emptiness checks and `DROP SCHEMA` cleanups are removed.
- Every port must keep each test's intent and assertions. Where a test exercised PostgreSQL concurrency (two
  transactions racing on `FOR UPDATE`), keep it as a concurrent test: one writer means the second waits and then sees
  the first's result, and the expected outcome is the same.
- Baseline: the existing integration tests are the bar. Every test function in a package survives its port, keeps its
  assertions and passes on SQLite. (A PostgreSQL run on 7 December 2026 could not serve as a baseline: the tests refuse
  a `public` schema that holds the pgvector extension, so 17 packages' integration tests did not start.)

## Order (waves)

1. `internal/database`, `db/sqlite/0001_schema.sql`, test helper. (foundation)
2. `identity`, `notes`. (everyone depends on these)
3. `attachments`, `meetings`, `syncfeed`, `tasks`, `decisions`, `filetext`.
4. `sharing`, `navigation`, `semantic`, `search`, `recovery`.
5. `projects`, `answers`, `agents`, `gitsync`, `portability/export`, `portability/importer`.
6. `cmd/mindmax` and `cmd/mindmaxctl` wiring, docs and scripts, removing `pgx` from `go.mod`.

Packages in one wave touch disjoint directories and can be ported in parallel. The tree does not compile between
waves 1 and 6. Each wave's agents run only their own packages' tests (`go test ./internal/<pkg>/`), which need only
the packages below them.
