import { Extension } from '@tiptap/core';
import { Plugin } from '@tiptap/pm/state';
import type { JSONContent } from '@tiptap/core';

// ⇧⌘V / Ctrl+Shift+V pastes text without formatting (review, 30 November 2026). Where the browser turns the keys into
// a paste (Chrome, and the Mac app through its Paste as Plain Text menu item), ProseMirror already pastes plain text
// because Shift is held. Where nothing pastes (Safari has no such shortcut), the clipboard's text is read and
// inserted as plain text instead; the browser may ask for permission first.

/** Clipboard text as editor content: one line stays inline text; several lines become paragraphs. Never parsed as HTML. */
export function plainTextContent(text: string): JSONContent[] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n');
  if (lines.length === 1) return lines[0] ? [{ type: 'text', text: lines[0] }] : [];
  return lines.map(line => ({ type: 'paragraph', content: line ? [{ type: 'text', text: line }] : [] }));
}

export const PlainPaste = Extension.create({
  name: 'plainPaste',
  addStorage() { return { pastedAt: 0 }; },
  addProseMirrorPlugins() {
    const storage = this.storage as { pastedAt: number };
    return [new Plugin({ props: { handleDOMEvents: { paste: () => { storage.pastedAt = Date.now(); return false; } } } })];
  },
  addKeyboardShortcuts() {
    return {
      'Mod-Shift-v': () => {
        const asked = Date.now();
        const editor = this.editor, storage = this.storage as { pastedAt: number };
        // A native paste arrives within a few milliseconds; only without one does the fallback read the clipboard.
        setTimeout(() => {
          if (storage.pastedAt >= asked || !editor.isEditable || typeof navigator === 'undefined' || !navigator.clipboard?.readText) return;
          void navigator.clipboard.readText().then(text => {
            const content = plainTextContent(text);
            if (content.length) editor.chain().focus().insertContent(content).run();
          }, () => { /* permission refused: nothing is pasted */ });
        }, 120);
        return false; // let the browser's own paste (if any) happen
      },
    };
  },
});
