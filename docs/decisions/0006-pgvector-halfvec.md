# Meaning search uses pgvector half-precision vectors with exact search

26 November 2026 · P3.4 · chosen by the owner after the [scale run](../evaluations/search-app-scale.md)

Chunk vectors are stored as pgvector `halfvec` (migration 0022). Each query is scored with exact inner product over the
person's own current chunks, which are normalised, so this is the cosine. There is no approximate (HNSW) index.

- **Why:** with plain `real[]` scored in SQL, meaning retrieval at 100,000 notes / 1,536 dimensions in 2 CPU / 4 GiB had
  a p95 of 3.18 s. With `halfvec` it is 371 ms (target 500 ms), and vector storage fell from 1.48 GB to 0.83 GB.
  Half precision matched every float32 exact top-10 in the P0.4 experiments.
- **Not HNSW:** P0.4 found poor recall under permission filtering on synthetic vectors, and a build peak above the
  memory target. Exact search per account is fast enough at the plan's scale. Revisit with real embeddings if accounts
  approach the 20,000-chunk bound.
- **Not fewer dimensions:** that would be about 3× cheaper, but it needs provider support and has an unmeasured
  multilingual quality cost. It can be added later if a real-model evaluation shows quality holds.
- **Cost:** the app role cannot create extensions, so a database admin runs
  `CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public` once. New bundled databases do this in
  `packaging/docker/init-app-db.sh`. Until then `mindmax migrate` stops with that instruction and changes nothing. An
  external database needs pgvector 0.7 or later.
- **SQL:** the app connects with `search_path=pg_catalog`, so pgvector names are qualified: `public.halfvec`,
  `public.vector_dims`, `OPERATOR(public.<#>)`.
