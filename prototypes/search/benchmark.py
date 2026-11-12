#!/usr/bin/env python3
"""Disposable PostgreSQL/pgvector engineering benchmark; Python standard library only."""
import argparse
import datetime
import json
import math
import pathlib
import statistics
import subprocess
import threading
import time
import uuid

IMAGE = 'pgvector/pgvector:0.8.1-pg17-bookworm@sha256:3e8b3adfd27b5707128f60956f62a793c3c9326ea8cfaf0eab7adccb5d700b21'
DOCKER = '/usr/local/bin/docker'
SCOPES = [('balanced', 1), ('balanced', 2), ('skew', 1), ('skew', 2), ('balanced', 26), ('balanced', 99)]
MODES = ('exact', 'hnsw_default', 'hnsw_iterative')
AS_OF = "'2026-11-11T00:00:00Z'::timestamptz"


def validate(documents, dimensions, queries):
    if not 10 <= documents <= 100000 or dimensions != 384 or not 1 <= queries <= 100:
        raise ValueError('documents must be 10..100000, dimensions 384, queries 1..100')


def recall(truth, actual):
    if len(actual) != len(set(actual)):
        raise ValueError('duplicate retrieval IDs')
    return len(set(truth) & set(actual)) / len(truth) if truth else float(not actual)


def permission(layout, user):
    if layout not in ('balanced', 'skew') or user not in (1, 2, 26, 99):
        raise ValueError('unknown permission scope')
    return (f"NOT d.deleted AND (d.owner_{layout} = {user} OR "
            f"(d.share_user = {user} AND NOT d.revoked AND d.share_until > {AS_OF}))")


def retrieval(representation, mode, layout, user, query_id):
    if representation not in ('f32', 'half') or mode not in MODES or not 1 <= query_id <= 1000000:
        raise ValueError('unknown query configuration')
    table = 'chunks_' + representation
    dtype = 'vector' if representation == 'f32' else 'halfvec'
    # Every query uses the same original float32 vector; only the indexed representation changes.
    query = f'(SELECT embedding::{dtype}(384) FROM chunks_f32 WHERE id = {query_id})'
    candidates = (f'SELECT c.id,c.embedding FROM {table} c JOIN documents d ON d.id=c.document_id '
                  f'WHERE c.is_current AND {permission(layout, user)}')
    if mode == 'exact':
        return (f'WITH authorized AS MATERIALIZED ({candidates}) '
                f'SELECT id FROM authorized ORDER BY embedding <=> {query},id LIMIT 10')
    # No second ORDER BY key: pgvector needs the distance operator directly for an index scan.
    # A scalar permission subquery keeps the diagnostic ANN path from being
    # replaced by a cheaper join+exact sort on tiny/selective fixtures.
    return (f'SELECT c.id FROM {table} c WHERE c.is_current AND '
            f'(SELECT {permission(layout, user)} FROM documents d WHERE d.id=c.document_id) '
            f'ORDER BY c.embedding <=> {query} LIMIT 10')


def invalid_results_query(representation, layout, user, ids):
    permission(layout, user)  # Validate the fixed scope; the inverse below is independent.
    if representation not in ('f32','half') or not ids or any(type(i)!=int or i<1 for i in ids):
        raise ValueError('invalid result IDs or representation')
    joined = ','.join(map(str, ids))
    return (f"SELECT count(*) FROM chunks_{representation} c JOIN documents d ON d.id=c.document_id "
            f"WHERE c.id IN ({joined}) AND (NOT c.is_current OR d.deleted OR "
            f"(d.owner_{layout}={user} OR (d.share_user={user} AND d.share_until>{AS_OF} AND d.revoked=false)) IS NOT TRUE);")


def run_command(args, sql=None):
    result = subprocess.run(args, input=sql, text=True, capture_output=True, check=True)
    return result.stdout.strip()


