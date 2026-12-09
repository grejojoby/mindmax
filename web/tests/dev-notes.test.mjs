import test from 'node:test';
import assert from 'node:assert/strict';
import { Editor } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import UniqueID from '@tiptap/extension-unique-id';
import { blocks, buildExtensions } from '../src/notes/editor-extensions.ts';
import { savedContent } from '../src/notes/schema-version.ts';
import { writeNote } from '../src/files/note-writer.ts';
import { CODE_LANGUAGES, HIGHLIGHT_LIMIT, codeLowlight, languageEntry } from '../src/notes/code-languages.ts';
import { devLink, devLinkRuns } from '../src/notes/dev-links.ts';
import { dueChip, dueEdit, ownerEdit } from '../src/notes/task-chips.ts';

const id = n => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const code = (n, language, text) => ({ type: 'codeBlock', attrs: { id: id(n), ...(language ? { language } : {}) }, content: [{ type: 'text', text }] });
const doc = { type: 'doc', content: [code(1, 'go', 'package main\nfunc main() {}'), code(2, null, 'plain'), code(3, 'rust', 'fn main() {}'), code(4, 'sh', 'echo hi')] };

test('D1: the stored code block JSON is identical with the highlighting block', () => {
  const run = extensions => { const e = new Editor({ extensions, content: doc }); const j = JSON.parse(JSON.stringify(savedContent(e.getJSON()))); e.destroy(); return j; };
  const now = run(buildExtensions(() => crypto.randomUUID()));
  // The previous editor: StarterKit's own code block, with block IDs as before.
  const before = run([StarterKit.configure({ heading: { levels: [1, 2, 3] }, underline: false }), UniqueID.configure({ types: blocks, generateID: () => crypto.randomUUID() })]);
  assert.deepEqual(now, before);
  assert.deepEqual(now.content.map(b => b.attrs.language ?? null), ['go', null, 'rust', 'sh']);
  assert.equal(writeNote({}, now).includes('```rust\nfn main() {}\n```'), true);
});

test('D1: only curated grammars colour; unknown, plain and oversized blocks stay plain', () => {
  assert.equal(CODE_LANGUAGES.length, 11);
  assert.equal(languageEntry('golang').value, 'go');
  assert.equal(languageEntry('TSX').value, 'typescript');
  assert.equal(languageEntry('rust'), null);
  assert.equal(languageEntry(''), null);
  assert.ok(codeLowlight.highlight('go', 'func main() {}').children.length > 0);
  assert.equal(codeLowlight.highlight('rust', 'fn main() {}').children.length, 0);
  assert.equal(codeLowlight.highlight('go', 'x'.repeat(HIGHLIGHT_LIMIT + 1)).children.length, 0);
  assert.equal(codeLowlight.highlightAuto('func main() {}').children.length, 0);
});

const ok = (url, text, kind) => { const r = devLink(url); assert.ok(r, url); assert.equal(r.text, text, url); assert.equal(r.kind, kind, url); };
test('D12: recognised addresses', () => {
  ok('https://git.example.test/platform/payments/-/merge_requests/482', 'payments!482', 'mr');
  ok('https://git.example.test/platform/payments/-/merge_requests/482/diffs', 'payments!482', 'mr');
  ok('https://git.example.test/platform/payments/-/merge_requests/482/commits#note_9?x=1', 'payments!482', 'mr');
  ok('https://gitlab.com/a/b/c/repo/-/issues/45', 'repo#45', 'issue');
  ok('https://gitlab.com/g/repo/-/commit/9f2c1ab7d3', '9f2c1ab', 'commit');
  ok('https://gitlab.com/g/repo/-/commits/9F2C1AB', '9F2C1AB', 'commit');
  ok('https://github.com/acme/web/pull/12', 'web#12', 'mr');
  ok('https://github.com/acme/web/pull/12/files', 'web#12', 'mr');
  ok('https://github.com/acme/web/pull/12/commits', 'web#12', 'mr');
  ok('https://github.com/acme/web/issues/45', 'web#45', 'issue');
  ok('https://github.com/acme/web/commit/' + 'a'.repeat(40), 'aaaaaaa', 'commit');
  ok('http://github.com/acme/web/issues/1#issuecomment-5', 'web#1', 'issue');
  ok('https://app.clickup.com/t/86abc12', 'CU-86abc12', 'task');
  ok('https://app.clickup.com/9001/t/86abc12', 'CU-86abc12', 'task');
  ok('https://app.clickup.com/t/9001/ENG-142', 'ENG-142', 'task');
  assert.equal(devLink('https://github.com/acme/web/pull/12').label, 'Pull request 12 in web');
  assert.equal(devLink('https://git.example.test/p/payments/-/merge_requests/482').label, 'Merge request 482 in payments');
});
test('D12: rejected addresses stay ordinary links', () => {
  for (const u of [
    'https://example.test/some/page', 'https://github.com/acme/web/pull/', 'https://github.com/acme/web/pull/12abc', 'https://github.com/acme/web/pull/0',
    'https://github.com/acme/web/pull/12/other', 'https://github.com/acme/web/issues/45/files', 'https://github.com/acme/web/commit/abc12', 'https://github.com/acme/web/commit/' + 'a'.repeat(41),
    'https://github.com/acme/web/commit/ghijklm', 'https://github.com/acme/web/tree/main', 'https://github.com/acme/web/blob/main/a.go', 'https://github.com/acme/web/actions/runs/1',
    'https://ghe.example.test/acme/web/pull/12', 'https://www.github.com/acme/web/pull/12', 'https://github.com:8443/acme/web/pull/12', 'https://user@github.com/acme/web/pull/12',
    'https://git.example.test/g/repo/-/merge_requests/', 'https://git.example.test/g/repo/-/merge_requests/12abc', 'https://git.example.test/g/repo/-/merge_requests/12/other',
    'https://git.example.test/g/repo/-/pipelines/12', 'https://git.example.test/g/repo/-/tree/main', 'https://git.example.test/g/repo/-/wikis/home', 'https://git.example.test/g/repo/-/commit/abc12',
    'https://git.example.test/-/merge_requests/12', 'https://git.example.test/repo/-/issues/12', 'https://git.example.test/g/repo/-/issues/12/x',
    'https://app.clickup.com/', 'https://app.clickup.com/t/', 'https://app.clickup.com/t/a', 'https://app.clickup.com/9001/t/', 'https://app.clickup.com/t/9001/ENG', 'https://clickup.com/t/86abc12',
    'ftp://github.com/acme/web/pull/12', 'javascript:alert(1)', 'mailto:a@b.test', '/acme/web/pull/12', '', 'not a url',
  ]) assert.equal(devLink(u), null, u);
});

