# P0.4 search storage and retrieval experiment

11 November 2026. **Partial engineering evidence; P0.4 remains open.** This run measures 20,000 synthetic documents / 100,000 chunks, one fifth of the proposed 100,000-document / 500,000-chunk workload. It compares equal 384-dimensional float32 and half-precision representations, exact authorized retrieval, and two HNSW configurations. It does not measure multilingual semantic relevance, multilingual-e5-small inference, or the complete application resource/load gates.

Follow-up, 12 November: the [full-scale synthetic run](search-full-scale.md) completed 100,000 documents / 500,000 chunks using a separate 1,536 MiB bulk-index profile within the same hard 2 CPU / 4 GiB envelope. Its float32 build was interrupted, so build timing is qualified. The measured cgroup peak was 3.62 GiB, above the proposed 3.2 GiB application peak target; full application fit and real semantic quality remain unqualified. The bounded-run numbers below remain historical evidence; the full-scale command's pending status below refers to this report's original date.

The evidence favors starting with exact permission-scoped retrieval and retaining half precision as a storage candidate pending real embedding evaluation. HNSW at these tested settings does not justify a default ANN path or another vector service. These are results for uniform random vectors and this query implementation; they do not establish that HNSW is unsuitable for real note embeddings.

## Reproduce and inspect

The [standard-library harness](../../prototypes/search/benchmark.py), [independent report verifier](../../prototypes/search/verify_report.py), [tests](../../prototypes/search/test_benchmark.py), and [usage notes](../../prototypes/search/README.md) are self-contained. The [raw measured JSON](../../prototypes/search/results/2026-11-11-100k-chunks.json) includes individual timings/IDs, plans, sizes, memory samples and counters. The report is approximately 485 kB; database files and recordings are not retained in Git.

From the repository root:

```sh
python3 -m unittest discover -s prototypes/search -v
python3 prototypes/search/postgres_smoke.py -v
python3 prototypes/search/benchmark.py --documents 20000 --queries 12 \
  --output /tmp/search-100k-chunks.json
python3 prototypes/search/verify_report.py /tmp/search-100k-chunks.json
```

For the full proposed corpus, whose run is still pending:

```sh
python3 prototypes/search/benchmark.py --documents 100000 --queries 25 \
  --output /tmp/search-500k-chunks.json
python3 prototypes/search/verify_report.py /tmp/search-500k-chunks.json
```