class Database:
    def __init__(self, maintenance_mib=512):
        if type(maintenance_mib) != int or maintenance_mib not in (512, 1536):
            raise ValueError('maintenance_mib must be 512 or 1536')
        self.maintenance_mib = maintenance_mib
        self.name = 'mindmax-search-' + uuid.uuid4().hex[:12]
        self.samples = []
        self.stop = threading.Event()
        self.created = False
        self.phase = 'startup'

    def sql(self, sql):
        return run_command([DOCKER, 'exec', '-i', self.name, 'psql', '-X', '-qAt',
                            '-v', 'ON_ERROR_STOP=1', '-U', 'postgres'], sql)

    def sample(self):
        while not self.stop.is_set():
            try:
                values = run_command([DOCKER, 'exec', self.name, 'sh', '-c',
                                      'cat /sys/fs/cgroup/memory.current /sys/fs/cgroup/memory.peak /sys/fs/cgroup/memory.swap.current']).splitlines()
                self.samples.append({'phase': self.phase, 'current': int(values[0]),
                                     'peak': int(values[1]), 'swap': int(values[2])})
            except (subprocess.SubprocessError, ValueError):
                pass  # Startup races are expected; absence of samples is reported as missing evidence.
            self.stop.wait(2)

    def __enter__(self):
        run_command([DOCKER, 'run', '-d', '--rm', '--name', self.name,
                     '--label', 'mindmax.experiment=search-storage', '--network', 'none',
                     '--cpus', '2', '--memory', '4g', '--memory-swap', '4g', '--shm-size', '256m',
                     '-e', 'POSTGRES_HOST_AUTH_METHOD=trust', IMAGE,
                     '-c', 'shared_buffers=256MB', '-c', 'work_mem=16MB',
                     '-c', f'maintenance_work_mem={self.maintenance_mib}MB', '-c', 'max_connections=10',
                     '-c', 'max_parallel_workers=0', '-c', 'max_parallel_maintenance_workers=0',
                     '-c', 'max_parallel_workers_per_gather=0', '-c', 'autovacuum=off'])
        self.created = True
        self.thread = threading.Thread(target=self.sample, daemon=True)
        self.thread.start()
        try:
            for _ in range(60):
                try:
                    self.sql('SELECT 1;')
                    return self
                except subprocess.CalledProcessError:
                    time.sleep(1)
            raise RuntimeError('PostgreSQL did not become ready')
        except BaseException:
            self.__exit__(None, None, None)
            raise

    def __exit__(self, *_):
        self.stop.set()
        self.thread.join(timeout=10)
        if self.created:
            # Only this UUID-named owned container, including its anonymous PGDATA volume.
            run_command([DOCKER, 'rm', '-f', '-v', self.name])


