# P0.4 multilingual retrieval evaluation contract

11 November 2026. **Fixture mechanics only; P0.4 and multilingual search quality remain open.** The standard-library [offline scorer](../../evals/search/score.py) consumes ranked chunk references supplied by another program. It neither retrieves content nor embeds text. Its [12 original fabricated queries](../../evals/search/fixtures/queries.v1.json) are not human-labelled relevance evidence. No model is downloaded or executed by this package.

The [fabricated corpus](../../evals/search/fixtures/corpus.v1.json) includes English, Devanagari Hindi and Roman Hinglish passages. Each query language has four examples, with one cross-language query in each group. Examples cover a negated/conditional launch decision, a conditional supplier payment, similar entities (Cedar/Cider), similar names (Aman/Amaan), and competing owners/dates. The corpus also includes a live direct share, private content, a revoked share, a share expiring exactly at evaluation time, trash, and an obsolete chunk. All names, dates and content are synthetic.

## Run the fixture check

From the repository root, using Python 3 with no third-party packages:

```sh
python3 -m unittest discover -s evals/search -v
python3 evals/search/score.py \
  evals/search/fixtures/corpus.v1.json \
  evals/search/fixtures/queries.v1.json \
  evals/search/fixtures/run.label-replay.v1.json
```

The committed run is **hand-authored label replay**, with `model_id: none-label-replay`, zero dimensions and no embeddings. It intentionally repeats the relevance labels in rank order. Its perfect scores test metric plumbing and validation; they establish no semantic relevance result, citation correctness or model capability. Exit zero means input/fixture mechanics passed, including when numeric recall is low. Invalid input exits 2, prints an error to stderr and emits no partial score report. Release qualification is always false in this version.

## Version 1 input contract

The three fixture JSON files are complete, readable examples of the exact supported fields. The scorer rejects missing/extra fields at every object boundary, duplicate JSON keys (including nested keys), non-finite constants, wrong scalar/container types, duplicate IDs, unsupported schema versions and invalid timestamps. Revisions are positive integers; booleans do not count as integers. UTC timestamps use `YYYY-MM-DDTHH:MM:SSZ`.

- Corpus envelope: `schema_version`, `dataset_id`, `provenance`, `as_of`, `documents`. Version 1 accepts only `synthetic-authored` provenance. A document has stable `id`, current `revision`, `owner_id`, boolean `trashed`, direct `shares`, and `chunks`. Every share names `user_id`, boolean `revoked`, and nullable `expires_at`. Every chunk has globally unique stable `id`, current chunk `revision`, its source `document_revision`, `language`, and original `text`. Obsolete chunks can remain as deny fixtures; they are never valid results or relevance labels.
- Query envelope: `schema_version`, `dataset_id`, `provenance`, `corpus_dataset_id`, `queries`. Every query has stable `id`, `language` (`en`, `hi`, `hinglish`), original `text`, `user_id`, explicit `scope_document_ids`, boolean `cross_language`, and nonempty `relevant`. A relevant reference names `document_id`, `document_revision`, `chunk_id`, `chunk_revision`. All three language groups and at least one cross-language query must exist. The cross-language flag must agree with the language of at least one relevant chunk.
- Run envelope: `schema_version`, `run_id`, `kind`, `corpus_sha256`, `queries_sha256`, `configuration`, `results`. Kind is `fixture-label-replay` or `retrieval-output`; this is a description supplied by the producer, not independently verified execution evidence. Each result has `query_id` and ordered `ranked` references using the same four identity/revision fields. An empty ranking is valid and scores zero. An omitted query is invalid.
- Configuration records `model_id`, immutable producer-supplied `model_revision` and `tokenizer_revision`, `runtime`, integer `dimensions`, `query_prefix`, `passage_prefix`, `normalization` (`none`/`l2`), `chunking_version`, and `ranking`. For real experiments, record exact runtime/build, chunking and ranking settings in these version identifiers or descriptions, including precision/ANN/RRF parameters. This metadata is retained in the report; it does not authenticate a model run.

