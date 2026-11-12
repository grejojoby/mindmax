# P0.4 full-scale synthetic search experiment

12 November 2026. **The 100,000-document / 500,000-chunk synthetic engineering run completed; P0.4 remains open.** The independent verifier passed all 900 vector cases and 18 keyword cases, checking 5,711 returned vector IDs with zero unauthorized or obsolete results. This completes the proposed synthetic corpus count, not realistic semantic evaluation or complete application load/resource acceptance.

Half precision reduced freshly built table-plus-index storage by 43.2% and matched every measured exact float32 top-10 set. Both tested HNSW configurations had poor agreement with exact synthetic geometry. The final cgroup peak was **3.62 GiB**, above the proposed **3.2 GiB application peak target**, with application/model workers absent. Completing inside the benchmark's 4 GiB hard limit does not establish application fit or waive the resource gate.

## Evidence and reproduction

The [raw completed report](../../prototypes/search/results/2026-11-11-500k-chunks-1536mib.json) retains all per-query timings/IDs, 36 representative plans, relation/index/database/WAL bytes, settings, memory samples and counters. It also explicitly records the interruption and timing qualification described below. The [harness](../../prototypes/search/benchmark.py), [independent verifier](../../prototypes/search/verify_report.py), [tests](../../prototypes/search/test_benchmark.py) and [usage notes](../../prototypes/search/README.md) extend the [bounded 100,000-chunk experiment](search-storage.md). No recordings, private text or external embeddings were used or retained.

```sh
python3 -m unittest discover -s prototypes/search -v
python3 prototypes/search/postgres_smoke.py -v
python3 prototypes/search/verify_report.py \
  prototypes/search/results/2026-11-11-500k-chunks-1536mib.json
# A new run, with a fresh output path; existing reports are never overwritten.
python3 prototypes/search/benchmark.py --documents 100000 --queries 25 \
  --maintenance-mib 1536 --output /tmp/search-500k-chunks-1536mib.json
python3 prototypes/search/verify_report.py /tmp/search-500k-chunks-1536mib.json
```

The image remains pinned to `pgvector/pgvector:0.8.1-pg17-bookworm@sha256:3e8b3adfd27b5707128f60956f62a793c3c9326ea8cfaf0eab7adccb5d700b21`. Actual versions were PostgreSQL 17.8 aarch64 Linux and pgvector 0.8.1, running in OrbStack on this workstation. PostgreSQL 18 remains untested. Physical SSD characteristics and independent host load were not controlled; this is not the reference Linux/SSD application acceptance run.

The hard envelope remained 2 CPU / 4 GiB, zero permitted swap, no published ports or network, 256 MiB shared buffers, 16 MiB query working memory, zero parallel query/index workers, autovacuum off for the disposable run, and one sequential benchmark connection. Application, embedding, speech and import workers were absent. Both representations were stored concurrently. Only the owned UUID container and its anonymous database volume were used; both were verified absent after completion. The earlier owned baseline resources were also verified absent before this run started.

## Separate bulk-index profile and interruption

The completed run used `--maintenance-mib 1536`, confirmed by actual PostgreSQL settings as 1,572,864 KiB. The default remains 512 MiB; only 512 or 1536 is accepted. This tunes index-build working memory within the unchanged hard envelope. It does not approve that maintenance setting under concurrent application workloads.

The [incomplete 512 MiB baseline](../../prototypes/search/results/2026-11-11-500k-chunks-512mib-incomplete.json) was saved before intentionally canceling its owned float32 index build. It records 268,039 / 500,000 tuples after **633.861767 seconds elapsed since the SQL statement started**, a 40.52-second observed load, 1,985,435,315 database bytes and 1,073,741,824 allocated WAL bytes at that snapshot. It has no completed index time, retrieval timing or recall. Slow progress and released graph memory motivated tuning; spill is inferred because the actual client NOTICE was buffered by the subprocess and not retained. Its memory-limit/OOM counters were zero. This is incomplete evidence, not an OOM failure or a completed build comparison.

Raw completed-run harness durations were **29.5591 seconds load, 2,086.8148 seconds float32 HNSW, and 420.5992 seconds halfvec HNSW**, serially in that order. The float32 build crossed a clock/availability interruption, documented in the [interruption artifact](../../prototypes/search/results/2026-11-12-500k-chunks-interruption.json): local UTC checks advanced overnight and again by approximately 3h20 between short requested waits; Docker reads were delayed, and an approval infrastructure error prevented one diagnostic check from executing. A later bounded read succeeded and progress resumed. Host/VM suspension is an inference; the cause and inactive duration were not independently measured. Clock gaps are not active build time, and the unchanged raw monotonic durations are not CPU-time measurements.