def load_sql(documents):
    return f"""
CREATE EXTENSION vector;
CREATE TABLE documents AS
SELECT i AS id, 1+(i-1)%25 AS owner_balanced,
       CASE WHEN i <= {documents // 2} THEN 1 ELSE 2+(i-1)%24 END AS owner_skew,
       i%97=0 AS deleted, CASE WHEN i%101=0 THEN 26 END AS share_user,
       CASE WHEN i%202=0 THEN '2026-11-10' ELSE '2027-01-01' END::timestamptz AS share_until,
       i%303=0 AS revoked,
       CASE i%3 WHEN 0 THEN 'en' WHEN 1 THEN 'hi' ELSE 'hinglish' END AS language,
       'Current title ' || i AS title,
       repeat(CASE i%3 WHEN 0 THEN 'Launch budget approval remains pending. Security review on Friday. '
              WHEN 1 THEN 'लॉन्च बजट की मंजूरी बाकी है। सुरक्षा समीक्षा शुक्रवार को होगी। '
              ELSE 'Launch ka budget abhi pending hai. Security review Friday ko hoga. ' END,
              2+i%15) AS body
FROM generate_series(1,{documents}) i;
ALTER TABLE documents ADD PRIMARY KEY(id);
-- Explicit adversarial fixture IDs are stable at every supported corpus size.
UPDATE documents SET owner_balanced=2,owner_skew=2,deleted=false,share_user=26,
 share_until='2027-01-01',revoked=false WHERE id IN (2,3,4);
UPDATE documents SET share_until='2026-11-10' WHERE id=3;
UPDATE documents SET revoked=true WHERE id=4;
UPDATE documents SET owner_balanced=1,owner_skew=1,deleted=true WHERE id=5;
UPDATE documents SET owner_balanced=1,owner_skew=1,deleted=false WHERE id IN (1,7,8);
ALTER TABLE documents ADD COLUMN terms tsvector GENERATED ALWAYS AS
 (to_tsvector('simple',title || ' ' || body)) STORED;
CREATE INDEX documents_terms ON documents USING gin(terms);
CREATE TABLE chunks_f32(id integer PRIMARY KEY,document_id integer NOT NULL,
 is_current boolean NOT NULL,embedding vector(384) NOT NULL);
SELECT setseed(0.4242);
INSERT INTO chunks_f32
 SELECT i,1+(i-1)/5,1+(i-1)/5<>7 AND NOT(i%5=0 AND (1+(i-1)/5)%11=0),
 ARRAY(SELECT (random()*2-1)::real FROM generate_series(1,384) j WHERE i>0)::vector(384)
 FROM generate_series(1,{documents * 5}) i;
CREATE INDEX chunks_f32_document ON chunks_f32(document_id);
CREATE TABLE chunks_half(id integer PRIMARY KEY,document_id integer NOT NULL,
 is_current boolean NOT NULL,embedding halfvec(384) NOT NULL);
INSERT INTO chunks_half SELECT id,document_id,is_current,embedding::halfvec(384) FROM chunks_f32;
CREATE INDEX chunks_half_document ON chunks_half(document_id);
ANALYZE;
"""


def measure_sql(query, mode):
    settings = 'SET LOCAL enable_seqscan=off;SET LOCAL enable_bitmapscan=off;' if mode != 'exact' else ''
    if mode == 'hnsw_default':
        settings += "SET LOCAL hnsw.ef_search=40;SET LOCAL hnsw.iterative_scan=off;"
    if mode == 'hnsw_iterative':
        settings += ("SET LOCAL hnsw.ef_search=100;SET LOCAL hnsw.iterative_scan=strict_order;"
                     "SET LOCAL hnsw.max_scan_tuples=20000;SET LOCAL hnsw.scan_mem_multiplier=2;")
    # Database timing excludes docker/psql startup and transport, includes result aggregation.
    return f"""BEGIN;{settings}
DO $bench$ DECLARE started timestamptz; answer integer[]; elapsed double precision;
BEGIN started:=clock_timestamp();
 SELECT array_agg(id) INTO answer FROM ({query}) retrieved;
 elapsed:=extract(epoch FROM clock_timestamp()-started)*1000;
 INSERT INTO measurements VALUES(elapsed,coalesce(answer,ARRAY[]::integer[]));
END $bench$;
SELECT json_build_object('ms',ms,'ids',ids) FROM measurements;ROLLBACK;"""


