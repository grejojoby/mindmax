import test from 'node:test';
import assert from 'node:assert/strict';
import { paletteGroups, flatRows, moveActive, matchesCommand, rankNotes, titleSegments, paletteShortcut } from '../src/palette/palette.ts';
import { relativeTime } from '../src/notes/time.ts';

const cmd = (id, label, extra = {}) => ({ id, label, run: () => {}, ...extra });
const note = (id, title, extra = {}) => ({ id, title, ...extra });
const commands = [cmd('new-note', 'New note', { keywords: 'create page' }), cmd('go-tasks', 'Go to Tasks', { keywords: 'todo' }), cmd('off', 'Open Trash', { disabled: true })];

test('before typing: up to six recent notes, then suggested commands that are enabled', () => {
  const recents = Array.from({ length: 8 }, (_, i) => note('n' + i, 'Note ' + i));
  const groups = paletteGroups('', recents, [], commands, [commands[0], commands[2]], { canCreate: true, seeAll: true });
  assert.deepEqual(groups.map(g => g.label), ['Recent', 'Suggested']);
  assert.equal(groups[0].rows.length, 6);
  assert.deepEqual(groups[1].rows.map(r => r.command.id), ['new-note']);
});

test('typing: notes, the create row, matching commands and see-all, in that order', () => {
  const groups = paletteGroups('task', [], [note('a', 'Launch plan'), note('b', 'Tasks for Monday')], commands, [], { canCreate: true, seeAll: true });
  assert.deepEqual(groups.map(g => g.label), ['Notes', 'Commands', 'Search']);
  const rows = flatRows(groups);
  assert.deepEqual(rows.map(r => r.kind), ['note', 'note', 'create', 'command', 'all']);
  assert.equal(rows[0].note.id, 'b', 'title matches come first');
  assert.equal(rows[2].title, 'task');
  assert.equal(rows[3].command.id, 'go-tasks');
});

test('no create row when editing is blocked, no see-all offline, disabled commands hidden', () => {
  const rows = flatRows(paletteGroups('trash', [], [], commands, [], { canCreate: false, seeAll: false }));
  assert.deepEqual(rows, []);
});

test('commands match by word prefixes of label or keywords', () => {
  assert.ok(matchesCommand(commands[0], 'new'));
  assert.ok(matchesCommand(commands[0], 'cre pa'));
  assert.ok(!matchesCommand(commands[0], 'ote'));
  assert.ok(matchesCommand(commands[1], 'go to'));
  assert.ok(!matchesCommand(commands[1], ''));
});

test('rankNotes keeps server order among equals', () => {
  assert.deepEqual(rankNotes([note('1', 'x'), note('2', 'alpha'), note('3', 'y')], 'alp').map(n => n.id), ['2', '1', '3']);
});

test('active row wraps at both ends', () => {
  assert.equal(moveActive(0, -1, 3), 2);
  assert.equal(moveActive(2, 1, 3), 0);
  assert.equal(moveActive(-1, 1, 3), 0);
  assert.equal(moveActive(0, 1, 0), -1);
});

test('title segments mark every typed word, case-insensitively', () => {
  assert.deepEqual(titleSegments('Launch Plan', 'laun pl'), [{ text: 'Laun', hit: true }, { text: 'ch ', hit: false }, { text: 'Pl', hit: true }, { text: 'an', hit: false }]);
  assert.deepEqual(titleSegments('Plain', ''), [{ text: 'Plain', hit: false }]);
});

test('⌘K / Ctrl+K opens the palette, except with editor text selected or during composition', () => {
  const k = { key: 'k', metaKey: true, ctrlKey: false, altKey: false, shiftKey: false };
  assert.ok(paletteShortcut(k, false));
  assert.ok(paletteShortcut({ ...k, metaKey: false, ctrlKey: true }, false));
  assert.ok(!paletteShortcut(k, true));
  assert.ok(!paletteShortcut({ ...k, isComposing: true }, false));
  assert.ok(!paletteShortcut({ ...k, shiftKey: true }, false));
  assert.ok(!paletteShortcut({ ...k, metaKey: false }, false));
});

test('relative times read like people talk', () => {
  const now = Date.parse('2026-11-27T12:00:00Z');
  assert.equal(relativeTime('2026-11-27T11:59:30Z', now), 'just now');
  assert.equal(relativeTime('2026-11-27T11:55:00Z', now), '5 min ago');
  assert.equal(relativeTime('2026-11-27T10:00:00Z', now), '2 h ago');
  assert.equal(relativeTime('2026-11-26T10:00:00Z', now), 'Yesterday');
  assert.equal(relativeTime('2026-11-24T12:00:00Z', now), '3 days ago');
  assert.equal(relativeTime('nonsense', now), '');
});
