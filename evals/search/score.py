#!/usr/bin/env python3
"""Strict, standard-library offline scoring of externally supplied ranked chunk IDs."""
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import re
import sys

LANGUAGES = ("en", "hi", "hinglish")


class ContractError(ValueError):
    """Invalid input invalidates the entire run, regardless of other query scores."""


def require(condition, message):
    if not condition:
        raise ContractError(message)


def read_document(path):
    def unique_object(pairs):
        obj = {}
        for key, value in pairs:
            require(key not in obj, "duplicate JSON key")
            obj[key] = value
        return obj

    def bad_constant(value):
        raise ContractError("non-finite JSON number")

    try:
        raw = Path(path).read_bytes()
        value = json.loads(raw.decode("utf-8"), object_pairs_hook=unique_object,
                           parse_constant=bad_constant)
    except (OSError, UnicodeError, ValueError, RecursionError) as exc:
        raise ContractError("cannot read strict JSON input") from exc
    require(type(value) is dict, "expected JSON object")
    return value, hashlib.sha256(raw).hexdigest()


def load_json(path):
    return read_document(path)[0]


def fields(obj, names):
    require(type(obj) is dict and set(obj) == set(names.split()),
            f"expected exactly these fields: {names}")


def string(value, allow_empty=False):
    require(type(value) is str and (allow_empty or bool(value.strip())), "expected string of valid length")
    require(not any(0xD800 <= ord(char) <= 0xDFFF for char in value), "invalid Unicode scalar")


def strings(value):
    require(type(value) is list, "expected string array")
    for item in value:
        string(item)
    require(len(value) == len(set(value)), "duplicate string array member")


def revision(value):
    require(type(value) is int and value > 0, "revision must be a positive integer")


def timestamp(value):
    require(type(value) is str and re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", value),
            "timestamp must use UTC YYYY-MM-DDTHH:MM:SSZ")
    try:
        return datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ")
    except ValueError as exc:
        raise ContractError("invalid calendar timestamp") from exc


def envelope(obj, names):
    fields(obj, "schema_version dataset_id provenance " + names)
    require(type(obj["schema_version"]) is int and obj["schema_version"] == 1,
            "unsupported schema_version")
    string(obj["dataset_id"])
    # v1 intentionally cannot certify human annotation or verified retrieval execution.
    require(obj["provenance"] == "synthetic-authored", "v1 supports synthetic-authored inputs only")


def corpus_index(corpus):
    envelope(corpus, "as_of documents")
    now = timestamp(corpus["as_of"])
    require(type(corpus["documents"]) is list and corpus["documents"], "documents must be nonempty array")
    docs, chunks = {}, {}
    for doc in corpus["documents"]:
        fields(doc, "id revision owner_id trashed shares chunks")
        string(doc["id"])
        string(doc["owner_id"])
        revision(doc["revision"])
        require(type(doc["trashed"]) is bool, "trashed must be boolean")
        require(doc["id"] not in docs, "duplicate document ID")
        docs[doc["id"]] = doc
        require(type(doc["shares"]) is list, "shares must be array")
        recipients = set()
        for share in doc["shares"]:
            fields(share, "user_id revoked expires_at")
            string(share["user_id"])
            require(share["user_id"] not in recipients, "duplicate share recipient")
            recipients.add(share["user_id"])
            require(type(share["revoked"]) is bool, "revoked must be boolean")
            if share["expires_at"] is not None:
                timestamp(share["expires_at"])
        require(type(doc["chunks"]) is list and doc["chunks"], "chunks must be nonempty array")
        for chunk in doc["chunks"]:
            fields(chunk, "id revision document_revision language text")
            string(chunk["id"])
            string(chunk["text"])
            revision(chunk["revision"])
            revision(chunk["document_revision"])
            require(chunk["document_revision"] <= doc["revision"], "future chunk document revision")
            require(chunk["language"] in LANGUAGES, "unknown chunk language")
            require(chunk["id"] not in chunks, "duplicate chunk ID")
            chunks[chunk["id"]] = (doc, chunk)
    return docs, chunks, now


def authorized(doc, query, now):
    return (not doc["trashed"] and doc["id"] in query["scope_document_ids"] and
            (doc["owner_id"] == query["user_id"] or any(
                share["user_id"] == query["user_id"] and not share["revoked"] and
                (share["expires_at"] is None or timestamp(share["expires_at"]) > now)
                for share in doc["shares"])))


def references(refs, query, chunks, now):
    require(type(refs) is list, "chunk references must be array")
    seen = set()
    for ref in refs:
        fields(ref, "document_id document_revision chunk_id chunk_revision")
        string(ref["document_id"])
        string(ref["chunk_id"])
        revision(ref["document_revision"])
        revision(ref["chunk_revision"])
        require(ref["chunk_id"] not in seen, "duplicate chunk in ranking or labels")
        seen.add(ref["chunk_id"])
        require(ref["chunk_id"] in chunks, "unknown returned/relevant chunk")
        doc, chunk = chunks[ref["chunk_id"]]
        require(ref["document_id"] == doc["id"] and
                ref["document_revision"] == doc["revision"] == chunk["document_revision"] and
                ref["chunk_revision"] == chunk["revision"], "stale revision or wrong document")
        require(authorized(doc, query, now), "unauthorized, trashed or out-of-scope chunk")
    return [ref["chunk_id"] for ref in refs]