def evaluate(db, documents, queries):
    db.sql('CREATE TABLE measurements(ms double precision,ids integer[]);')
    rows, plans, truths = [], {}, {}
    for layout, user in SCOPES:
        for q in range(queries):
            # Fixed stride within the corpus, not independent/stratified workload sampling.
            # At 500k chunks / 25 queries these IDs span only 54..190110.
            qid = 1 + (q * 7919 + 53) % (documents * 5)
            for rep in ('f32', 'half'):
                for mode in MODES:
                    query = retrieval(rep, mode, layout, user, qid)
                    key = f'{layout}:{user}:{rep}:{mode}'
                    if q == 0:
                        # One unreported warmup per slice. Keep representative plans as evidence.
                        db.sql(measure_sql(query, mode))
                        settings = measure_sql(query, mode).split('DO $bench$')[0]
                        plans[key] = json.loads(db.sql(settings + 'EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) ' + query + ';ROLLBACK;'))
                        if mode != 'exact' and 'Index Scan' not in json.dumps(plans[key]):
                            raise AssertionError('ANN case did not use an index: ' + key)
                        if mode != 'exact' and f'chunks_{rep}_hnsw' not in json.dumps(plans[key]):
                            raise AssertionError('ANN case did not use HNSW: ' + key)
                    result = json.loads(db.sql(measure_sql(query, mode)))
                    if rep == 'f32' and mode == 'exact':
                        truths[(layout, user, q)] = result['ids']
                    result.update(scope=f'{layout}:{user}', representation=rep, mode=mode, query=q,
                                  recall_at_10=recall(truths[(layout, user, q)], result['ids']))
                    # Independently check every returned ID against fixture metadata and revision.
                    if result['ids']:
                        invalid = int(db.sql(invalid_results_query(rep, layout, user, result['ids'])))
                        if invalid:
                            raise AssertionError('unauthorized or obsolete result')
                    rows.append(result)
        print('Completed scope', layout, user, flush=True)
    return rows, plans


def check_permission_changes(db):
    """Read-time metadata changes must apply without rebuilding the vector index."""
    query = retrieval('f32', 'exact', 'balanced', 26, 6)
    def contains_six():
        return 6 in json.loads(db.sql(measure_sql(query, 'exact')))['ids']
    if not contains_six():
        raise AssertionError('live share missing')
    for change, restore in [
        ('revoked=true', 'revoked=false'),
        ("share_until='2026-11-10'", "share_until='2027-01-01'"),
        ('deleted=true', 'deleted=false'),
    ]:
        db.sql('UPDATE documents SET ' + change + ' WHERE id=2;')
        if contains_six():
            raise AssertionError('permission change leaked content: ' + change)
        db.sql('UPDATE documents SET ' + restore + ' WHERE id=2;')
    db.sql('UPDATE chunks_f32 SET is_current=false WHERE id=6;')
    if contains_six():
        raise AssertionError('outdated revision was searchable')
    db.sql('UPDATE chunks_f32 SET is_current=true WHERE id=6;')
    if not contains_six():
        raise AssertionError('restored current revision missing')
    return ['live-share', 'revocation', 'expiry', 'trash', 'outdated-revision', 'restored-current']


def percentile(values, fraction):
    return sorted(values)[max(0, math.ceil(len(values)*fraction)-1)]


def corpus_stats(db):
    stats = json.loads(db.sql("SELECT json_build_object('mean_document_chars',avg(length(body)),'min_document_chars',min(length(body)),'max_document_chars',max(length(body)),'language_counts',(SELECT json_object_agg(language,n) FROM (SELECT language,count(*) n FROM documents GROUP BY language) x)) FROM documents;"))
    stats['distinct_vectors_in_first_100'] = int(db.sql('SELECT count(DISTINCT embedding::text) FROM chunks_f32 WHERE id<=100;'))
    stats['authorized_chunks'] = {}
    for layout,user in SCOPES:
        stats['authorized_chunks'][f'{layout}:{user}'] = int(db.sql(
            f'SELECT count(*) FROM chunks_f32 c JOIN documents d ON d.id=c.document_id WHERE c.is_current AND {permission(layout,user)};'))
    return stats


