import test from 'node:test';
import assert from 'node:assert/strict';
import { parseAppearance, applyAppearance, toggledTheme, readFullWidth, toggleFullWidth, readAppearance } from '../src/appearance/appearance.ts';
import { readFileSync } from 'node:fs';

test('stored appearance is validated, with safe defaults', () => {
  assert.deepEqual(parseAppearance('{"theme":"dark","font":"serif","size":"small"}'), { theme: 'dark', font: 'serif', size: 'small' });
  assert.deepEqual(parseAppearance('{"theme":"neon","font":1}'), { theme: 'system', font: 'sans', size: 'default' });
  assert.deepEqual(parseAppearance('{bad'), { theme: 'system', font: 'sans', size: 'default' });
  assert.deepEqual(readAppearance({ getItem: () => { throw new Error('blocked'); } }), { theme: 'system', font: 'sans', size: 'default' });
});

test('appearance becomes data attributes; defaults leave none', () => {
  const root = { dataset: {} };
  applyAppearance({ theme: 'dark', font: 'mono', size: 'small' }, root);
  assert.deepEqual({ ...root.dataset }, { theme: 'dark', font: 'mono', size: 'small' });
  applyAppearance({ theme: 'system', font: 'sans', size: 'default' }, root);
  assert.deepEqual({ ...root.dataset }, {});
});

test('⇧⌘L flips what is showing, including the system theme', () => {
  const base = { theme: 'system', font: 'sans', size: 'default' };
  assert.equal(toggledTheme(base, true).theme, 'light');
  assert.equal(toggledTheme(base, false).theme, 'dark');
  assert.equal(toggledTheme({ ...base, theme: 'dark' }, false).theme, 'light');
});

test('full width is a per-note toggle', () => {
  const s = toggleFullWidth(new Set(), 'a');
  assert.ok(s.has('a'));
  assert.ok(!toggleFullWidth(s, 'a').has('a'));
  assert.deepEqual([...readFullWidth({ getItem: () => '["a",2]' })], ['a']);
});

// A16: labels on filled buttons must reach 4.5:1 in both themes.
const lum = hex => { const c = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(v => v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4); return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]; };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
test('filled buttons have at least 4.5:1 contrast in light and dark themes', () => {
  const css = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8');
  const tokens = [...css.matchAll(/--button: (#[0-9a-f]{6});[^}]*?--on-button: (#[0-9a-f]{6});/g)].map(m => [m[1], m[2]]);
  assert.ok(tokens.length >= 2, 'light and dark button tokens');
  for (const [bg, fg] of tokens) assert.ok(ratio(bg, fg) >= 4.5, `${fg} on ${bg}: ${ratio(bg, fg).toFixed(2)}`);
});

test('the danger colour is a real colour in both themes, not a reference to itself', () => {
  const css = readFileSync(new URL('../src/styles.css', import.meta.url), 'utf8');
  const values = [...css.matchAll(/--danger: ([^;]+);/g)].map(m => m[1]);
  assert.ok(values.length >= 3);
  for (const v of values) assert.match(v, /^#[0-9a-f]{6}$/);
});
