# Semantic index contract (P3.3)

26 November 2026 · Built: the indexing side of meaning-based search. Nothing queries the vectors yet: hybrid results
are P3.4. Code: migration `0020_semantic_index.sql`, `internal/semantic`, `meetings.Handler.EmbeddingConfig/Embed`.

## Pipeline

1. **Outbox.** A trigger on `mindmax_notes` queues a note in `mindmax_embedding_queue` in the same transaction as any
   insert or change of its title, content or trash state. The queue holds one row per note (re-queuing refreshes it), so
   it is bounded by the number of notes. Existing notes were queued once by the migration.
2. **Claim.** A worker claims the oldest due row with `FOR UPDATE SKIP LOCKED` and leases it for five minutes, so two
   workers never index the same note at once and a crashed worker's note becomes due again.
3. **Chunk.** `semantic.Split` cuts the title and text (`mindmax_note_text`) into chunks of about 900 and at most 1,400
   characters, ending at sentence ends (`.`, `!`, `?`, `।`) or spaces. Every chunk starts with the note title. The same
   note always gives the same chunks; each chunk carries the SHA-256 of its text.
4. **Embed only what changed.** A stored vector is reused for any chunk whose text hash and model match; only new or
   changed chunks are sent, at most 32 per request, after reserving their characters against the embedding budget.
5. **Write or drop.** The chunks are written only if the note is still at the revision that was embedded; a result for an
   older revision is dropped and the newer change is indexed next. The queue row is removed only if no newer change
   re-queued it.
6. **Trash** removes a note's chunks without sending anything; restoring queues it again. Permanently deleting a note
   (not built) would cascade.

## Permissions, models and failures

- Nothing is sent unless AI settings allow note text for embeddings, an embedding model is set and the key can be read.
  Until then notes stay queued and are re-checked hourly; turning embeddings on, or changing the model, queues every live note at once.
- Each chunk records its model, so a model change re-embeds every note; retrieval (P3.4) must use only the current model.
- A provider failure keeps the previous chunks and retries with exponential backoff (1 minute doubling, at most 12 hours).
  An exhausted budget waits an hour without counting an attempt.
- Vectors are pgvector `halfvec` (half precision, any dimension up to 8,192; migration 0022,
  [decision 0006](decisions/0006-pgvector-halfvec.md)). They are normalised before writing; reused vectors are read
  back as `real[]`. There is no approximate index.

## Tested

`TestIndexerIntegration` (PostgreSQL, fake embedder): consent gating, first index, no re-send when unchanged, only the
changed chunk re-sent after an edit, failure keeps chunks and backs off then succeeds, a change made during embedding is
rejected as stale and the newer revision indexed, four concurrent workers embed a new note once, a model change
re-embeds, trash empties the index without sending. Unit tests: deterministic, bounded chunks where an edit at the end
changes one chunk; the embeddings client keeps input order, refuses malformed answers and reserves characters first.
Not measured: indexing time and storage at 100,000 notes; quality of any embedding model on Hindi/Hinglish.
