import { Extension, type JSONContent } from '@tiptap/core';
import { closeHistory } from '@tiptap/pm/history';
import { Fragment, Slice, type ResolvedPos, type Schema } from '@tiptap/pm/model';
import { Plugin, Selection } from '@tiptap/pm/state';
import type { EditorProps, EditorView } from '@tiptap/pm/view';
import { hasMarkdown, readMarkdown } from '../files/note-reader.ts';

/** Clipboard text as editor content. Never parsed as HTML. */
export function plainTextContent(text: string): JSONContent[] {
  const lines = text.replace(/\r\n?/g, '\n').replace(/\u0000/g, '\uFFFD').split('\n');
  if (lines.length === 1) return lines[0] ? [{ type: 'text', text: lines[0] }] : [];
  return lines.map(line => ({ type: 'paragraph', content: line ? [{ type: 'text', text: line }] : [] }));
}

function clipboardSlice(schema: Schema, content: JSONContent[]): Slice {
  if (!content.length) return Slice.empty;
  const fragment = Fragment.fromArray(content.map(node => schema.nodeFromJSON(node)));
  return new Slice(fragment, Number(content[0].type === 'paragraph'), Number(content.at(-1)?.type === 'paragraph'));
}

function paste(view: EditorView, slice: Slice, markdown = false) {
  if (slice.size === 0) return;
  const { $from, $to } = view.state.selection;
  const tr = closeHistory(view.state.tr).setMeta('preventAutolink', true);
  const first = slice.content.firstChild;
  if (markdown && first?.isBlock && first.type.name !== 'paragraph' &&
      $from.sameParent($to) && $from.parent.isTextblock) {
    // Fitting a closed block into inline text can otherwise open its first
    // node and turn a pasted heading into part of the existing paragraph.
    const before = tr.doc.resolve($from.before());
    const left = $from.parent.cut(0, $from.parentOffset);
    const right = $from.parent.cut($to.parentOffset);
    let blocks = left.content.size ? Fragment.from(left).append(slice.content) : slice.content;
    const end = before.pos + blocks.size;
    if (right.content.size) {
      const tail = left.content.size && 'id' in right.attrs
        ? right.type.create({ ...right.attrs, id: null }, right.content)
        : right;
      blocks = blocks.append(Fragment.from(tail));
    }
    if (before.parent.canReplace(before.index(), before.index() + 1, blocks)) {
      tr.replaceWith(before.pos, $from.after(), blocks);
      tr.setSelection(Selection.near(tr.doc.resolve(end), -1));
    }
  }
  if (!tr.docChanged) tr.replaceSelection(slice);
  if (tr.docChanged) {
    view.dispatch(tr.scrollIntoView());
    view.dispatch(closeHistory(view.state.tr));
  }
}

export const PlainPaste = Extension.create({
  name: 'plainPaste',
  priority: 110,
  addStorage() { return { pastedAt: 0, plainUntil: 0 }; },
  addProseMirrorPlugins() {
    const storage = this.storage;
    let literal = false, converted = false;
    function parseClipboard(text: string, context: ResolvedPos, plain: boolean, view: EditorView): Slice | null {
      if (plain || literal) {
        literal = converted = true;
        return clipboardSlice(view.state.schema, plainTextContent(text));
      }
      // The editor's saved document is limited to 200,000 text characters.
      if (view.composing || text.length > 200_000) return null;
      const blocks = readMarkdown(text);
      if (!hasMarkdown(blocks)) return null;
      // A cell accepts paragraphs only. Keep its text if pasting structural Markdown.
      for (let depth = context.depth; depth > 0; depth--) {
        if (['tableCell', 'tableHeader'].includes(context.node(depth).type.name) &&
            blocks.some(block => block.type !== 'paragraph')) return null;
      }
      converted = true;
      return clipboardSlice(view.state.schema, blocks);
    }
    return [new Plugin({ props: {
      handleDOMEvents: {
        // The native Edit menu marks the paste before invoking WKWebView's
        // pasteAsPlainText action. The menu can consume the keydown itself.
        'mindmax-plain-paste': () => { storage.plainUntil = Date.now() + 1000; return false; },
        paste: () => {
          storage.pastedAt = Date.now();
          literal = storage.pastedAt <= storage.plainUntil;
          storage.plainUntil = 0;
          converted = false;
          return false;
        },
      },
      // ProseMirror falls back to its default parser when this hook returns null.
      clipboardTextParser: parseClipboard as EditorProps['clipboardTextParser'],
      handlePaste(view, event, slice) {
        if (!view.editable || view.composing || (!literal && !converted)) return false;
        const text = event.clipboardData?.getData('text/plain');
        const actual = literal
          ? clipboardSlice(view.state.schema, plainTextContent(text || slice.content.textBetween(0, slice.content.size, '\n')))
          : slice;
        paste(view, actual, !literal);
        literal = converted = false;
        return true;
      },
    } })];
  },
  addKeyboardShortcuts() {
    return {
      'Mod-Shift-v': () => {
        const asked = Date.now(), editor = this.editor, storage = this.storage;
        storage.plainUntil = asked + 1000;
        // Safari may not deliver a paste for this key combination. Keep the
        // permission-based fallback, with the same literal insertion path.
        setTimeout(() => {
          if (storage.pastedAt >= asked || editor.isDestroyed || !editor.isEditable ||
              editor.view.composing || typeof navigator === 'undefined' || !navigator.clipboard?.readText) return;
          const state = editor.state;
          void navigator.clipboard.readText().then(text => {
            if (!editor.isDestroyed && editor.isEditable && editor.state === state && !editor.view.composing &&
                storage.pastedAt < asked) paste(editor.view, clipboardSlice(state.schema, plainTextContent(text)));
          }, () => { /* clipboard permission denied */ });
        }, 120);
        return false;
      },
    };
  },
});
