import test from 'node:test';
import assert from 'node:assert/strict';
import { decisionsApi, parseDecision, DecisionError } from '../src/decisions/api.ts';
import { linkChains, earlier, groupByMonth, rangeDays, norm, keep } from '../src/decisions/logic.ts';
import { decisionsFromRecords } from '../src/decisions/device.ts';
import { validateRecord } from '../src/offline/device-store.ts';

const d = (o = {}) => ({ id: 'note:n:1', kind: 'decision', text: 'a', condition: null, replaces: null, date: '2026-12-01',
  source: { type: 'note', noteId: 'n', noteTitle: 'N' }, replacedBy: null, alsoInMinutes: false, ...o });

test('parseDecision accepts the server shape and rejects bad ones', () => {
  assert.deepEqual(parseDecision(d()), d());
  assert.equal(parseDecision(d({ kind: 'maybe' })), null);
  assert.equal(parseDecision(d({ source: { type: 'x', noteId: 'n', noteTitle: 'N' } })), null);
  assert.equal(parseDecision(d({ replacedBy: { id: 1 } })), null);
  assert.equal(parseDecision(null), null);
});

test('the client sends the filters and maps failures', async () => {
  const calls = [];
  const api = decisionsApi(async url => { calls.push(url); return { ok: true, json: async () => ({ decisions: [d()], truncated: true }) }; });
  const out = await api.list({ kinds: ['decision', 'rejected'], project: 'p1', from: '2026-12-01', to: '' });
  assert.equal(out.truncated, true);
  assert.equal(calls[0], '/api/v1/decisions?kind=decision%2Crejected&project=p1&from=2026-12-01');
  await assert.rejects(decisionsApi(async () => ({ ok: false, status: 400, json: async () => ({ code: 'invalid', error: 'x' }) })).list({ kinds: [], project: '', from: '', to: '' }), e => e instanceof DecisionError && e.code === 'invalid');
  await assert.rejects(decisionsApi(async () => ({ ok: true, json: async () => ({ decisions: [{}] }) })).list({ kinds: [], project: '', from: '', to: '' }), e => e.code === 'bad_response');
});

test('chains match exact normalised text only; the newest is current', () => {
  const rows = linkChains([
    d({ id: 'old', text: 'Retry only on 503.', date: '2026-11-12' }),
    d({ id: 'new', text: 'Ship it', date: '2026-12-03', replaces: '  retry ONLY on 503. ' }),
    d({ id: 'near', text: 'Other', date: '2026-12-04', replaces: 'retry only on 503' }),
  ]);
  const by = Object.fromEntries(rows.map(r => [r.id, r]));
  assert.equal(by.old.replacedBy.id, 'new');
  assert.equal(by.new.replacedBy, null);
  assert.equal(rows[0].id, 'near');
  assert.deepEqual(earlier(by.new, rows).map(r => r.id), ['old']);
  const cycle = linkChains([d({ id: 'x', text: 'A', date: '2026-12-01', replaces: 'B' }), d({ id: 'y', text: 'B', date: '2026-12-02', replaces: 'A' })]);
  assert.equal(cycle[0].id, 'y');
  assert.equal(cycle[0].replacedBy, null);
});

test('grouping, dates, kinds and normalisation', () => {
  assert.deepEqual(groupByMonth([d({ date: '2026-12-03' }), d({ id: '2', date: '2026-12-01' }), d({ id: '3', date: '2026-11-30' })]).map(g => [g.title, g.rows.length]), [['December 2026', 2], ['November 2026', 1]]);
  assert.deepEqual(rangeDays('7', { from: '', to: '' }, new Date(2026, 11, 10)), { from: '2026-12-04', to: '2026-12-10' });
  assert.deepEqual(rangeDays('any', { from: 'x', to: 'y' }), { from: '', to: '' });
  assert.equal(norm(' A\t b  C '), 'a b c');
  assert.ok(keep(d(), ['decision'], '2026-12-01', '2026-12-01') && !keep(d(), ['rejected'], '', '') && !keep(d(), [], '2026-12-02', ''));
});

const id = c => `${c}${c}${c}${c}${c}${c}${c}${c}-${c}${c}${c}${c}-4${c}${c}${c}-8${c}${c}${c}-${c.repeat(12)}`;
const decision = (n, kind, text, attrs = {}) => ({ type: 'decision', attrs: { id: id(n), kind, ...attrs }, content: [{ type: 'text', text }] });
const record = (content, extra = {}) => ({ note: { id: id('a'), title: 'Plan', revision: 2, updatedAt: '2026-12-02T10:00:00Z', schemaVersion: 5, content: { type: 'doc', content }, ...extra }, dirty: false, pending: null, conflict: null });

test('offline decisions come from cached notes; undated blocks use the cached change day; conflicts are left out', () => {
  const rec = record([decision('b', 'conditional', 'Ship  it', { date: '2026-12-03', condition: 'load test' }), decision('c', 'rejected', 'No board', { date: null })]);
  assert.doesNotThrow(() => validateRecord(rec));
  const rows = decisionsFromRecords([rec], null);
  assert.deepEqual(rows.map(r => [r.id, r.text, r.date, r.condition]), [[`note:${id('a')}:${id('b')}`, 'Ship it', '2026-12-03', 'load test'], [`note:${id('a')}:${id('c')}`, 'No board', '2026-12-02', null]]);
  assert.deepEqual(decisionsFromRecords([rec], id('a')), []);
  assert.deepEqual(decisionsFromRecords([{ ...rec, conflict: rec.note }], null), []);
});
