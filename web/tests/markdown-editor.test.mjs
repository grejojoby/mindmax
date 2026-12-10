import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { getSchema } from '@tiptap/core';
import { history, undo } from '@tiptap/pm/history';
import { Slice } from '@tiptap/pm/model';
import { EditorState, TextSelection } from '@tiptap/pm/state';
import { readMarkdown, hasMarkdown } from '../src/files/note-reader.ts';
import { PlainPaste, plainTextContent } from '../src/notes/plain-paste.ts';
import { buildExtensions } from '../src/notes/editor-extensions.ts';
import { MarkdownShortcuts, rememberListMarkers } from '../src/notes/markdown-shortcuts.ts';

const schema = getSchema(buildExtensions());
const paragraph = text => schema.node('paragraph', { id: '00000000-0000-4000-8000-000000000001' }, [schema.text(text)]);
function editor(content, instance = {}) {
  const [plugin] = MarkdownShortcuts.config.addProseMirrorPlugins.call({ editor: instance });
  const doc = schema.node('doc', null, [content]);
  const view = {
    state: EditorState.create({ doc, selection: TextSelection.atEnd(doc), plugins: [history(), plugin] }),
    editable: true,
    composing: false,
    dispatch(tr) { this.state = this.state.apply(tr); },
  };
  const enter = event => plugin.props.handleKeyDown(view, { key: 'Enter', ...event });
  const space = () => plugin.props.handleTextInput(view, view.state.selection.from, view.state.selection.to, ' ');
  return { view, plugin, enter, space, undo: () => undo(view.state, tr => view.dispatch(tr)) };
}

test('F6 code fences, callouts, tasks and pipe rows are separate undo steps', () => {
  for (const [literal, kind, attrs] of [
    ['```go', 'codeBlock', { language: 'go' }], ['```ts', 'codeBlock', { language: 'typescript' }],
    ['> [!note]', 'callout', { kind: 'note' }], ['> [!tip]', 'callout', { kind: 'tip' }],
    ['> [!warning]', 'callout', { kind: 'warning' }], ['> [!risk]', 'callout', { kind: 'risk' }],
    ['[ ]', 'taskList', {}], ['[X]', 'taskList', {}], ['| काम | मालिक |', 'table', {}],
  ]) {
    const e = editor(paragraph(literal));
    assert.equal(e.enter(), true, literal);
    assert.equal(e.view.state.doc.firstChild.type.name, kind, literal);
    for (const [key, value] of Object.entries(attrs)) assert.equal(e.view.state.doc.firstChild.attrs[key], value);
    if (kind === 'taskList') assert.equal(e.view.state.doc.firstChild.firstChild.attrs.checked, literal === '[X]');
    if (kind === 'table') {
      assert.equal(e.view.state.selection.$from.node(-1).type.name, 'tableCell');
      assert.equal(e.view.state.doc.firstChild.firstChild.firstChild.textContent, 'काम');
    }
    assert.equal(e.undo(), true);
    assert.equal(e.view.state.doc.firstChild.type.name, 'paragraph');
    assert.equal(e.view.state.doc.textContent, literal);
  }
});

test('Space and converted quote/list wrappers undo to the literal marker', () => {
  const quote = editor(schema.node('blockquote', null, [paragraph('[!tip]')]));
  assert.equal(quote.enter(), true);
  assert.equal(quote.undo(), true);
  assert.equal(quote.view.state.doc.firstChild.type.name, 'paragraph');
  assert.equal(quote.view.state.doc.textContent, '> [!tip]');
  const task = editor(paragraph('[x]'));
  assert.equal(task.space(), true);
  assert.equal(task.undo(), true);
  assert.equal(task.view.state.doc.textContent, '[x] ');
});

test('task undo preserves the original bullet and normalizes the browser’s trailing space', () => {
  const instance = {};
  const e = editor(paragraph('+ '), instance);
  const tr = e.view.state.tr;
  const [rule] = rememberListMarkers.call({
    editor: instance,
    parent: () => [{
      find: /^[-+*]\s$/,
      handler() {
        const item = schema.node('listItem', null, [schema.node('paragraph')]);
        tr.replaceWith(0, tr.doc.content.size, schema.node('bulletList', null, [item]));
      },
    }],
  });
  rule.handler({ state: { doc: e.view.state.doc, tr }, range: { from: 1, to: 3 }, match: ['+\u00a0'] });
  e.view.dispatch(tr.setSelection(TextSelection.atEnd(tr.doc)));
  e.view.dispatch(e.view.state.tr.insertText('[ ]'));
  assert.equal(e.enter(), true);
  assert.equal(e.view.state.doc.firstChild.type.name, 'taskList');
  assert.equal(e.undo(), true);
  assert.equal(e.view.state.doc.textContent, '+ [ ]');
});

