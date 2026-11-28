import test from 'node:test';
import assert from 'node:assert/strict';
import { greeting, dueTasks, readStartOn, MEETING_STATUS } from '../src/home/home-logic.ts';

test('greeting follows the device clock and uses the first name', () => {
  assert.equal(greeting(8, 'Asha Rao'), 'Good morning, Asha');
  assert.equal(greeting(13, 'Asha'), 'Good afternoon, Asha');
  assert.equal(greeting(20, 'Asha'), 'Good evening, Asha');
  assert.equal(greeting(2, ''), 'Good evening');
});

const task = (itemId, due, checked = false) => ({ noteId: 'n', noteTitle: 'Note', noteRevision: 1, itemId, text: itemId, checked, owner: null, due });

test('due tasks: open ones due today or earlier, overdue first', () => {
  const list = dueTasks([task('later', '2026-11-30'), task('today', '2026-11-27'), task('old', '2026-11-01'), task('done', '2026-11-02', true), task('none', null), task('mid', '2026-11-20')], '2026-11-27');
  assert.deepEqual(list.map(x => [x.task.itemId, x.overdue]), [['old', true], ['mid', true], ['today', false]]);
  assert.equal(dueTasks(Array.from({ length: 20 }, (_, i) => task('t' + i, '2026-11-27')), '2026-11-27').length, 8);
});

test('start-on preference defaults to Home, including when storage throws', () => {
  assert.equal(readStartOn({ getItem: () => 'last' }, 'k'), 'last');
  assert.equal(readStartOn({ getItem: () => null }, 'k'), 'home');
  assert.equal(readStartOn({ getItem: () => { throw new Error('blocked'); } }, 'k'), 'home');
  assert.equal(readStartOn(undefined, 'k'), 'home');
});

test('every meeting status has a label', () => {
  for (const s of ['recording', 'audio_saved', 'queued', 'preparing_transcript', 'preparing_minutes', 'transcript_ready', 'ready', 'failed', 'audio_deleted']) assert.ok(MEETING_STATUS[s]);
});
