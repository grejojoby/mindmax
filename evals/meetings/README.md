# Meeting evaluation contract v1

This directory contains **synthetic text only**. No consented recordings, bilingual
adjudication, speech results, or measured model quality are supplied. P0.2 remains
incomplete until the real corpus and review requirements are met.

Run from the repository root with Python 3.9+ and a system IANA timezone database:

```sh
python3 -B -m unittest discover -s evals/meetings -p 'test_*.py'
python3 -B evals/meetings/validate.py evals/meetings/example.synthetic.json
python3 -B evals/meetings/validate.py evals/meetings/example.synthetic.json --asset-root evals/meetings
```

The example passes structural and semantic checks, including its text fixture hash
when requested. It reports **zero real corpus hours**, incomplete pilot coverage,
and release qualification `not_evaluated`. Its times, participants, and statements
are fabricated contract examples; they are not synthetic speech or measured ASR.

For a private real manifest, outside the checkout:

```sh
python3 -B evals/meetings/validate.py /private-corpus/manifest.json --asset-root /private-corpus --require-pilot
```

`--asset-root` explicitly enables reading local source files and checking SHA-256
in bounded chunks. A sample denied consent, evaluation use, local processing, or
the requested external scope is rejected without opening its source bytes. Paths
must remain within that directory, including after symlink resolution. Without it, only reference syntax and hash format are checked. Never
use a passing default check as proof a recording exists or its bytes were verified.

`--scope external-audio` or `--scope external-text` checks the corresponding explicit
permission independently; a text grant cannot authorize audio use. The default
scope is local. All invocations remain offline and never upload, invoke a model,
or modify source files. A scope check is not permission to run another service.
Training is a separate allowed use and is never inferred from evaluation consent.

Output is JSON. Exit 0 means the requested validation passed; exit 1 means failure.
Missing coverage alone does not fail a normal metadata check. `--require-pilot`
also requires local file/hash verification, complete pilot coverage, and all real
annotations marked bilingual adjudicated with private review-record references.
It does not qualify a release or establish actual bilingual factual support.

## Files and reports

- `manifest.schema.v1.json`: JSON Schema 2020-12 structural contract, version `1.0`.
- `validate.py`: dependency-free evaluator for the schema keywords used by v1,
  followed by permission, split, timestamp, evidence, and coverage checks. It is
  not a general JSON Schema implementation. Unknown fields fail closed.
- `example.synthetic.json` and `fixtures/synthetic.txt`: deterministic fabricated
  example, including a corrected relative deadline and conditional agreement.
- `annotation.template.v1.json`: shaped draft annotation template copied from the
  example. Replace every turn and label for the actual meeting; do not treat the
  example's claims as ground truth. No recordings belong in this directory.

`schema_valid` describes structure; `manifest_valid` additionally describes semantic
integrity. `pilot_coverage` reports declared real-recording hours and unmet slices,
separately from `bilingual_ground_truth_ready`. On a schema error, coverage is not
computed. Coverage is only acceptable when `manifest_valid` is true. File checks
are opt-in and reported under `asset_verification`. Even a fully covered manifest
cannot assess claim truth: `release_qualification` always remains `not_evaluated`.

The corpus procedure, private-data handling, and remaining work are documented in
[Meeting corpus](../../docs/evaluations/meeting-corpus.md).