The halfvec build completed after resume. Post-resume clock/progress checks remained continuous through retrieval, whose scope completion observations ran from 07:34:06 to 07:43:33 UTC on 12 November. Individual query times use database `clock_timestamp`, excluding Docker/psql transport, embedding and HTTP. No further clock gap was observed during retrieval. This does not make the run an uninterrupted build benchmark, a cold-cache/load test, or a controlled timing A/B against either the incomplete attempt or the smaller corpus. No build speedup is inferred.

## Corpus, permissions and sampling

There were 33,333 English, 33,334 Devanagari Hindi and 33,333 Roman Hinglish documents, with five vectors per document. Template bodies averaged 590.99 Unicode characters (134–1,072). Uniform random seeded 384-dimensional float32 vectors were independent of text; halfvec values were casts of those same values. The first 100 vectors were distinct. These are synthetic chunk-count fixtures, not realistic notes/transcripts, chunking, document-length distributions or sustained revision/delete churn.

The unchanged query formula selects corpus vectors with a fixed stride. All 25 source IDs lie in **54..190110**, only the first **38.0%** of the 500,000-chunk corpus; all source documents are in the first-half dense skew ownership region before deletion/current filters. This is not independent or stratified workload sampling, and own-row neighbors can make geometry easier. Future real-embedding work needs independent/stratified queries and human-labelled test data.

Independently verified authorized current candidate counts were:

- Balanced account 1: **19,441 chunks**; balanced account 2: **19,445**.
- Dense skewed account 1: **242,901**; skewed account 2: **10,137**.
- Share-only reader 26: **1,610**; denied reader 99: **zero**.

Exact retrieval materializes authorized current candidates before ranking. ANN performs the same permission/current checks inside SQL while traversing a global HNSW graph and filtering visited candidates; it is not an authorization-prefiltered ANN graph. Saved plans proved HNSW index use in all ANN slices. No candidate content was returned for model-side permission filtering.

The independent Python oracle reconstructed ownership, live/expired/revoked shares, trash and stale revisions, checked candidate counts and result IDs, and required every exact query to return `min(10, authorized_current_count)` IDs. All 900 vector cases and 18 keyword cases passed, with **5,711 returned vector IDs checked and zero unauthorized or obsolete results**. Exact float32 read-time revocation, expiry, trash and stale/current transitions passed without rebuilding the index. Dynamic ANN/halfvec permission transitions and concurrent races were not separately exercised. Production snippets, citations, caches, AI requests, downloads and jobs remain outside this experiment.

## Storage, WAL and memory

Actual payload size was **1,544 bytes float32 / 776 bytes halfvec** at the same 384 dimensions.

- Float32 heap: **819,200,000 bytes**; HNSW: **1,024,008,192 bytes**; table plus all indexes/TOAST: **1,860,550,656 bytes**.
- Halfvec heap: **455,114,752 bytes**; HNSW: **585,154,560 bytes**; table plus all indexes/TOAST: **1,057,521,664 bytes**.
- Shared document metadata, text-search projection and indexes: **119,398,400 bytes**; GIN alone: **7,553,024 bytes**.
- Database including catalogs and both representations: **3,045,717,683 bytes**. Separately allocated WAL directory: **1,073,741,824 bytes**, including recycled/preallocated segments.

Half precision reduced freshly built table-plus-index storage by **43.16%**, versus **49.74%** for vector payload alone. Relation sizes were captured after builds, before permission-transition updates. They do not include deployment attachments, audio, retained revisions, backups or rebuild headroom. WAL allocation is not total generated WAL or a retention measurement. Churn, bloat, vacuum/compaction and concurrent index rebuilding remain unmeasured.

Final measured cgroup peak was **3,889,721,344 bytes (3.6226 GiB)**. Swap, memory-limit hits and OOM/OOM-kill counters were all **zero**. Cgroup memory includes shared/private allocations, kernel accounting and filesystem page cache; it is not PostgreSQL private RSS. Both vector representations and cache contribute, but **this observed peak exceeds the proposed 3.2 GiB application peak target while application/model workers are absent**. The full-application resource gate remains unqualified and cannot be waived by completing inside a 4 GiB container. A single-representation deployment, application/model memory, steady/burst concurrency and bounded background indexing need direct measurement before claiming fit.

## Retrieval results

