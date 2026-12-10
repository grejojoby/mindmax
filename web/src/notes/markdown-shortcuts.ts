import { Extension, InputRule, type Editor, type JSONContent } from '@tiptap/core';
import { closeHistory } from '@tiptap/pm/history';
import { Fragment, type Node as DocumentNode } from '@tiptap/pm/model';
import { Plugin, Selection, TextSelection, type EditorState } from '@tiptap/pm/state';
import type { EditorView } from '@tiptap/pm/view';
import { readMarkdownInline } from '../files/note-reader.ts';
import { languageEntry } from './code-languages.ts';

const listMarkers = new WeakMap<Editor, { text: string; from: number }>();

/** Keep the exact marker when StarterKit wraps a new list item. */
export function rememberListMarkers(this: { editor: Editor; parent?: () => InputRule[] }): InputRule[] {
  return (this.parent?.() ?? []).map(rule => new InputRule({
    find: rule.find,
    undoable: rule.undoable,
    handler: context => {
      const { state, range, match } = context;
      const at = state.doc.resolve(range.from);
      const from = at.depth ? at.before() : null;
      const result = rule.handler(context);
      if (from !== null && result !== null && state.tr.docChanged) {
        // Chromium can expose the typed trailing Space as a non-breaking
        // space in the input rule. Undo should restore the keyboard spelling.
        listMarkers.set(this.editor, { text: match[0].replace(/\s$/u, ' '), from });
      }
      return result;
    },
  }));
}

type Trigger = 'space' | 'enter';
type Shortcut = { node: JSONContent; afterHeader?: boolean };

function pipeCells(text: string): string[] {
  const row = text.trim();
  if (!row.startsWith('|') || !row.endsWith('|')) return [];
  const cells: string[] = [];
  let cell = '', escaped = false;
  for (const ch of row.slice(1)) {
    if (ch === '|' && !escaped) { cells.push(cell.trim()); cell = ''; }
    else cell += ch;
    escaped = ch === '\\' && !escaped;
  }
  return cell === '' && !escaped ? cells : [];
}