def fallback_simulation(rows):
    """Replay measured IDs; estimate serial DB time, without claiming a load-tested fallback."""
    exact = {(r['scope'], r['representation'], r['query']): r for r in rows if r['mode']=='exact'}
    truth = {(r['scope'], r['query']): r['ids'] for r in rows if r['mode']=='exact' and r['representation']=='f32'}
    outcomes = []
    for row in rows:
        if row['mode']=='exact':
            continue
        baseline = exact[(row['scope'], row['representation'], row['query'])]
        fallback = len(row['ids']) < len(baseline['ids'])
        ids = baseline['ids'] if fallback else row['ids']
        outcomes.append(dict(scope=row['scope'],representation=row['representation'],mode=row['mode'],
            query=row['query'],triggered=fallback,ids=ids,
            estimated_serial_db_ms=row['ms']+(baseline['ms'] if fallback else 0),
            recall_at_10=recall(truth[(row['scope'],row['query'])],ids)))
    return outcomes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--documents', type=int, default=20000)
    parser.add_argument('--dimensions', type=int, default=384)
    parser.add_argument('--queries', type=int, default=12)
    parser.add_argument('--maintenance-mib', type=int, choices=(512, 1536), default=512,
                        help='bounded index-build profile; container remains 2 CPUs / 4 GiB')
    parser.add_argument('--output', type=pathlib.Path, required=True)
    args = parser.parse_args()
    validate(args.documents, args.dimensions, args.queries)
    if args.output.exists():
        parser.error('output already exists; choose a new report path')
    report = {'utc': datetime.datetime.now(datetime.timezone.utc).isoformat(), 'image': IMAGE,
              'documents': args.documents, 'chunks': args.documents*5, 'dimensions': 384,
              'queries_per_scope': args.queries, 'dataset': 'seeded random synthetic vectors; multilingual synthetic text',
              'maintenance_mib': args.maintenance_mib,
              'semantic_quality_measured': False, 'cache': 'one warmup per slice; no cold-cache claims',
              'concurrency': 1, 'workers': 'embedding/speech/import off; parallel SQL/maintenance disabled',
              'duration_seconds': {}}
    with Database(args.maintenance_mib) as db:
        report['container'] = db.name
        runtime = json.loads(run_command([DOCKER, 'inspect', '--format', '{{json .HostConfig}}', db.name]))
        report['runtime'] = {key: runtime[key] for key in ('NanoCpus','Memory','MemorySwap','NetworkMode','PortBindings','ShmSize')}
        for phase, sql in [('load', load_sql(args.documents)),
                           ('index_f32', 'CREATE INDEX chunks_f32_hnsw ON chunks_f32 USING hnsw(embedding vector_cosine_ops) WITH(m=16,ef_construction=64);'),
                           ('index_half', 'CREATE INDEX chunks_half_hnsw ON chunks_half USING hnsw(embedding halfvec_cosine_ops) WITH(m=16,ef_construction=64);')]:
            db.phase = phase
            started = time.monotonic()
            db.sql(sql)
            report['duration_seconds'][phase] = time.monotonic()-started
            print(phase, round(report['duration_seconds'][phase], 2), 'seconds', flush=True)
        report['versions'] = db.sql("SELECT version(); SELECT extversion FROM pg_extension WHERE extname='vector';")
        report['settings'] = json.loads(db.sql("SELECT json_object_agg(name,setting) FROM pg_settings WHERE name IN ('shared_buffers','work_mem','maintenance_work_mem','max_parallel_workers','max_parallel_maintenance_workers','max_parallel_workers_per_gather','autovacuum','block_size');"))
        report['sizes'] = json.loads(db.sql("SELECT json_agg(json_build_object('relation',relname,'heap_bytes',pg_relation_size(relid),'indexes_bytes',pg_indexes_size(relid),'total_bytes',pg_total_relation_size(relid))) FROM pg_stat_user_tables;"))
        report['indexes'] = json.loads(db.sql("SELECT json_object_agg(indexrelname,pg_relation_size(indexrelid)) FROM pg_stat_user_indexes;"))
        report['corpus_stats'] = corpus_stats(db)
        report['payload_bytes'] = json.loads(db.sql("SELECT json_build_object('f32',avg(pg_column_size(embedding))) FROM chunks_f32;"))
        report['payload_bytes'].update(json.loads(db.sql("SELECT json_build_object('half',avg(pg_column_size(embedding))) FROM chunks_half;")))
        # Explicit fixture checks do not use the generated permission helper.
        visible = json.loads(db.sql("SELECT coalesce(json_agg(id ORDER BY id),'[]') FROM documents WHERE id<=8 AND NOT deleted AND (owner_balanced=26 OR (share_user=26 AND NOT revoked AND share_until>'2026-11-11'));"))
        if visible != [2]:
            raise AssertionError('expired/revoked share fixture failed: ' + str(visible))
        report['permission_fixtures'] = {'share_user_26_visible_among_first_8': visible, 'all_vector_results_revalidated': True}
        db.phase = 'retrieval'
        report['queries'], report['plans'] = evaluate(db, args.documents, args.queries)
        report['permission_change_checks'] = check_permission_changes(db)
        report['keyword'] = []
        for language, term in [('en','budget'),('hi','बजट'),('hinglish','pending')]:
            for layout, user in SCOPES:
                query = (f"SELECT d.id FROM documents d WHERE {permission(layout,user)} AND d.language='{language}' "
                         f"AND d.terms @@ plainto_tsquery('simple','{term}') AND EXISTS(SELECT 1 FROM chunks_f32 c WHERE c.document_id=d.id AND c.is_current) "
                         f"ORDER BY ts_rank_cd(d.terms,plainto_tsquery('simple','{term}')) DESC,d.id LIMIT 10")
                result = json.loads(db.sql(measure_sql(query, 'exact')))
                result.update(language=language, query=term, scope=f'{layout}:{user}')
                report['keyword'].append(result)
        db.stop.set()
        db.thread.join(timeout=10)
        final_memory = run_command([DOCKER,'exec',db.name,'sh','-c',
            'cat /sys/fs/cgroup/memory.current /sys/fs/cgroup/memory.peak /sys/fs/cgroup/memory.swap.current']).splitlines()
        db.samples.append(dict(phase='final',current=int(final_memory[0]),peak=int(final_memory[1]),swap=int(final_memory[2])))
        report['memory_stat'] = run_command([DOCKER,'exec',db.name,'cat','/sys/fs/cgroup/memory.stat'])
        report['database_bytes'] = int(db.sql('SELECT pg_database_size(current_database());'))
        report['wal_bytes'] = int(db.sql('SELECT sum(size) FROM pg_ls_waldir();'))
        report['memory_samples'] = db.samples.copy()
        report['cgroup_memory_peak_bytes'] = max((s['peak'] for s in db.samples), default=None)
        report['swap_max_bytes'] = max((s['swap'] for s in db.samples), default=None)
        report['memory_events'] = run_command([DOCKER,'exec',db.name,'cat','/sys/fs/cgroup/memory.events'])
    summaries = []
    for layout,user in SCOPES:
        for rep in ('f32','half'):
            for mode in MODES:
                selected = [r for r in report['queries'] if r['scope']==f'{layout}:{user}' and r['representation']==rep and r['mode']==mode]
                summaries.append({'scope':f'{layout}:{user}','representation':rep,'mode':mode,
                                  'p50_ms':statistics.median(r['ms'] for r in selected),
                                  'p95_ms':percentile([r['ms'] for r in selected],.95),
                                  'mean_recall_at_10':statistics.mean(r['recall_at_10'] for r in selected),
                                  'min_results':min(len(r['ids']) for r in selected)})
    report['summary'] = summaries
    report['fallback_simulation'] = fallback_simulation(report['queries'])
    args.output.parent.mkdir(parents=True,exist_ok=True)
    args.output.write_text(json.dumps(report,ensure_ascii=False,indent=2)+'\n')
    print('Report:', args.output, flush=True)


if __name__ == '__main__':
    main()
