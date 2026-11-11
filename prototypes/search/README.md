# Search storage and permission experiment

A disposable P0.4 engineering experiment, not an application implementation or a semantic evaluation. Requires Python 3.10+ and Docker at `/usr/local/bin/docker`; no Python packages. Runs PostgreSQL/pgvector with no network or published port, 2 CPU, 4 GiB memory and swap disabled. It creates and removes only its UUID-named container and anonymous data volume; no existing database or container is used.

```sh
python3 -m unittest discover -s prototypes/search -v
# Small real-PostgreSQL permission-validator regression, including NULL shares.
python3 prototypes/search/postgres_smoke.py -v
# Measured bounded subset: 20,000 documents / 100,000 chunks.
python3 prototypes/search/benchmark.py --documents 20000 --queries 12 \
  --output /tmp/search-100k-chunks.json
python3 prototypes/search/verify_report.py /tmp/search-100k-chunks.json
# Full proposed scale: 100,000 documents / 500,000 chunks.
python3 prototypes/search/benchmark.py --documents 100000 --queries 25 \
  --output /tmp/search-500k-chunks.json
```

An existing output file is never overwritten. Database data is disposable; keep only small JSON reports. Containers use a pinned official pgvector project image tag **and digest**, PostgreSQL 17 and pgvector 0.8.1. Database settings, server versions, relation/index bytes, actual cgroup peak memory, swap/OOM counters, representative plans, query IDs/timings and recall are recorded in the report. Do not interpret total cgroup memory (which includes page cache) as PostgreSQL private RSS. The report retains no recordings, private text, or external embeddings. An interrupted run removes the owned container through Python's `finally` path; after a forced host/process kill, identify the exact UUID-named container from the run before removing that one container.

The deterministic corpus has five synthetic vectors per document at 384 dimensions, fixed seeded random float32 values and halfvec casts of those **same** values. Synthetic English, Devanagari Hindi and Roman Hinglish text repeats 2–16 template sentences per document. The text is not embedded; uniform random vectors deliberately test geometry/storage/ANN behavior, and are a difficult high-dimensional ANN distribution. They cannot score multilingual model quality or realistic semantic ranking. Query vectors are selected corpus float32 vectors spread deterministically over the corpus, so the own-row neighbor can make this easier than independent queries. The full scale command is still synthetic and does not satisfy human semantic-quality gates.

Two ownership columns model balanced ownership across 25 accounts and one account owning half the corpus. Shares use the fixed evaluation time 2026-11-11T00:00:00Z for reproducibility. Read-time SQL filters enforce ownership or an unexpired/unrevoked share, exclude trash and outdated vector revisions, and precede the result limit. The exact path materializes authorized candidates before distance ranking. ANN applies the same checks inside SQL; pgvector internally traverses a global graph and filters candidates, so it is **not** an authorization-prefiltered ANN graph. A saved-report verifier independently reconstructs fixture permissions and validates vector/keyword IDs. IDs are revalidated before any simulated context assembly; no private candidate content leaves the database.

Explicit adversarial documents 2–4 are shared with user 26: only document 2 is live, document 3 is expired, and document 4 is revoked. Document 5 is trashed; document 7 has no current chunks. Permission-change checks revoke, expire and trash document 2 and mark its source chunk outdated without rebuilding the vector index. Three language-specific keyword smoke cases use PostgreSQL `simple` FTS and GIN; they do not establish Hindi linguistic quality. The remaining deterministic metadata includes ordinary shares/deletions and old revisions.

Every slice receives one warmup, then sequential database timings (planning/execution/result aggregation, excluding Docker/psql transport). Exact float32 authorized top-10 is ground truth for both representations and ANN variants. HNSW uses m=16, ef_construction=64; default search uses ef_search=40 without iterative scans; bounded iterative search uses ef_search=100, strict_order, max_scan_tuples=20,000 and scan_mem_multiplier=2. ANN is deliberately forced for a diagnostic comparison; a production optimizer may sensibly choose an exact path. Plans must prove the HNSW index was used. Recall is numeric agreement with exact synthetic geometry, not human relevance. The report also replays an underfilled-result fallback using the already measured exact result for the same scope/query/representation. Its serial time is an estimate obtained by adding the two measured database times; it is not a separately timed production fallback. It only fixes missing result counts and cannot detect poor recall when ANN already returns ten results. Only 12 samples per slice are recorded in the bounded run; p95 is descriptive and not a load/SLA claim. Zero-result denied scopes receive recall 1 by convention and must be excluded from meaningful ANN recall aggregation.

See [the measured report](../../docs/evaluations/search-storage.md) for evidence and remaining P0.4 gates.
