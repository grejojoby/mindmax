import unittest
import copy
import json
import statistics
from pathlib import Path
import benchmark
from verify_report import can_read, verify


class MetricsTests(unittest.TestCase):
    def test_recall_uses_authorized_float32_truth(self):
        self.assertEqual(benchmark.recall([1, 2, 3], [2, 3, 4]), 2 / 3)
        self.assertEqual(benchmark.recall([], []), 1)

    def test_recall_rejects_duplicate_results(self):
        with self.assertRaises(ValueError):
            benchmark.recall([1, 2], [1, 1])

    def test_underfilled_ann_falls_back_within_the_same_scope(self):
        rows = [dict(scope='balanced:26',representation='f32',query=0,mode='exact',ids=[1,2],ms=10),
                dict(scope='balanced:26',representation='f32',query=0,mode='hnsw_default',ids=[1],ms=2)]
        result = benchmark.fallback_simulation(rows)[0]
        self.assertTrue(result['triggered'])
        self.assertEqual(result['ids'], [1,2])
        self.assertEqual(result['estimated_serial_db_ms'], 12)
        self.assertEqual(result['recall_at_10'], 1)

    def test_independent_oracle_rejects_expired_revoked_deleted_and_private(self):
        self.assertTrue(can_read(2,'balanced',26,20000))
        for document in (1,3,4,5,6,7,8):
            self.assertFalse(can_read(document,'balanced',26,20000))
        self.assertTrue(can_read(1,'balanced',1,20000))
        self.assertFalse(can_read(5,'balanced',1,20000))

    def test_saved_report_verification_rejects_missing_duplicate_and_corrupt_cases(self):
        report = json.loads((Path(__file__).parent/'results/2026-11-11-100k-chunks.json').read_text())
        self.assertEqual(verify(report)['query_cases'], 432)
        for mutation in ('queries','keyword','plans','duplicate','recall','maintenance'):
            broken = copy.deepcopy(report)
            if mutation=='duplicate':
                broken['queries'][-1]=broken['queries'][0]
            elif mutation=='recall':
                broken['queries'][0]['recall_at_10']=0
            elif mutation=='maintenance':
                broken['maintenance_mib']=1536  # Saved server settings still say 512 MiB.
            else:
                broken[mutation]={} if mutation=='plans' else []
            with self.subTest(mutation=mutation), self.assertRaises(AssertionError):
                verify(broken)

    def test_small_dataset_is_not_silently_accepted(self):
        with self.assertRaises(ValueError):
            benchmark.validate(9, 384, 4)
        with self.assertRaises(ValueError):
            benchmark.validate(100, 1536, 4)

    def test_maintenance_profile_is_bounded_before_container_creation(self):
        self.assertEqual(benchmark.Database().maintenance_mib, 512)
        self.assertEqual(benchmark.Database(1536).maintenance_mib, 1536)
        for invalid in (0, 511, 1024, 1537, True, '1536'):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                benchmark.Database(invalid)

    def test_report_rejects_underfilled_exact_even_with_consistent_metrics(self):
        report = json.loads((Path(__file__).parent/'results/2026-11-11-100k-chunks.json').read_text())
        exact = next(r for r in report['queries'] if r['scope']=='balanced:1'
                     and r['representation']=='f32' and r['mode']=='exact' and r['query']==0)
        exact['ids'].pop()
        for row in report['queries']:
            if row['scope']==exact['scope'] and row['query']==exact['query']:
                row['recall_at_10']=benchmark.recall(exact['ids'],row['ids'])
        for summary in report['summary']:
            rows=[r for r in report['queries'] if all(r[k]==summary[k] for k in ('scope','representation','mode'))]
            summary['mean_recall_at_10']=statistics.mean(r['recall_at_10'] for r in rows)
            summary['min_results']=min(len(r['ids']) for r in rows)
        with self.assertRaises(AssertionError):
            verify(report)

    def test_report_rejects_authorized_count_disagreeing_with_fixture_oracle(self):
        report = json.loads((Path(__file__).parent/'results/2026-11-11-100k-chunks.json').read_text())
        report['corpus_stats']['authorized_chunks']['balanced:1']=0
        with self.assertRaises(AssertionError):
            verify(report)

    def test_filters_exclude_trash_stale_expired_revoked_and_other_users(self):
        predicate = benchmark.permission('balanced', 26)
        for required in ('NOT d.deleted', 'NOT d.revoked', 'd.share_until', 'd.owner_balanced = 26'):
            self.assertIn(required, predicate)
        query = benchmark.retrieval('f32', 'exact', 'balanced', 26, 1)
        self.assertIn('AS MATERIALIZED', query)
        self.assertIn('c.is_current', query)
        self.assertIn('LIMIT 10', query)

    def test_query_inputs_are_bounded(self):
        with self.assertRaises(ValueError):
            benchmark.permission('owner; DROP TABLE documents', 1)
        with self.assertRaises(ValueError):
            benchmark.retrieval('f32; DROP TABLE documents', 'exact', 'balanced', 1, 1)


if __name__ == '__main__':
    unittest.main()