SHA-256 values bind the **exact UTF-8 source file bytes**, including whitespace. The scorer hashes the same byte snapshot that it parses. Changing corpus content, permission metadata, evaluation time, revisions, query labels or even formatting requires a newly produced run with matching checksums. This catches accidental reuse of stale runs; a producer able to edit both results and checksums is not authenticated by a checksum. No boolean field can promote synthetic inputs to human-reviewed evidence or mark a release qualified.

The corpus snapshot is authoritative for this offline check. Keep stable document/chunk IDs through edits and increment revisions when their semantic source changes; the scorer can validate references within a snapshot but cannot prove revision discipline across snapshots. A corpus version change should also receive a new dataset identifier. Identity references preserve the information needed for source mapping, but human citation inspection and production snippet/segment mapping are still required.

## Authorization and fail-closed scoring

A returned or relevant chunk must exist, name its correct document, match the current document and chunk revisions, and originate from the current document revision. The document must be outside trash, within the query's explicit selected-document scope, and either owned by the querying user or directly shared with that user. Revoked and expired shares are denied; expiry equal to `as_of` is expired. Owners still cannot retrieve trash or an obsolete chunk. Version 1 models personal ownership and direct read shares; it does not model later Projects or inherited permissions.

The scorer validates **every submitted rank**, including ranks beyond ten, and every relevance label before computing any metric. Unknown, repeated, stale, unauthorized or out-of-scope result references invalidate the entire run. Query coverage must be complete and unique, with no unknown query IDs. A high score for another query cannot conceal invalid results. Do not prefilter an invalid ranking before submitting it: a production retrieval adapter must submit exactly the output it wants evaluated.

This is an offline ID-level guard against the supplied permission snapshot. It does not prove SQL permission predicates, concurrent revocation handling, final model-context revalidation, snippets, citations, caches, downloads or model-request isolation. Those remain separate production leakage tests.

## Metrics and interpretation

Recall@10 is the number of distinct relevant chunk IDs in the first ten results divided by the number of labelled relevant chunks. Relevance is binary and chunk-level; there is no document deduplication or partial credit. Reciprocal rank is `1 / first relevant rank` across the **entire supplied ranking**, or zero if no relevant chunk occurs. MRR is the mean reciprocal rank; it is not truncated at ten.

The report retains per-query scores and separate macro means for English, Hindi, Hinglish and the overlapping cross-language subset. There is no overall multilingual mean. `all_groups_meet_recall_target` requires Recall@10 >=0.90 in each of those four reported groups; it is only a numeric diagnostic. The cross-language diagnostic adds visibility without changing the plan's existing per-language acceptance target. Neither this diagnostic nor `fixture_mechanics: passed` means release quality passed. `release_qualified` is a scorer-generated constant false, with explicit outstanding evidence blockers.

## Evidence still required

The plan's acceptance criteria are unchanged: at least **150 human-labelled queries** spanning English, Hindi and Hinglish, Recall@10 >=0.90 **per language**, and citation correctness inspection. Collect a consented, representative corpus and independently reviewed relevance labels, including mixed scripts, cross-language queries, negations, conditional decisions and realistic hard negatives. Document annotation/review provenance, label disagreements, sampling and query distribution; do not reclassify these 12 fabricated examples as human labels. Supporting such evidence requires a reviewed contract/provenance extension, not a boolean toggle in version 1.

Produce actual ranked outputs from pinned multilingual-e5-small with its tokenizer, 384 dimensions, input limits, query/passage prefixes and normalization. Measure the original and optimized CPU runtimes separately for query embedding, indexing throughput and RSS, then compare float32/half precision and exact/HNSW/hybrid retrieval against the same human labels. This package measures none of that. See the separate [storage experiment and remaining resource gates](search-storage.md); its random-vector results are not semantic quality evidence.

Keep private corpora, human labels and real ranked results **outside Git**, preferably outside this checkout. The local [ignore backstop](../../evals/search/.gitignore) excludes `private/`, `corpora/`, `runs/` and `results/` beneath `evals/search`; only the three clearly named synthetic fixtures belong in `fixtures/`. Scored reports contain query/chunk IDs and configuration, so treat them as private metadata too. Git ignores are a backstop and do not replace reviewing staged files.