def query_index(queries, corpus, docs, chunks, now):
    envelope(queries, "corpus_dataset_id queries")
    require(queries["corpus_dataset_id"] == corpus["dataset_id"], "query corpus dataset mismatch")
    require(type(queries["queries"]) is list and queries["queries"], "queries must be nonempty array")
    indexed = {}
    for query in queries["queries"]:
        fields(query, "id language text user_id scope_document_ids cross_language relevant")
        for key in ("id", "text", "user_id"):
            string(query[key])
        require(query["id"] not in indexed, "duplicate query ID")
        require(query["language"] in LANGUAGES, "unknown query language")
        require(type(query["cross_language"]) is bool, "cross_language must be boolean")
        strings(query["scope_document_ids"])
        require(query["scope_document_ids"] and set(query["scope_document_ids"]) <= docs.keys(),
                "scope must name known documents")
        relevant = references(query["relevant"], query, chunks, now)
        require(relevant, "each query needs at least one relevant chunk")
        require(query["cross_language"] == any(chunks[c][1]["language"] != query["language"] for c in relevant),
                "cross_language disagrees with relevant chunk languages")
        indexed[query["id"]] = query
    require({q["language"] for q in indexed.values()} == set(LANGUAGES), "missing language group")
    require(any(q["cross_language"] for q in indexed.values()), "missing cross-language queries")
    return indexed


def validate_run(run):
    fields(run, "schema_version run_id kind corpus_sha256 queries_sha256 configuration results")
    require(type(run["schema_version"]) is int and run["schema_version"] == 1, "unsupported run schema_version")
    string(run["run_id"])
    require(run["kind"] in ("fixture-label-replay", "retrieval-output"), "unknown run kind")
    for key in ("corpus_sha256", "queries_sha256"):
        require(type(run[key]) is str and re.fullmatch("[0-9a-f]{64}", run[key]), "invalid SHA-256")
    config = run["configuration"]
    fields(config, "model_id model_revision tokenizer_revision runtime dimensions query_prefix passage_prefix normalization chunking_version ranking")
    for key in ("model_id", "model_revision", "tokenizer_revision", "runtime", "chunking_version", "ranking"):
        string(config[key])
    for key in ("query_prefix", "passage_prefix"):
        string(config[key], allow_empty=True)
    require(type(config["dimensions"]) is int and config["dimensions"] >= 0, "invalid dimensions")
    require(config["normalization"] in ("none", "l2"), "unknown normalization")
    require(type(run["results"]) is list, "results must be array")


def aggregate(rows):
    require(rows, "empty metric group")
    return {"queries": len(rows), "recall_at_10": sum(r["recall_at_10"] for r in rows) / len(rows),
            "mrr": sum(r["reciprocal_rank"] for r in rows) / len(rows)}


def score_files(corpus_path, queries_path, run_path):
    (corpus, corpus_hash), (queries, queries_hash), (run, _) = [
        read_document(path) for path in (corpus_path, queries_path, run_path)]
    validate_run(run)
    require(corpus_hash == run["corpus_sha256"] and queries_hash == run["queries_sha256"],
            "source byte checksum mismatch")
    docs, chunks, now = corpus_index(corpus)
    indexed = query_index(queries, corpus, docs, chunks, now)
    ranked_by_query = {}
    # Validate every result (including ranks beyond ten) before computing ANY metric.
    for row in run["results"]:
        fields(row, "query_id ranked")
        string(row["query_id"])
        require(row["query_id"] in indexed and row["query_id"] not in ranked_by_query,
                "unknown or duplicate result query")
        ranked_by_query[row["query_id"]] = references(row["ranked"], indexed[row["query_id"]], chunks, now)
    require(ranked_by_query.keys() == indexed.keys(), "incomplete result query coverage")
    rows = []
    for query_id, query in indexed.items():
        ranked = ranked_by_query[query_id]
        relevant = {r["chunk_id"] for r in query["relevant"]}
        rows.append({"query_id": query_id, "language": query["language"],
                     "cross_language": query["cross_language"],
                     "recall_at_10": len(set(ranked[:10]) & relevant) / len(relevant),
                     "reciprocal_rank": next((1 / rank for rank, c in enumerate(ranked, 1) if c in relevant), 0)})
    per_language = {lang: aggregate([r for r in rows if r["language"] == lang]) for lang in LANGUAGES}
    cross = aggregate([r for r in rows if r["cross_language"]])
    return {"schema_version": 1, "run_id": run["run_id"], "run_kind": run["kind"],
            "corpus_sha256": run["corpus_sha256"], "queries_sha256": run["queries_sha256"],
            "configuration": run["configuration"], "fixture_mechanics": "passed",
            "per_query": rows, "per_language": per_language, "cross_language": cross,
            "recall_target": .90,
            "all_groups_meet_recall_target": all(g["recall_at_10"] >= .90 for g in [*per_language.values(), cross]),
            "release_qualified": False,
            "qualification_blockers": ["v1 synthetic fixtures are not 150 human-labelled queries",
                                       "recorded configuration does not prove a real retrieval/model run",
                                       "citation correctness, CPU and full application gates remain unmeasured"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("corpus", type=Path)
    parser.add_argument("queries", type=Path)
    parser.add_argument("run", type=Path)
    args = parser.parse_args()
    try:
        report = score_files(args.corpus, args.queries, args.run)
    except ContractError as exc:
        print(f"invalid evaluation: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(report, ensure_ascii=False, indent=2, allow_nan=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