test('D12: a chip only where the link text equals the address', async () => {
  const href = 'https://github.com/acme/web/pull/12';
  const para = (...c) => ({ type: 'paragraph', attrs: { id: id(9) }, content: c });
  const link = (text, h = href) => ({ type: 'text', text, marks: [{ type: 'link', attrs: { href: h } }] });
  const e = new Editor({ extensions: buildExtensions(() => crypto.randomUUID()), content: { type: 'doc', content: [para(link(href), { type: 'text', text: ' and ' }, link('see the fix'), { type: 'text', text: ' ' }, link('https://example.test/x', 'https://example.test/x')), para(link('https://github.com/acme/web/'))] } });
  const runs = devLinkRuns(e.state.doc);
  assert.equal(runs.length, 1);
  assert.equal(runs[0].chip.text, 'web#12');
  // Decoration only: the stored JSON still has the link and its text.
  assert.equal(JSON.stringify(savedContent(e.getJSON())).includes('"text":"https://github.com/acme/web/pull/12"'), true);
  e.destroy();
});

test('D2: owner and due edits use the Tasks view rules', () => {
  assert.deepEqual(ownerEdit('  Priya ', null), { change: true, value: 'Priya', announce: 'Owner set to Priya' });
  assert.deepEqual(ownerEdit('नेहा', 'Priya'), { change: true, value: 'नेहा', announce: 'Owner set to नेहा' });
  assert.deepEqual(ownerEdit('', 'Priya'), { change: true, value: null, announce: 'Owner removed' });
  assert.deepEqual(ownerEdit('', null), { change: false });
  assert.deepEqual(ownerEdit('Priya', 'Priya'), { change: false });
  assert.deepEqual(ownerEdit('   ', 'Priya'), { error: 'That owner is not valid.' });
  assert.deepEqual(ownerEdit('A\u0007B', null), { error: 'That owner is not valid.' });
  assert.deepEqual(ownerEdit('a'.repeat(101), null), { error: 'That owner is not valid.' });
  assert.equal(ownerEdit('é'.repeat(100), null).change, true);
  assert.deepEqual(dueEdit('2026-12-12', null, '2026-12-07'), { change: true, value: '2026-12-12', announce: 'Due 12 Dec' });
  assert.deepEqual(dueEdit('', '2026-12-12', '2026-12-07'), { change: true, value: null, announce: 'Due date removed' });
  assert.deepEqual(dueEdit('2026-02-30', null, '2026-12-07'), { error: 'That date is not valid.' });
  assert.deepEqual(dueChip('2026-12-02', false, '2026-12-07'), { text: 'Overdue · 2 Dec', overdue: true });
  assert.deepEqual(dueChip('2026-12-02', true, '2026-12-07'), { text: '2 Dec', overdue: false });
  assert.deepEqual(dueChip('2026-12-08', false, '2026-12-07'), { text: 'Tomorrow', overdue: false });
  assert.equal(dueChip(null, false, '2026-12-07'), null);
});

test('D2: setting owner and due on a task through the editor keeps the saved shape', () => {
  const task = { type: 'taskList', attrs: { id: id(5) }, content: [{ type: 'taskItem', attrs: { id: id(6), checked: false }, content: [{ type: 'paragraph', attrs: { id: id(7) }, content: [{ type: 'text', text: 'Ship' }] }] }] };
  const e = new Editor({ extensions: buildExtensions(() => crypto.randomUUID()), content: { type: 'doc', content: [task] } });
  e.view.dispatch(e.state.tr.setNodeMarkup(1, undefined, { ...e.state.doc.nodeAt(1).attrs, owner: 'Priya', due: '2026-12-12' }));
  const item = savedContent(e.getJSON()).content[0].content[0];
  assert.equal(item.attrs.owner, 'Priya');
  assert.equal(item.attrs.due, '2026-12-12');
  e.view.dispatch(e.state.tr.setNodeMarkup(1, undefined, { ...e.state.doc.nodeAt(1).attrs, owner: null, due: null }));
  assert.deepEqual(Object.keys(savedContent(e.getJSON()).content[0].content[0].attrs).sort(), ['checked', 'id']);
  e.destroy();
});