The bounded run used a UUID-named ephemeral container, no published port, no network, 2 CPU quota, 4 GiB hard memory limit, and zero permitted swap. It removed its own container and anonymous database volume after completion. The version-pinned image is `pgvector/pgvector:0.8.1-pg17-bookworm@sha256:3e8b3adfd27b5707128f60956f62a793c3c9326ea8cfaf0eab7adccb5d700b21`, from the [pgvector project's image](https://github.com/pgvector/pgvector/tree/v0.8.1#docker). Actual server: **PostgreSQL 17.8, aarch64 Linux, pgvector 0.8.1**, running in OrbStack on this workstation. A planned PostgreSQL 18 deployment candidate remains untested by this experiment. Physical SSD type and independent host load were not controlled; this is a constrained container experiment rather than the full reference-machine acceptance run.

Shared buffers were 256 MiB, work memory 16 MiB, maintenance work memory 512 MiB, all parallel query/index workers zero, autovacuum off for the disposable run, one sequential benchmark connection, and no application, embedding, speech, or import workers. The test stores both vector representations concurrently; production would normally retain one active representation/model. HNSW settings and bounded iterative-scan memory follow the [versioned pgvector documentation](https://github.com/pgvector/pgvector/blob/v0.8.1/README.md#iterative-index-scans) and [PostgreSQL 17 resource settings](https://www.postgresql.org/docs/17/runtime-config-resource.html).

## Corpus and authorization

Float32 vectors use PostgreSQL's seeded random generator (`setseed(0.4242)`) at 384 dimensions. Half vectors are casts of those same values, without truncating dimensions. The first 100 float32 vectors were all distinct. Query vectors are existing float32 corpus vectors spread deterministically over the corpus, so the own-row neighbor can make retrieval easier than fully independent queries. Random vector geometry is intentionally independent of text and cannot demonstrate Hindi/Hinglish semantic quality.

Document metadata contains 6,666 English, 6,667 Devanagari Hindi, and 6,667 Roman Hinglish documents. Each document has five synthetic vectors; its template text repeats 2–16 sentences, averaging 591 Unicode characters (range 134–1,072). These are synthetic metadata/chunk-count fixtures, not real paragraph/transcript chunking or realistic document-length distribution evidence. A single topic and repeated phrases make the keyword cases smoke tests rather than relevance evaluation.

Ownership has two layouts: balanced across 25 accounts and one account owning half the corpus. After deleting trash and excluding stale vector revisions, authorized candidate counts were:

- Balanced account 1: 3,893 chunks; balanced account 2: 3,898.
- Skewed account 1: 48,560; skewed account 2: 2,043.
- Share-only reader 26: 324; denied reader 99: zero.

All retrieval SQL checks ownership or valid direct sharing, trash and current revisions before returning a limited result. The exact query materializes authorized candidates before vector ranking; this uses PostgreSQL's [CTE materialization boundary](https://www.postgresql.org/docs/17/queries-with.html#QUERIES-WITH-CTE-MATERIALIZATION). The ANN queries perform permission checks inside SQL, while HNSW internally traverses its global graph and filters visited candidates. They do not prefilter the ANN graph, and no global private content is returned to a model for filtering. This distinction matters because pgvector documents [filtered ANN candidate starvation](https://github.com/pgvector/pgvector/blob/v0.8.1/README.md#filtering).

Fixed fixtures include a live share, expired share, revoked share, trashed document, and a document with only stale vector revisions. Exact float32 read-time transition checks revoke, expire and trash the live shared document and mark its chunk outdated without rebuilding the vector index, then restore the current revision. The recorded checks passed; dynamic ANN and halfvec permission transitions were not separately exercised. The independent saved-report verifier reconstructed metadata separately from SQL and checked **2,746 returned vector IDs plus all 18 keyword cases: zero unauthorized or obsolete results**. A denied reader always received zero results. This covers synthetic database result IDs; production snippets, citations, caches, AI requests, downloads, jobs and concurrent permission changes remain outside this experiment.

## Storage, index construction and memory

At 384 dimensions, actual `pg_column_size` was **1,544 bytes float32 versus 776 bytes halfvec**, consistent with pgvector's documented `4 × dimensions + 8` and `2 × dimensions + 8` formulas. See the [vector](https://github.com/pgvector/pgvector/blob/v0.8.1/README.md#vector-type) and [halfvec](https://github.com/pgvector/pgvector/blob/v0.8.1/README.md#halfvec-type) definitions.

- Float32 heap: **163,840,000 bytes**; HNSW: **204,808,192 bytes**; table plus all indexes/TOAST: **372,154,368 bytes (354.91 MiB)**.
- Halfvec heap: **91,029,504 bytes**; HNSW: **117,039,104 bytes**; table plus all indexes/TOAST: **211,558,400 bytes (201.76 MiB)**.
- Shared document metadata, simple text-search projection and indexes: **24,354,816 bytes (23.23 MiB)**; GIN alone: **1,859,584 bytes**.
- Database including catalogs and both representations: **616,281,779 bytes**. WAL directory allocation: **603,979,776 bytes**, reported separately and including PostgreSQL's preallocated/recycled segments.

Half precision reduced this freshly built table-plus-index footprint by **43.2%**; vector payload alone fell by 49.7%. Row/page/graph overhead prevents equating payload savings with total storage savings. Relation sizes were captured after builds, before the permission-transition updates; there was no sustained churn, vacuum/compaction, index rebuild, WAL retention, backup, attachment, audio or revision-history test. Neither relation totals nor WAL allocation are total deployment disk requirements. Rebuild headroom and long-running compaction/bloat behavior remain to be measured.

Loading metadata and both representations took **6.30 seconds**. Fresh HNSW builds (`m=16`, `ef_construction=64`) took **147.63 seconds float32** and **95.77 seconds halfvec**, serially in that order. These are one-off wall times including command overhead, not indexing throughput under concurrent edits or a repeated A/B build experiment.

Actual cgroup peak was **1,193,250,816 bytes (1.11 GiB)**, with zero swap, zero memory-limit hits and zero OOM events. Cgroup memory includes PostgreSQL shared/private allocations, kernel allocations and filesystem page cache; it is not private RSS. The raw report retains memory breakdown/counters and samples by phase. This does not prove the full app's <2 GB steady / <3.2 GB peak target: application services, model memory, concurrent workloads and the remaining 400,000 chunks were absent.

## Retrieval measurements

Each of six permission scopes used 12 deterministic query vectors, two representations and three modes: **432 measured vector query cases**, each slice preceded by one warmup. Timings are database planning/execution/result aggregation measured by `clock_timestamp`, excluding Docker/psql transport, query embedding and HTTP. P95 uses nearest rank; with 12 samples it is the largest observation. No cold-cache or steady-load claim is made. HNSW was deliberately forced for the diagnostic comparison, and recorded plans must prove actual HNSW index usage; production can choose an exact plan instead.

Exact float32 authorized top-10 is geometric ground truth. **Halfvec exact retrieval matched every float32 exact top-10 ID in all 72 queries**, including 12 empty denied-reader queries. This supports the storage experiment but cannot approve quantization for human relevance.

Representative exact database p95 values:

- Balanced account 1: **23.41 ms float32 / 26.50 ms halfvec**.
- Skewed account 1, 48,560 authorized candidates: **343.93 ms / 158.27 ms**.
- Share-only reader: **10.70 ms / 10.78 ms**.

Default HNSW uses `ef_search=40`, iterative scanning off. Across the **60 nonempty authorized queries per representation**, mean Recall@10 was **0.112 float32 / 0.102 halfvec**; both returned fewer than ten results in **48/60 cases**. The denied reader is excluded from these recall aggregates; an empty expected/result set receives recall 1 only by convention.

Bounded iterative HNSW uses `ef_search=100`, `iterative_scan=strict_order`, `max_scan_tuples=20000`, and `scan_mem_multiplier=2`. It filled ten results for every nonempty scope, but mean Recall@10 remained **0.213 / 0.207**. For balanced account 1, iterative p95 was **191.29 ms / 153.95 ms**, with recall **0.183 / 0.158**. The dense skewed account improved to recall **0.333 / 0.267**, still far below a useful relevance gate. Some selective/denied iterative cases exceeded 500 ms; the denied halfvec p95 was 1,102 ms. Returning ten items does not establish good recall.

The saved report also replays an underfilled-result fallback using the already measured exact result for the identical scope/query/representation. It triggers **96 times**, replacing underfilled default-HNSW results with authorized exact results. Recorded serial latency is an estimate formed by adding the two measured database times, not a separately timed production fallback. Iterative scans return ten items and therefore never trigger this policy, despite poor recall. A count-only fallback cannot resolve ANN quality loss. Prefer exact retrieval for small authorized sets and reject known-empty scopes before graph traversal; validate any future ANN routing against real embedding recall and latency.

Keyword retrieval ran English `budget`, Hindi `बजट`, and Hinglish `pending` against `simple` FTS/GIN with the same permission/current-document scope. The largest observed database times across six scopes were **127.53 ms English, 80.24 ms Hindi, 63.32 ms Hinglish**. One query per language/scope is a lexical/permission smoke check. It does not establish the keyword p95 target, Hindi stemming/transliteration quality, hybrid RRF quality, or source-citation correctness.

## Verification and remaining gates

Eight standard-library tests pass, the independent raw-report verifier passes, and a deliberate inversion of the revocation condition was rejected by the tests before restoring the correct implementation. A small real-PostgreSQL regression additionally proved that an unshared private row with NULL sharing fields is counted as invalid, alongside expired/revoked shares, trash and stale revisions. The old `NOT (...)` inverse missed the NULL case; `(...) IS NOT TRUE` fixes it. This regression failed before the fix and passed afterward. The independent Python metadata oracle had already validated all saved result IDs, so the measured corpus did not need to be rerun. The verifier rejects missing/duplicate query slices, inconsistent metrics/plans and Python optimized mode. The 500-chunk smoke run and the 100,000-chunk measured run both exercised real PostgreSQL and required HNSW plan evidence. The owned measured container was absent after completion; cached image layers remain available for repeat runs.

P0.4 cannot close until these gates have evidence:

- Full 100,000-document / 500,000-chunk corpus with realistic short/long notes, transcript chunks, revisions, uneven owners and update/delete churn; steady/burst application load, active bounded indexing and repeat/soak measurements on the reference Linux/SSD profile.
- Real multilingual-e5-small embeddings with pinned tokenizer/model/chunking versions, `query:` / `passage:` prefixes, normalization/input limits, original versus optimized CPU runtime comparison, and separately measured embedding latency, batch throughput and worker RSS. The model candidate is described by its [official model card](https://huggingface.co/intfloat/multilingual-e5-small).
- At least 150 human-labelled queries across English, Hindi and Hinglish; cross-language and mixed-script queries, hard negatives and citation correctness; Recall@10 >=0.90 per language group before approving half precision or ANN settings. Synthetic geometric recall is a separate measurement.
- Permission-scoped keyword plus semantic hybrid ranking, realistic share revocation/current-revision races, final context revalidation, cache isolation and the broader production leakage suite.
- Full deployment memory/disk/queue/connection accounting, index-rebuild headroom and bloat/compaction/WAL/backup retention behavior. PostgreSQL 18 compatibility, if selected for the deployment, requires its own pinned run.
