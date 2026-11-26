# Phase 3 at plan scale: upgrade, keyword search, indexing and meaning search

26 November 2026. This run used the application's own code on 100,000 synthetic notes across 25 accounts: the
migration runner, `search.Handler`, `semantic.Indexer` and `semantic.Retriever`. PostgreSQL ran in a container limited
to **2 CPUs and 4 GiB with no swap**. It used the deployed image (`pgvector/pgvector:0.8.7-pg17-bookworm`, PostgreSQL
17.11) with its default settings (160 MB shared buffers, 4 MB work memory). Embeddings came from a
**deterministic stand-in at 1,536 dimensions**, so every number below is database and application cost. None of it
says anything about retrieval quality.

- Raw report: [`evals/scale/results/2026-11-26-100k-notes-1536d.json`](../../evals/scale/results/2026-11-26-100k-notes-1536d.json)
- Harness: [`evals/scale`](../../evals/scale), run with `evals/scale/run.sh <new-report.json>`. It creates and
  removes its own container; reports are never overwritten.

## Corpus

| | |
| --- | --- |
| Notes | 100,000 (1,975 in trash); English, Devanagari Hindi and Romanised Hinglish templates with 15% mixed paragraphs |
| Accounts | 25; one heavy account with 12,000 notes, the others about 3,667 each |
| Text | 119 million characters; log-normal lengths, mean 1,194, max 30,073 per note |
| Chunks after indexing | 157,096 (about 5,500 per ordinary account, 18,769 for the heavy one) |

This is not a realistic note-length distribution, revision history or edit workload. The benchmark process ran on the
host, outside the 4 GiB limit; its peak RSS was 39 MB.

## Results

| Measure | Result | Proposed target (plan) |
| --- | --- | --- |
| Phase 3 upgrade (migrations 18–21) with the runner as shipped | **Failed**: the runner's 30 s limit stopped migration 18 and rolled everything back | must succeed |
| The same upgrade without that limit | 44 s | — |
| Keyword search, sequential (200 queries) | p50 39 ms, **p95 89 ms**, max 167 ms | p95 < 200 ms |
| Keyword search, bursts of 5 at once | p50 88 ms, **p95 192 ms**, max 285 ms | short bursts of 5/s |
| Indexing, one worker, no provider time | 57 notes/s, 91 chunks/s (28.7 min for everything) | — |
| Meaning retrieval (exact cosine over the account's current chunks) | p50 764 ms, **p95 3.18 s**, max 5.45 s | hybrid database retrieval < 500 ms |
| Keyword then meaning, query vector cached | p50 842 ms, p95 1.70 s | < 500 ms |
| Database size | 2.0 GB, of which vectors and chunk text 1.48 GB (about 9.4 KB per chunk) and notes 477 MB | measured, no target |
| PostgreSQL container memory peak (includes page cache) | 2.05 GB, no OOM kills | app peak ≤ 3.2 GiB |

## What this means

- **Fixed: upgrades of large databases.** `Store.Migrate` no longer has its own 30-second deadline, and `mindmax migrate`
  no longer has a 2-minute one. The upgrade is one transaction, so stopping it rolls everything back. Waiting for a
  *lock* is now bounded at 30 s instead, and the command says to stop the server when that happens. Covered by
  `TestMigrationsIntegration`.
- **Keyword search meets its proposed target** on this corpus, including the burst of five (just under).
- **Meaning search does not.** Scoring is done in SQL over `real[]` (`unnest` per row). At 1,536 dimensions that costs
  about 0.14 ms per chunk, so even a 5,500-chunk account takes about 0.8 s, and the heavy account takes several seconds.
  Its 18,769 chunks were still under the 20,000-chunk bound, so it was not skipped. The fix is a storage and index
  decision, not tuning. The options are:
  1. **pgvector** `halfvec` with exact or HNSW search. This needs `CREATE EXTENSION vector`, run once by the
     database's admin user, because the Mindmax role is not a superuser and the extension is not trusted. The earlier
     [P0.4 experiment](search-full-scale.md) measured halfvec at 43% less storage, matching float32 top-10, with poor HNSW
     agreement on synthetic geometry.
  2. **Fewer dimensions** (for example, asking the model for 512), which is about 3× cheaper. The quality cost must be
     measured with real multilingual queries first.
  3. Both.

  This is an operator- and quality-affecting choice, so it is left open for a decision. It is not built here.
- Indexing throughput excludes the provider. With a real embedding service, provider latency and rate limits will
  dominate.

Not measured: the server's HTTP and JSON layers, concurrent saves while indexing, a cold cache after restart, real
note lengths, and a Linux SSD reference machine.
