# Hybrid search contract (P3.4)

26 November 2026 · Built: meaning-based results merged with keyword results, with exact chunk citations and a
keyword-only fallback. Code: `internal/semantic/retrieve.go`, `internal/search` (`mode=meaning`), web `src/search/`.

## Retrieval

- **When:** only when asked. Keyword results appear as you type (P3.2); **Also search by meaning** sends
  `GET /api/v1/search?q=…&mode=meaning`. Meaning search embeds the query (one provider request, reserved against the
  embedding budget); the vector is cached in memory for an hour per workspace, model and query, so repeating a search
  sends nothing.
- **What:** exact cosine similarity, computed by pgvector (`halfvec` inner product) in PostgreSQL, over chunks of the person's **own live notes whose chunk
  revision equals the note's current revision**, with the current embedding model and matching dimensions. Vectors are
  normalised when written, so a dot product is the cosine. Shared notes are matched by keywords only (their vectors may
  come from the owner's model).
- **Bounded:** at most 20,000 candidate chunks per query are compared, and the best `3 × limit` chunks are returned. Above
  the bound, meaning search is skipped with a reason. No approximate index is used: the P0.4 benchmark showed HNSW with
  poor recall under permission filtering, and exact search per account is fast enough at the plan's scale
  ([decision 0006](decisions/0006-pgvector-halfvec.md), [scale run](evaluations/search-app-scale.md)).

## Merge and citations

- **Reciprocal rank fusion**, `score = Σ 1/(60 + rank)` over the keyword list and the meaning list (a note's best chunk
  gives its meaning rank). `k = 60` is the common default and **is not tuned on real notes**.
- Each result says how it matched (`keyword`, `meaning` or `both`). Meaning matches carry up to three **sources**: the
  chunk index, the stored chunk text (cut to 280 characters) and its similarity. A source is always the exact stored
  chunk of the current revision. Keyword results keep their highlighted snippet.

## Fallback

Keyword results are always returned. The response's `meaning` says `used`, `off` (embeddings not allowed or not set up),
or `unavailable` (budget used up, too many chunks, provider error or the 8-second timeout), with a sentence shown above the results.

## Measured (mechanics only)

`TestHybridIntegration` runs 7 labelled English, Hindi and Hinglish queries over 7 notes (`internal/search/testdata/eval.json`)
with a fixed **concept stand-in model** that maps words of the three languages to shared concepts:

| Configuration | recall@5 | MRR |
|---|---|---|
| Keyword only | 0.524 | 0.857 |
| Hybrid, RRF k = 60 | 1.000 | 1.000 |

The gain comes from the cross-language queries (बजट finding the English budget note). The stand-in was built to know these
words, so **this proves the merge, citation, staleness and fallback mechanics, not the quality of any real model**.
`TestHybridEvaluationLive` runs the same set against a real model when `MINDMAX_EVAL_EMBEDDING_URL`, `_KEY` and `_MODEL`
are set; it has not been run. The 4 GB benchmark from the backlog has not been run either.

Also tested: citations match the stored chunk; chunks of an edited note are not returned until re-indexed; the candidate
bound; every fallback reason keeps the keyword results.