export function markdownShortcut(text: string, trigger: Trigger, insideQuote = false): Shortcut | null {
  const fence = /^(?:`{3,}|~{3,})([a-z]+)?$/i.exec(text);
  if (fence && !insideQuote) {
    const language = languageEntry(fence[1]);
    if (!fence[1] || language) return { node: { type: 'codeBlock', attrs: { language: language?.value ?? null } } };
  }
  const callout = (insideQuote ? /^\[!(note|tip|warning|risk|important|caution)\]$/i : /^>\s?\[!(note|tip|warning|risk|important|caution)\]$/i).exec(text);
  if (callout) {
    const kind = callout[1].toLowerCase();
    return { node: { type: 'callout', attrs: { kind: kind === 'caution' ? 'risk' : kind === 'important' ? 'warning' : kind }, content: [{ type: 'paragraph' }] } };
  }
  const task = /^\[([ xX])\]$/.exec(text);
  if (task) return { node: { type: 'taskList', content: [{ type: 'taskItem', attrs: { checked: task[1] !== ' ' }, content: [{ type: 'paragraph' }] }] } };
  if (trigger !== 'enter' || insideQuote) return null;
  const cells = pipeCells(text);
  if (cells.length < 2 || cells.length > 8) return null;
  const row = (header: boolean): JSONContent => ({
    type: 'tableRow',
    content: cells.map(cell => ({
      type: header ? 'tableHeader' : 'tableCell',
      content: [{ type: 'paragraph', content: header ? readMarkdownInline(cell) : [] }],
    })),
  });
  return { node: { type: 'table', content: [row(true), row(false)] }, afterHeader: true };
}

type Replacement = { from: number; to: number; nodes: DocumentNode[]; offset: number; literal?: DocumentNode };

function replacement(state: EditorState, shortcut: Shortcut, text: string, quote: boolean, listPrefix?: string): Replacement | null {
  const { $from } = state.selection;
  const node = state.schema.nodeFromJSON(shortcut.node);
  const parent = $from.node(-1);
  const paragraph = $from.parent;
  let depth = $from.depth;
  let nodes = [node], offset = 0;
  let literal: DocumentNode | undefined;
  if (quote && node.type.name === 'callout') {
    if (parent.childCount !== 1 || !['doc', 'toggle'].includes($from.node(-2).type.name)) return null;
    depth--;
    literal = paragraph.type.create(paragraph.attrs, state.schema.text('> ' + text));
  } else if (node.type.name === 'callout' && !['doc', 'toggle'].includes(parent.type.name)) {
    return null;
  }

  if (node.type.name === 'taskList' && ['listItem', 'taskItem'].includes(parent.type.name)) {
    if ($from.index(-1) !== 0) return null;
    const list = $from.node(-2);
    const item = node.firstChild!;
    const body = parent.content.replaceChild(0, paragraph.type.create(paragraph.attrs));
    if (!item.type.validContent(body)) return null;
    if (parent.type === item.type) {
      nodes = [item.type.create({ ...parent.attrs, checked: item.attrs.checked }, body)];
      depth--;
    } else {
      const index = $from.index(-2), before: DocumentNode[] = [], after: DocumentNode[] = [];
      list.forEach((child, _, i) => { if (i < index) before.push(child); else if (i > index) after.push(child); });
      const task = node.type.create(null, item.type.create(item.attrs, body));
      nodes = [];
      if (before.length) {
        const initial = list.type.create(list.attrs, before);
        nodes.push(initial);
        offset = initial.nodeSize;
      }
      nodes.push(task);
      if (after.length) {
        const attrs: Record<string, unknown> = { ...list.attrs, id: before.length ? null : list.attrs.id };
        if (list.type.name === 'orderedList') attrs.start = (list.attrs.start ?? 1) + index + 1;
        nodes.push(list.type.create(attrs, after));
      }
      depth -= 2;
      if (!before.length && !after.length && parent.childCount === 1) {
        const marker = listPrefix ?? (list.type.name === 'orderedList' ? `${list.attrs.start ?? 1}. ` : '- ');
        literal = paragraph.type.create(paragraph.attrs, state.schema.text(marker + text));
      }
    }
  }

  const from = $from.before(depth);
  const $start = state.doc.resolve(from);
  const index = $start.index();
  if (!$start.parent.canReplace(index, index + 1, Fragment.fromArray(nodes)) ||
      (literal && !$start.parent.canReplaceWith(index, index + 1, literal.type))) return null;
  return { from, to: $from.after(depth), nodes, offset, literal };
}

function applyShortcut(view: EditorView, trigger: Trigger, listPrefix?: string): boolean {
  if (!view.editable || view.composing) return false;
  const { state } = view;
  const { $from, empty } = state.selection;
  const paragraph = $from.parent;
  if (!empty || paragraph.type.name !== 'paragraph' || $from.parentOffset !== paragraph.content.size ||
      paragraph.childCount !== 1 || !paragraph.firstChild?.isText || paragraph.firstChild.marks.length) return false;
  const text = paragraph.textContent;
  const quote = $from.node(-1).type.name === 'blockquote';
  const shortcut = markdownShortcut(text, trigger, quote);
  if (!shortcut) return false;
  const typed = text + (trigger === 'space' ? ' ' : '');
  const planned = replacement(state, shortcut, typed, quote, listPrefix);
  if (!planned) return false;
  const { from, nodes, offset, literal } = planned;
  let to = planned.to;
  if (literal) {
    const tr = state.tr.replaceWith(from, to, literal);
    to = from + literal.nodeSize;
    tr.setSelection(TextSelection.create(tr.doc, to - 1)).setMeta('addToHistory', false);
    view.dispatch(tr);
  } else if (trigger === 'space') {
    view.dispatch(state.tr.insertText(' '));
    to++;
  }
  const tr = closeHistory(view.state.tr.replaceWith(from, to, nodes));
  const inside = from + offset + (shortcut.afterHeader ? 1 + nodes[0].firstChild!.nodeSize : 0);
  const selection = Selection.findFrom(tr.doc.resolve(inside), 1, true);
  if (selection) tr.setSelection(selection);
  view.dispatch(tr.scrollIntoView());
  view.dispatch(closeHistory(view.state.tr));
  return true;
}

export const MarkdownShortcuts = Extension.create({
  name: 'markdownShortcuts',
  priority: 110,
  addProseMirrorPlugins() {
    const editor = this.editor;
    let composing = false;
    function currentListPrefix(view: EditorView) {
      const { $from } = view.state.selection;
      const listMarker = listMarkers.get(editor);
      if (!listMarker || $from.depth < 3 || $from.node(-1).type.name !== 'listItem' ||
          $from.before(-2) !== listMarker.from) return undefined;
      return listMarker.text;
    }
    return [new Plugin({
      props: {
        handleDOMEvents: {
          compositionstart: () => { composing = true; return false; },
          compositionend: () => { composing = false; return false; },
        },
        handleTextInput(view, from, to, text) {
          return !composing && text === ' ' && from === to && from === view.state.selection.from &&
            applyShortcut(view, 'space', currentListPrefix(view));
        },
        handleKeyDown(view, event) {
          return !composing && !event.isComposing && event.keyCode !== 229 && event.key === 'Enter' &&
            !event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey && applyShortcut(view, 'enter', currentListPrefix(view));
        },
      },
    })];
  },
});
