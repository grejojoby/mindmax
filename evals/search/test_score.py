"""Offline contract regressions; fixture rankings are hand-authored, not retrieval."""
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import subprocess
import sys
from unittest.mock import patch
import unittest

from score import ContractError, load_json, score_files

FIXTURES = Path(__file__).parent / "fixtures"


class ScoreTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.paths = [Path(self.temp.name) / name for name in ("corpus.json", "queries.json", "run.json")]
        self.corpus, self.queries, self.run = [json.loads((FIXTURES / name).read_text()) for name in
                                              ("corpus.v1.json", "queries.v1.json", "run.label-replay.v1.json")]

    def evaluate(self):
        for path, value in zip(self.paths[:2], [self.corpus, self.queries]):
            path.write_text(json.dumps(value, ensure_ascii=False))
        self.run["corpus_sha256"], self.run["queries_sha256"] = [
            hashlib.sha256(path.read_bytes()).hexdigest() for path in self.paths[:2]]
        self.paths[2].write_text(json.dumps(self.run))
        return score_files(*self.paths)

    def test_fabricated_perfect_labels_never_qualify_release(self):
        report = self.evaluate()
        self.assertFalse(report["release_qualified"])
        self.assertTrue(report["all_groups_meet_recall_target"])
        self.assertEqual({k: v["queries"] for k, v in report["per_language"].items()},
                         {"en": 4, "hi": 4, "hinglish": 4})
        self.assertEqual(report["cross_language"]["queries"], 3)

    def test_metric_math_and_bad_language_cannot_hide(self):
        # en-1 has two relevant chunks; one at rank 2 means recall .5 and RR .5.
        self.run["results"][0]["ranked"] = [self.run["results"][1]["ranked"][0],
                                                 self.run["results"][0]["ranked"][0]]
        for row in self.run["results"][8:]:
            row["ranked"] = []
        report = self.evaluate()
        self.assertEqual(report["per_query"][0]["recall_at_10"], .5)
        self.assertEqual(report["per_query"][0]["reciprocal_rank"], .5)
        self.assertEqual(report["per_language"]["en"]["recall_at_10"], .875)
        self.assertEqual(report["per_language"]["hinglish"]["recall_at_10"], 0)
        self.assertFalse(report["all_groups_meet_recall_target"])

    def test_rejects_missing_duplicate_and_unknown_queries(self):
        original = copy.deepcopy(self.run["results"])
        for rows in (original[:-1], original + [original[0]], original + [{"query_id": "absent", "ranked": []}]):
            with self.subTest(rows=len(rows)):
                self.run["results"] = rows
                with self.assertRaises(ContractError):
                    self.evaluate()

    def test_rejects_unknown_duplicate_stale_and_wrong_document_results(self):
        result = self.run["results"][0]
        good = copy.deepcopy(result["ranked"][0])
        for changes in ({"chunk_id": "unknown"}, {"document_id": "other"},
                        {"document_revision": 1}, {"chunk_revision": 999}):
            with self.subTest(changes=changes):
                result["ranked"] = [dict(good, **changes)]
                with self.assertRaises(ContractError):
                    self.evaluate()
        result["ranked"] = [good, good]
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_denies_private_trash_revoked_expired_and_obsolete_chunks(self):
        # All have known IDs; permission/revision rejection must precede metrics.
        for chunk_id in ("private:1", "trash:1", "revoked:1", "expired:1", "launch:old"):
            with self.subTest(chunk=chunk_id):
                doc = next(d for d in self.corpus["documents"] if any(c["id"] == chunk_id for c in d["chunks"]))
                chunk = next(c for c in doc["chunks"] if c["id"] == chunk_id)
                self.run["results"][0]["ranked"] = [{"document_id": doc["id"], "chunk_id": chunk_id,
                    "document_revision": chunk["document_revision"], "chunk_revision": chunk["revision"]}]
                with self.assertRaises(ContractError):
                    self.evaluate()

    def test_live_share_is_allowed_and_scope_still_applies(self):
        # hi-2 is explicitly shared by bob with alice.
        self.evaluate()
        self.queries["queries"][5]["scope_document_ids"] = ["launch"]
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_relevance_labels_must_be_authorized_and_current(self):
        self.queries["queries"][0]["user_id"] = "stranger"
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_schema_versions_missing_keys_and_wrong_types_fail_closed(self):
        cases = [("schema_version", 2), ("schema_version", True), ("unknown", 1),
                 ("results", {}), ("kind", "human-approved")]
        for key, value in cases:
            with self.subTest(key=key, value=value):
                original = copy.deepcopy(self.run)
                self.run[key] = value
                with self.assertRaises(ContractError):
                    self.evaluate()
                self.run = original
        del self.corpus["documents"][0]["trashed"]
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_nested_scalar_validation_and_no_release_override(self):
        for key, value in (("cross_language", "false"), ("scope_document_ids", [1]),
                           ("relevant", []), ("release_qualified", True)):
            with self.subTest(key=key):
                original = copy.deepcopy(self.queries)
                self.queries["queries"][0][key] = value
                with self.assertRaises(ContractError):
                    self.evaluate()
                self.queries = original

    def test_source_byte_checksums_reject_even_whitespace_change(self):
        self.evaluate()
        for path in self.paths[:2]:
            original = path.read_bytes()
            path.write_bytes(original + b"\n")
            with self.assertRaises(ContractError):
                score_files(*self.paths)
            path.write_bytes(original)

    def test_committed_replay_binds_exact_fixture_files(self):
        report = score_files(FIXTURES / "corpus.v1.json", FIXTURES / "queries.v1.json",
                             FIXTURES / "run.label-replay.v1.json")
        self.assertEqual(report["fixture_mechanics"], "passed")
        self.assertFalse(report["release_qualified"])

    def test_recall_cutoff_and_untruncated_mrr(self):
        self.corpus["documents"][1]["chunks"].append({"id": "cedar:negative", "revision": 1,
            "document_revision": 1, "language": "en", "text": "A fabricated irrelevant negative."})
        ranking = []
        for doc in self.corpus["documents"]:
            if doc["id"] in ("private", "trash", "revoked", "expired"):
                continue
            for chunk in doc["chunks"]:
                if chunk["id"] != "cedar:1" and chunk["document_revision"] == doc["revision"]:
                    ranking.append({"document_id": doc["id"], "document_revision": doc["revision"],
                        "chunk_id": chunk["id"], "chunk_revision": chunk["revision"]})
        ranking.append(self.run["results"][1]["ranked"][0])
        self.assertEqual(len(ranking), 11)
        self.run["results"][1]["ranked"] = ranking
        row = self.evaluate()["per_query"][1]
        self.assertEqual(row["recall_at_10"], 0)
        self.assertAlmostEqual(row["reciprocal_rank"], 1 / 11)
        # A bad result at rank 12 still invalidates the run.
        ranking.append({"document_id": "private", "document_revision": 1,
                        "chunk_id": "private:1", "chunk_revision": 1})
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_single_read_snapshot_even_if_source_changes(self):
        self.evaluate()
        original_read = Path.read_bytes
        calls = {}

        def changing_read(path):
            calls[path] = calls.get(path, 0) + 1
            raw = original_read(path)
            path.write_text("null")
            return raw

        with patch.object(Path, "read_bytes", changing_read):
            report = score_files(*self.paths)
        self.assertEqual(set(calls.values()), {1})
        self.assertEqual(report["fixture_mechanics"], "passed")

    def test_unreadable_and_malformed_cli_emit_no_partial_report_or_private_text(self):
        for raw in (None, '{"private-note-title": 1, "private-note-title": 2}',
                    '{"private-note-title": "\\ud800"} trailing'):
            path = self.paths[0]
            if raw is not None:
                path.write_text(raw)
            result = subprocess.run([sys.executable, str(FIXTURES.parent / "score.py"),
                *map(str, self.paths)], capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertEqual(result.stdout, "")
            self.assertNotIn("private-note-title", result.stderr)
            self.assertNotIn("Traceback", result.stderr)
            if path.exists():
                path.unlink()

    def test_wrong_encoding_and_surrogates_fail_closed(self):
        self.paths[0].write_bytes('{"id":"x"}'.encode("utf-16"))
        with self.assertRaises(ContractError):
            load_json(self.paths[0])
        self.run["configuration"]["query_prefix"] = "\ud800"
        with self.assertRaises(ContractError):
            self.evaluate()

    def test_strict_json_rejects_duplicates_nonfinite_and_malformed(self):
        path = self.paths[0]
        for raw in ('{"id":1,"id":2}', '{"nested":{"id":1,"id":2}}',
                    '{"n":NaN}', '{"n":Infinity}', '{} trailing', 'null', '[]'):
            with self.subTest(raw=raw):
                path.write_text(raw)
                with self.assertRaises(ContractError):
                    load_json(path)


if __name__ == "__main__":
    unittest.main()
