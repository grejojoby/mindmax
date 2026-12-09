import assert from 'node:assert/strict';
import test from 'node:test';
import { serializeNote, exportFilename } from '../src/notes/export.ts';
import { writeNote } from '../src/files/note-writer.ts';

const text = (value, marks) => ({ type: 'text', text: value, ...(marks && { marks }) });
const paragraph = (...content) => ({ type: 'paragraph', content });
const item = (...content) => ({ type: 'listItem', content });
const doc = (...content) => ({ type: 'doc', content });
const note = content => ({ id: 'local-id', title: 'Draft *title*', revision: 4, updatedAt: '2026-11-16T00:00:00Z', schemaVersion: 1, content });

test('Markdown preserves nested list structure, ordered starts, and task completion', () => {
  assert.equal(writeNote({}, doc({ type: 'orderedList', attrs: { start: 9 }, content: [
    item(paragraph(text('First')), { type: 'bulletList', content: [item(paragraph(text('Nested')))] }),
    item(paragraph(text('Second')), paragraph(text('Continuation'))),
  ] }, { type: 'taskList', content: [
    { type: 'taskItem', attrs: { checked: true }, content: [paragraph(text('Done'))] },
    { type: 'taskItem', attrs: { checked: false }, content: [paragraph(text('Later'))] },
  ] })), '9. First\n   - Nested\n10. Second\n\n    Continuation\n\n- [x] Done\n- [ ] Later\n');
});

test('Markdown retains headings, quotes, hard breaks, rules and backtick-containing fences', () => {
  assert.equal(writeNote({}, doc(
    ...[1, 2, 3].map(level => ({ type: 'heading', attrs: { level }, content: [text('Heading')] })),
    { type: 'blockquote', content: [paragraph(text('First'), { type: 'hardBreak' }, text('Second')), paragraph(text('Next'))] },
    { type: 'horizontalRule' },
    { type: 'codeBlock', attrs: { language: 'js' }, content: [text('const value = "```";\n')] },
  )), '# Heading\n\n## Heading\n\n### Heading\n\n> First\\\n> Second\n>\n> Next\n\n---\n\n````js\nconst value = "```";\n\n````\n');
});

test('Markdown escapes literal syntax and preserves marks, code spans and link destinations', () => {
  assert.equal(writeNote({}, doc(paragraph(
    text('*literal* [x] <tag> 1. item'), text(' '),
    text('bold', [{ type: 'bold' }]), text(' '),
    text('italic', [{ type: 'italic' }]), text(' '),
    text('strike', [{ type: 'strike' }]), text(' '),
    text('a`b', [{ type: 'code' }]), text(' '),
    text('site', [{ type: 'link', attrs: { href: 'https://example.com/a(b) c>\\x' } }]),
  ))), '\\*literal\\* \\[x] \\<tag> 1. item **bold** *italic* ~~strike~~ ``a`b`` [site](https://example.com/a%28b%29%20c%3E\\x)\n');
});

test('all export formats include the current title and draft; JSON retains the complete note', () => {
  const draft = note(doc(paragraph(text('Unsaved draft'))));
  assert.deepEqual(JSON.parse(serializeNote(draft, 'json')), draft);
  assert.equal(serializeNote(draft, 'text'), 'Draft *title*\n\nUnsaved draft');
  assert.equal(serializeNote(draft, 'markdown'), '---\nmindmax-id: local-id\ntitle: Draft *title*\n---\n\nUnsaved draft\n');
});

test('filenames cannot contain path traversal, control characters, or empty basenames', () => {
  assert.equal(exportFilename('../folder\\private\u0000\nname', 'markdown'), '-folder-private--name.md');
  assert.equal(exportFilename(' . / \\ ', 'json'), 'untitled.json');
  assert.ok(exportFilename('x'.repeat(400), 'text').length <= 124);
});

test('adjacent text with overlapping marks remains a single valid emphasis run', () => {
  assert.equal(writeNote({}, doc(paragraph(
    text('one ', [{ type: 'bold' }]),
    text('two', [{ type: 'bold' }, { type: 'italic' }]),
    text(' three', [{ type: 'bold' }]),
    text(' &amp;'),
  ))), '**one *two* three** \\&amp;\n');
});

test('inline code pads edge backticks and significant surrounding spaces', () => {
  assert.equal(writeNote({}, doc(paragraph(text('`x`', [{ type: 'code' }]), text(' '), text(' x ', [{ type: 'code' }])))), '`` `x` `` `  x  `\n');
});

test('nested task-list children use the list indentation rather than the checkbox width', () => {
  assert.equal(writeNote({}, doc({ type: 'taskList', content: [{
    type: 'taskItem', attrs: { checked: true }, content: [paragraph(text('Parent')), {
      type: 'taskList', content: [{ type: 'taskItem', attrs: { checked: false }, content: [paragraph(text('Child'))] }],
    }],
  }] })), '- [x] Parent\n      - [ ] Child\n');
});

test('link destinations percent-encode Unicode whitespace using UTF-8', () => {
  assert.equal(writeNote({}, doc(paragraph(text('site', [{ type: 'link', attrs: { href: 'https://example.com/a\u2000b' } }])))), '[site](https://example.com/a\u2000b)\n');
});
