import test from 'node:test';
import assert from 'node:assert/strict';
import { dayKey, fromKey, journalTitle, titleDay, weekOf, shiftWeek, dayId, journalId } from '../src/journal/journal.ts';

test('day keys and titles round-trip and reject impossible dates', () => {
  assert.equal(dayKey(new Date(2026, 10, 27)), '2026-11-27');
  assert.equal(journalTitle('2026-11-27'), '27 November 2026');
  assert.equal(titleDay('27 November 2026'), '2026-11-27');
  assert.equal(titleDay(' 1 January 2027 '), '2027-01-01');
  assert.equal(titleDay('31 February 2026'), null);
  assert.equal(titleDay('Launch plan'), null);
  assert.equal(fromKey('2026-02-30'), null);
});

test('a week runs Monday to Sunday and moves by whole weeks', () => {
  const week = weekOf('2026-11-27'); // a Friday
  assert.deepEqual(week.map(d => d.key), ['2026-11-23', '2026-11-24', '2026-11-25', '2026-11-26', '2026-11-27', '2026-11-28', '2026-11-29']);
  assert.equal(week[0].label, 'Mon');
  assert.equal(weekOf('2026-11-29')[0].key, '2026-11-23', 'Sunday belongs to the week before');
  assert.equal(shiftWeek('2026-11-27', -1), '2026-11-20');
  assert.equal(shiftWeek('2026-12-30', 1), '2027-01-06');
});

test('day and journal IDs are stable UUIDs, distinct per account, workspace and day', async () => {
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
  const a = await dayId('u1', 'w1', '2026-11-27');
  assert.match(a, uuid);
  assert.equal(a, await dayId('u1', 'w1', '2026-11-27'));
  assert.notEqual(a, await dayId('u1', 'w1', '2026-11-28'));
  assert.notEqual(a, await dayId('u2', 'w1', '2026-11-27'));
  assert.notEqual(a, await dayId('u1', 'w2', '2026-11-27'));
  assert.match(await journalId('u1', 'w1'), uuid);
  assert.notEqual(await journalId('u1', 'w1'), a);
});
