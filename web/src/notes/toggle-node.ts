import { Node, mergeAttributes } from '@tiptap/core';

// A toggle (note schema version 4): its first paragraph is the always-visible title, and the blocks after it fold
// away. Meeting minutes keep the raw transcript in one. Whether a toggle is open is per view and never saved, so
// opening one does not edit the note. It opens by itself when the cursor moves into its folded part.
export const ToggleNode = Node.create({
  name: 'toggle',
  group: 'block',
  content: 'paragraph block*',
  defining: true,
  parseHTML() { return [{ tag: 'div[data-toggle]' }]; },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-toggle': '' }), 0];
  },
  addCommands() {
    return {
      insertToggle: () => ({ chain }) => chain().insertContent({ type: 'toggle', content: [{ type: 'paragraph' }, { type: 'paragraph' }] }).run(),
    };
  },
  addNodeView() {
    return ({ editor, getPos, node: initial }) => {
      let node = initial;
      const dom = document.createElement('div');
      dom.className = 'note-toggle';
      dom.setAttribute('data-toggle', '');
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'note-toggle-button';
      button.contentEditable = 'false';
      const content = document.createElement('div');
      content.className = 'note-toggle-content';
      dom.append(button, content);
      let open = false;
      const render = () => {
        dom.classList.toggle('is-open', open);
        button.setAttribute('aria-expanded', String(open));
        button.setAttribute('aria-label', open ? 'Collapse' : 'Expand');
        button.textContent = '▸';
      };
      render();
      button.addEventListener('mousedown', e => e.preventDefault());
      button.addEventListener('click', () => { open = !open; render(); });
      // Opening when the selection enters the folded part keeps typed text visible.
      const follow = () => {
        if (open || typeof getPos !== 'function') return;
        const pos = getPos();
        if (typeof pos !== 'number') return;
        const first = node.firstChild;
        const titleEnd = pos + 1 + (first ? first.nodeSize : 0);
        const { from } = editor.state.selection;
        if (from > titleEnd && from < pos + node.nodeSize) { open = true; render(); }
      };
      editor.on('selectionUpdate', follow);
      return {
        dom,
        contentDOM: content,
        update(next) {
          if (next.type !== node.type) return false;
          node = next;
          return true;
        },
        // Only the content belongs to the document. The open class and the button are this view's own, and
        // reporting their changes would make the editor rebuild the toggle (closed again).
        ignoreMutation(m) {
          if (m.type === 'selection') return false;
          return !content.contains(m.target as globalThis.Node) || (m.type === 'attributes' && m.target === content);
        },
        destroy() { editor.off('selectionUpdate', follow); },
      };
    };
  },
});

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    toggle: { insertToggle: () => ReturnType };
  }
}
