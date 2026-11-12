#!/usr/bin/env python3
"""Validate saved synthetic results against an independent metadata oracle."""
import json
import math
import statistics
import pathlib
import sys


def can_read(document, layout, user, count):
    # Deliberately independent of SQL permission generation, including explicit fixture overrides.
    owner = 1+(document-1)%25 if layout=='balanced' else (1 if document<=count//2 else 2+(document-1)%24)
    deleted, shared, expired, revoked = document%97==0, document%101==0, document%202==0, document%303==0
    if document in (2,3,4):
        owner, deleted, shared, expired, revoked = 2, False, True, document==3, document==4
    if document==5:
        owner, deleted = 1, True
    if document in (1,7,8):
        owner, deleted = 1, False
    return not deleted and (owner==user or (user==26 and shared and not expired and not revoked))


def verify(report):
    if not __debug__:
        raise RuntimeError('Report verification requires Python assertions; remove -O/PYTHONOPTIMIZE')
    checked = 0
    scopes = ('balanced:1','balanced:2','skew:1','skew:2','balanced:26','balanced:99')
    representations = ('f32','half')
    modes = ('exact','hnsw_default','hnsw_iterative')
    count = report['queries_per_scope']
    assert type(count)==int and 1<=count<=100
    expected_cases = {(scope,rep,mode,q) for scope in scopes for rep in representations for mode in modes for q in range(count)}
    actual_cases = [(r['scope'],r['representation'],r['mode'],r['query']) for r in report['queries']]
    assert len(actual_cases)==len(expected_cases) and set(actual_cases)==expected_cases
    expected_slices = {(scope,rep,mode) for scope in scopes for rep in representations for mode in modes}
    assert set(report['plans'])=={':'.join(key) for key in expected_slices}
    actual_slices = [(r['scope'],r['representation'],r['mode']) for r in report['summary']]
    assert len(actual_slices)==len(expected_slices) and set(actual_slices)==expected_slices
    keywords = {'en':'budget','hi':'बजट','hinglish':'pending'}
    keyword_cases = [(r['scope'],r['language'],r['query']) for r in report['keyword']]
    expected_keywords = {(scope,language,term) for scope in scopes for language,term in keywords.items()}
    assert len(keyword_cases)==len(expected_keywords) and set(keyword_cases)==expected_keywords
    assert report['dimensions']==384 and report['chunks']==report['documents']*5
    assert report['corpus_stats']['distinct_vectors_in_first_100']==min(100,report['chunks'])
    authorized_counts = {}
    for scope in scopes:
        layout,user = scope.split(':')
        authorized_counts[scope] = sum(
            0 if document==7 else (4 if document%11==0 else 5)
            for document in range(1,report['documents']+1)
            if can_read(document,layout,int(user),report['documents']))
    assert report['corpus_stats']['authorized_chunks']==authorized_counts
    exact = {(r['scope'],r['query']):r['ids'] for r in report['queries'] if r['mode']=='exact' and r['representation']=='f32'}
    for key,plan in report['plans'].items():
        encoded = json.dumps(plan)
        representation,mode = key.split(':')[-2:]
        if mode=='exact':
            assert '_hnsw' not in encoded, key
        else:
            assert f'chunks_{representation}_hnsw' in encoded and 'Index Scan' in encoded, key
    for row in report['queries']:
        layout,user = row['scope'].split(':')
        assert len(row['ids'])==len(set(row['ids'])) <= 10
        if row['mode']=='exact':
            assert len(row['ids'])==min(10,authorized_counts[row['scope']]), row
        truth = exact[(row['scope'],row['query'])]
        expected = len(set(truth)&set(row['ids']))/len(truth) if truth else float(not row['ids'])
        assert abs(expected-row['recall_at_10'])<1e-12, row
        for chunk in row['ids']:
            document = 1+(chunk-1)//5
            assert 1 <= chunk <= report['chunks'], row
            assert document!=7 and not(chunk%5==0 and document%11==0), row
            assert can_read(document,layout,int(user),report['documents']), row
            checked += 1
    for row in report['keyword']:
        layout,user = row['scope'].split(':')
        for document in row['ids']:
            assert 1 <= document <= report['documents'] and document!=7, row
            assert can_read(document,layout,int(user),report['documents']), row
            assert {0:'en',1:'hi',2:'hinglish'}[document%3]==row['language'], row
    for summary in report['summary']:
        rows = [r for r in report['queries'] if all(r[key]==summary[key] for key in ('scope','representation','mode'))]
        timing = sorted(r['ms'] for r in rows)
        expected = dict(p50_ms=statistics.median(timing),p95_ms=timing[math.ceil(count*.95)-1],
                        mean_recall_at_10=statistics.mean(r['recall_at_10'] for r in rows),
                        min_results=min(len(r['ids']) for r in rows))
        for key,value in expected.items():
            assert abs(summary[key]-value)<1e-10, (summary,key,value)
    assert report['runtime']['NanoCpus']==2000000000
    assert report['runtime']['Memory']==4294967296
    assert report['runtime']['MemorySwap']==4294967296
    assert report['runtime']['NetworkMode']=='none' and not report['runtime']['PortBindings']
    maintenance = report.get('maintenance_mib',512)
    assert type(maintenance)==int and maintenance in (512,1536)
    assert int(report['settings']['maintenance_work_mem'])==maintenance*1024
    assert report['swap_max_bytes']==0
    counters = dict(line.split() for line in report['memory_events'].splitlines())
    assert int(counters['oom'])==int(counters['oom_kill'])==0
    return {'query_cases':len(report['queries']),'returned_vector_ids_checked':checked,
            'keyword_cases':len(report['keyword']),'unauthorized_or_obsolete_results':0}


if __name__=='__main__':
    print(json.dumps(verify(json.loads(pathlib.Path(sys.argv[1]).read_text())),indent=2))