test('Hindi marked input and its confirmation suppress rules and leave input in place', () => {
  const e = editor(paragraph('```go'));
  e.plugin.props.handleDOMEvents.compositionstart();
  assert.equal(e.enter(), false);
  assert.equal(e.space(), false);
  e.plugin.props.handleDOMEvents.compositionend();
  assert.equal(e.enter({ isComposing: true }), false);
  assert.equal(e.enter({ keyCode: 229 }), false);
  e.view.dispatch(e.view.state.tr.insertText(' नमस्ते'));
  assert.equal(e.enter(), false);
  assert.equal(e.view.state.doc.textContent, '```go नमस्ते');
  assert.equal(editor(paragraph('```not-a-known-language')).enter(), false);
  assert.equal(editor(paragraph('| prose |')).enter(), false);
});

test('F1 reader preserves the clipboard structures, accents, links and escaped pipes', () => {
  const blocks = readMarkdown([
    '#### अगली बैठक', '', '1. First', '   - Nested', '',
    '- [ ] हिन्दी [owner:: Asha] [due:: 2026-12-15]', '- [x] Done', '',
    '| A \\| B | **Owner** |', '| --- | --- |', '| x | y |', '',
    '```go', 'func main() {}', '```', '', 'See [notes](./Notes%20Today.md).',
  ].join('\n'));
  assert.deepEqual(blocks.map(b => b.type), ['heading','orderedList','taskList','table','codeBlock','paragraph']);
  assert.equal(blocks[0].content[0].text, 'अगली बैठक');
  assert.equal(blocks[1].content[0].content[1].type, 'bulletList');
  assert.deepEqual(blocks[2].content[0].attrs, { checked:false, due:'2026-12-15', owner:'Asha' });
  assert.equal(blocks[2].content[1].attrs.checked, true);
  assert.equal(blocks[3].content[0].content[0].content[0].content[0].text, 'A | B');
  assert.equal(blocks[4].content[0].text, 'func main() {}');
  assert.equal(blocks[5].content[1].marks[0].attrs.href, './Notes%20Today.md');
});

test('F1 Hindi, line-break table and callout fixtures map to the shared editor schema', () => {
  for (const name of ['hindi-hinglish', 'table-cell-breaks', 'callouts-decisions']) {
    const dir = new URL('../../internal/notefile/testdata/', import.meta.url);
    const markdown = readFileSync(new URL(name + '.md', dir), 'utf8');
    const expected = JSON.parse(readFileSync(new URL(name + '.json', dir), 'utf8')).doc.content;
    const normal = nodes => nodes.map(n => {
      const { id, ...attrs } = n.attrs ?? {};
      return { type:n.type, ...(Object.keys(attrs).length && { attrs }), ...(n.text && { text:n.text }),
        ...(n.marks?.length && { marks:n.marks }), ...(n.content?.length && { content:normal(n.content) }) };
    });
    assert.deepEqual(normal(readMarkdown(markdown)), normal(expected), name);
  }
});

test('literal paste preserves markers and clipboard metadata cannot create meeting objects', () => {
  const literal = '## नमस्ते\n\n- [x] **Done**';
  assert.deepEqual(plainTextContent(literal).map(p => p.content[0]?.text), ['## नमस्ते', undefined, '- [x] **Done**']);
  assert.equal(hasMarkdown(readMarkdown('ordinary line\nwith plain text')), false);
  const src = readMarkdown('<script>sample</script>\n\n```mindmax-meeting\nid: example\n```');
  assert.deepEqual(src.map(n => n.type), ['markdownSource','markdownSource']);
  assert.equal(hasMarkdown(readMarkdown('[unsafe](javascript:alert%281%29)')), false);
});

test('a Markdown heading pasted mid-paragraph keeps its block and undoes in one step', () => {
  const content = paragraph('leftright');
  const e = editor(content);
  e.view.dispatch(e.view.state.tr.setSelection(TextSelection.create(e.view.state.doc, 5)));
  const [pastePlugin] = PlainPaste.config.addProseMirrorPlugins.call({ storage: { pastedAt: 0, plainUntil: 0 } });
  pastePlugin.props.handleDOMEvents.paste();
  const slice = pastePlugin.props.clipboardTextParser('## अगली बैठक', e.view.state.selection.$from, false, e.view);
  assert.equal(pastePlugin.props.handlePaste(e.view, {}, Slice.maxOpen(slice.content)), true);
  const { doc } = e.view.state;
  assert.equal(doc.childCount, 3);
  assert.deepEqual([doc.child(0).textContent, doc.child(1).type.name, doc.child(1).textContent, doc.child(2).textContent],
    ['left', 'heading', 'अगली बैठक', 'right']);
  assert.equal(e.undo(), true);
  assert.equal(e.view.state.doc.textContent, 'leftright');
});
