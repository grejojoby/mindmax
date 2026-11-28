import test from 'node:test';
import assert from 'node:assert/strict';
import { matchShortcut, formatCombo, formatKeys, pushHistory, stepHistory, SHORTCUTS } from '../src/keys/keymap.ts';

const ev = (key, o = {}) => ({ key, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...o });

test('⌘ on a Mac and Ctrl elsewhere', () => {
  assert.equal(matchShortcut(ev('k', { metaKey: true }), true), 'palette');
  assert.equal(matchShortcut(ev('k', { ctrlKey: true }), true), null);
  assert.equal(matchShortcut(ev('k', { ctrlKey: true }), false), 'palette');
  assert.equal(matchShortcut(ev('J', { metaKey: true, shiftKey: true }), true), 'today');
  assert.equal(matchShortcut(ev('\\', { metaKey: true }), true), 'sidebar');
  assert.equal(matchShortcut(ev('[', { metaKey: true }), true), 'back');
  assert.equal(matchShortcut(ev('?', { metaKey: true, shiftKey: true }), true), 'shortcuts');
  assert.equal(matchShortcut(ev('k'), true), null);
});

test('⌥⌘N matches by key position even though ⌥ changes the character', () => {
  assert.equal(matchShortcut(ev('˜', { metaKey: true, altKey: true, code: 'KeyN' }), true), 'new-note');
  assert.equal(matchShortcut(ev('n', { metaKey: true }), true), 'new-note');
});

test('nothing fires during IME composition', () => {
  assert.equal(matchShortcut(ev('k', { metaKey: true, isComposing: true }), true), null);
  assert.equal(matchShortcut(ev('Process', { metaKey: true, keyCode: 229 }), true), null);
});

test("browser keys the user needs stay the browser's", () => {
  for (const key of ['t', 'w', 'l', 'r', 'q']) assert.equal(matchShortcut(ev(key, { metaKey: true }), true), null, key);
  const all = SHORTCUTS.flatMap(s => s.combos.filter(c => !c.shift && !c.alt).map(c => c.key));
  for (const key of ['t', 'w', 'l']) assert.ok(!all.includes(key));
});

test('labels read naturally on each platform', () => {
  assert.equal(formatCombo({ key: 'j', mod: true, shift: true }, true), '⇧⌘J');
  assert.equal(formatCombo({ key: 'j', mod: true, shift: true }, false), 'Ctrl+Shift+J');
  assert.equal(formatCombo({ key: 'n', mod: true, alt: true }, true), '⌥⌘N');
  assert.equal(formatKeys('mod+shift+z', false), 'Ctrl+Shift+Z');
  assert.equal(formatKeys('/', true), '/');
});

test('note history moves back and forward and drops the forward branch on a new note', () => {
  let h = { stack: [], index: -1 };
  for (const id of ['a', 'b', 'c']) h = pushHistory(h, id);
  assert.equal(pushHistory(h, 'c'), h, 'reopening the current note is not a step');
  const back = stepHistory(h, -1);
  assert.equal(back.id, 'b');
  h = pushHistory(back.history, 'd');
  assert.deepEqual(h.stack, ['a', 'b', 'd']);
  assert.equal(stepHistory(h, 1), null);
  assert.equal(stepHistory({ stack: ['a'], index: 0 }, -1), null);
});

test('the Mac menus name exactly the commands the page runs', async () => {
  const { NATIVE_COMMANDS } = await import('../src/keys/keymap.ts');
  const { readFileSync } = await import('node:fs');
  const swift = readFileSync(new URL('../../apps/macos/Sources/MindmaxCore/MenuCommand.swift', import.meta.url), 'utf8');
  const body = swift.slice(swift.indexOf('enum MenuCommand'), swift.indexOf('public var script'));
  const ids = [...body.matchAll(/case ([^\n]+)/g)].flatMap(m => m[1].split(',').map(part => {
    const explicit = /"([^"]+)"/.exec(part);
    return explicit ? explicit[1] : part.trim();
  }));
  assert.deepEqual([...ids].sort(), [...NATIVE_COMMANDS].sort());
});