Each of six permission scopes received 25 queries, two representations and three modes: **900 measured cases**, one warmup per slice. P95 is nearest rank (the 24th of 25 sorted observations). These are descriptive sequential database timings, not load/SLA or cold-cache evidence. Exact float32 authorized top-10 is synthetic geometric ground truth. **Halfvec exact matched all 150 float32 exact top-10 sets**, including 25 empty denied-reader cases; all 125 nonempty exact cases per representation returned ten results. This cannot approve quantization for human relevance.

Exact database p95, always **float32 / halfvec**:

- Balanced account 1: **176.29 / 205.35 ms**; account 2: **177.62 / 168.47 ms**.
- Dense skewed account 1: **1,126.64 / 589.39 ms**; skewed account 2: **120.79 / 105.86 ms**.
- Share-only reader: **116.12 / 123.21 ms**; denied reader: **52.23 / 76.76 ms**.

Default HNSW used `m=16`, `ef_construction=64`, `ef_search=40`, iterative scanning off. Across **125 nonempty authorized queries per representation**, mean geometric Recall@10 was **0.0416 float32 / 0.0248 halfvec**. Both underfilled **100/125** cases; dense skewed account 1 was the only nonempty scope consistently returning ten. Balanced account 1 default p95 was **415.97 / 157.32 ms**, with recall **0.028 / 0.028**. Dense skewed account 1 p95 was **404.75 / 434.58 ms**, with recall **0.104 / 0.064**.

Bounded iterative HNSW used `ef_search=100`, `iterative_scan=strict_order`, `max_scan_tuples=20000`, and `scan_mem_multiplier=2`. It filled ten results in every nonempty case, but mean Recall@10 was only **0.0736 / 0.0560**. Balanced account 1 iterative p95 was **1,953.18 / 1,512.79 ms**, recall **0.048 / 0.060**. Dense skewed account 1 p95 was **569.78 / 437.36 ms**, recall **0.152 / 0.124**. Share-only iterative p95 reached **5,657.92 / 3,901.20 ms**; denied-reader p95 reached **5,855.95 / 3,822.00 ms**. Empty denied-reader recall is 1 by convention and is excluded from meaningful ANN recall aggregates. All 36 slice summaries and plans remain in the raw report.

The saved underfilled-result fallback replay triggered **200 times**, substituting the already measured exact result for the identical scope/query/representation. Its serial latency is an estimate formed by adding separate measured database times, not a separately timed production fallback. Iterative ANN returned ten results and never triggered this policy despite poor recall; result count alone cannot detect lost neighbors. These results favor retaining exact scoped retrieval as the initial engineering path and requiring real-embedding validation before selecting ANN routing/settings. Uniform random geometry does not establish HNSW's suitability for real note embeddings or justify another vector service.

Keyword smoke tests used PostgreSQL `simple` FTS/GIN for English `budget`, Hindi `बजट` and Hinglish `pending`, with the same permission/current-document checks. Largest observed database times across six scopes were **327.89 ms English, 239.83 ms Hindi and 216.33 ms Hinglish**. One case per language/scope cannot establish keyword p95, Hindi linguistic quality, transliteration, hybrid RRF quality or citation correctness.

## Verification and remaining gates

Eleven standard-library tests pass, including the bounded maintenance profile and independent exact-result cardinality checks. The maintenance test failed before implementation and rejects an intentional guard inversion. Two verifier regressions initially accepted a missing exact ID with recomputed recalls/summaries and an incorrect authorized count; they now reject both. The existing real-PostgreSQL NULL-share permission regression passed. Both saved reports pass the strengthened verifier; no second large run was made for verifier-only changes. The owned completed container and anonymous volume were verified absent, as were the canceled baseline resources.

P0.4 remains open for:

- Real multilingual-e5-small embeddings with pinned tokenizer/model/chunking/runtime versions, prefixes, normalization/input limits, original-versus-optimized CPU comparison, embedding latency/throughput and separately measured worker RSS.
- At least 150 human-labelled English/Hindi/Hinglish queries, independent/stratified source selection, cross-language and mixed-script cases, hard negatives and citations; real relevance gates before approving half precision or ANN. This experiment makes zero model-quality claims.
- Realistic short/long notes and transcript chunks, uneven owners, revisions, update/delete churn, repeat/soak runs and steady/burst application load with bounded background indexing on the reference Linux/SSD profile.
- Hybrid ranking, concurrent permission/current-revision races, final context revalidation, cache isolation and the broader production leakage suite.
- Full deployment memory/disk/connection/queue accounting and resolution of the observed peak-budget issue, index-rebuild/compaction headroom, WAL/backup retention and PostgreSQL 18 compatibility if selected.
