# Phase 3 at plan scale: upgrade, keyword search, indexing and meaning search

26 November 2026. This run used the application's own code on 100,000 synthetic notes across 25 accounts: the
migration runner, `search.Handler`, `semantic.Indexer` and `semantic.Retriever`. PostgreSQL ran in a container limited
to **2 CPUs and 4 GiB with no swap**. It used the deployed image (`pgvector/pgvector:0.8.7-pg17-bookworm`, PostgreSQL
17.11) with its default settings (160 MB shared buffers, 4 MB work memory). Embeddings came from a
**deterministic stand-in at 1,536 dimensions**, so every number below is database and application cost. None of it
says anything about retrieval quality.

Two runs on the same seeded corpus: **before** (vectors as `real[]`, scored in SQL) and **after** pgvector `halfvec`
([decision 0006](../decisions/0006-pgvector-halfvec.md), migration 0022) together with the migration-runner fix.

- Raw reports: [before](../../evals/scale/results/2026-11-26-100k-notes-1536d.json),
  [after](../../evals/scale/results/2026-11-26-100k-notes-1536d-halfvec.json)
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

| Measure | Before (`real[]`) | After (`halfvec`) | Proposed target (plan) |
| --- | --- | --- | --- |
| Phase 3 upgrade with the runner | **Failed** at the runner's 30 s limit (44 s without it, migrations 18–21) | 38 s, succeeded (migrations 18–22, no deadline) | must succeed |
| Keyword search, sequential (200 queries) | p50 39 ms, **p95 89 ms**, max 167 ms | p50 36 ms, **p95 81 ms**, max 449 ms | p95 < 200 ms |
| Keyword search, bursts of 5 at once | p50 88 ms, **p95 192 ms**, max 285 ms | p50 85 ms, **p95 210 ms**, max 411 ms | short bursts of 5/s |
| Indexing, one worker, no provider time | 57 notes/s, 91 chunks/s | 58 notes/s, 92 chunks/s | — |
| Meaning retrieval (exact, the account's current chunks) | p50 764 ms, **p95 3.18 s**, max 5.45 s | p50 96 ms, **p95 371 ms**, max 3.81 s | hybrid database retrieval < 500 ms |
| Keyword then meaning, query vector cached | p50 842 ms, p95 1.70 s | p50 136 ms, **p95 371 ms**, max 2.01 s | < 500 ms |
| Chunks (vectors and text) | 1.48 GB (about 9.4 KB per chunk) | 0.83 GB (about 5.3 KB per chunk) | measured, no target |
| Database size | 2.0 GB | 1.34 GB | measured, no target |
| PostgreSQL container memory peak (includes page cache) | 2.05 GB, no OOM kills | 1.40 GB, no OOM kills | app peak ≤ 3.2 GiB |

Keyword search did not change between the runs, so its differences are run-to-run noise. The burst p95 sits right at
the 200 ms target. The single multi-second maxima are first reads of an account's data from disk (cold cache); the
p95 values are warm.

## What this means

- **Fixed: upgrades of large databases.** `Store.Migrate` no longer has its own 30-second deadline, and `mindmax migrate`
  no longer has a 2-minute one. The upgrade is one transaction, so stopping it rolls everything back. Waiting for a
  *lock* is now bounded at 30 s instead, and the command says to stop the server when that happens. Covered by
  `TestMigrationsIntegration`.
- **Keyword search meets its proposed target** on this corpus, including the burst of five (just under).
- **Meaning search did not meet its target with `real[]`, and does with pgvector.** With `real[]`, each row was
  scored in SQL with `unnest`, at about 0.14 ms per chunk at 1,536 dimensions. pgvector `halfvec` scores in compiled
  code. Retrieval stays exact, with no approximate index. The heavy account (18,769 chunks, under the 20,000 bound)
  is included in both runs. See [decision 0006](../decisions/0006-pgvector-halfvec.md). The admin must create the
  extension once (`docs/docker.md`).
- Indexing throughput excludes the provider. With a real embedding service, provider latency and rate limits will
  dominate.

Not measured: the server's HTTP and JSON layers, concurrent saves while indexing, a cold cache after restart, real
note lengths, and a Linux SSD reference machine.
