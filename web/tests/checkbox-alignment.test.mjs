import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// The global `input { min-height: 44px }` rule outranks a checkbox's own `height`,
// which pushed checkboxes below the line of text they label. Browser measurement
// (27 Nov 2026): task checkboxes sat 6px low, Share/AI settings checkboxes 13px low.
const css = name => readFileSync(new URL(`../src/${name}`, import.meta.url), 'utf8');
const rule = (source, selector) => {
  const start = source.indexOf(`${selector} {`);
  assert.notEqual(start, -1, `missing rule ${selector}`);
  return source.slice(start, source.indexOf('}', start));
};

test('global inputs keep the 44px touch height that checkboxes must opt out of', () => {
  assert.match(rule(css('styles.css'), '\ninput'), /min-height: 44px/);
});

test('settings and share checkboxes are their own size, not 44px tall', () => {
  const input = rule(css('meetings/meetings.css'), '.mt .mt-check input');
  assert.match(input, /min-height: 0/);
  assert.match(input, /height: 24px/);
});

test('task checkboxes align to the first line of text and keep a 44px target', () => {
  const styles = css('styles.css');
  const label = rule(styles, '.notes-page .tiptap ul[data-type=taskList] label');
  assert.match(label, /min-height: 44px/);
  assert.match(label, /place-items: start center/);
  // 2px paragraph margin + 2px padding + half the 24px line − half the 18px box = 7px.
  assert.match(label, /padding-top: 7px/);
  assert.match(rule(styles, '.notes-page .tiptap ul[data-type=taskList] input[type=checkbox]'), /min-height: 0/);
});
