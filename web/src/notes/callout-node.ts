import { Node, mergeAttributes } from '@tiptap/core';
import { Plugin } from '@tiptap/pm/state';

// A callout (note schema version 5): a tinted block with a kind (note, tip, warning, risk). Its first child is a
// paragraph, then paragraphs and lists. The glyph is a button that changes only the kind. Where it may sit (the top
// level of a note or inside a toggle) is enforced by the server validator and the insertCallout command.
export const CALLOUT_KINDS = [
  { value: 'note', label: 'Note', glyph: 'ℹ' },
  { value: 'tip', label: 'Tip', glyph: '✦' },
  { value: 'warning', label: 'Warning', glyph: '!' },
  { value: 'risk', label: 'Risk', glyph: '▲' },
] as const;
export type CalloutKind = typeof CALLOUT_KINDS[number]['value'];
const kindOf = (value: unknown) => CALLOUT_KINDS.find(k => k.value === value) ?? CALLOUT_KINDS[0];

/** Opens a small menu from `button` (Esc closes, arrows move, Enter chooses). The menu lives outside the document. */
export function attachKindMenu(
  button: HTMLButtonElement, host: HTMLElement, items: readonly { value: string; label: string }[],
  current: () => string, pick: (value: string) => void, refocus: () => void,
): () => void {
  let menu: HTMLDivElement | null = null;
  const outside = (e: Event) => { if (menu && !menu.contains(e.target as globalThis.Node) && e.target !== button) close(false); };
  function close(returnFocus: boolean) {
    if (!menu) return;
    menu.remove();
    menu = null;
    button.setAttribute('aria-expanded', 'false');
    document.removeEventListener('mousedown', outside, true);
    if (returnFocus) refocus();
  }
  function open() {
    const el = document.createElement('div');
    menu = el;
    el.className = 'kind-menu';
    el.setAttribute('role', 'menu');
    el.contentEditable = 'false';
    for (const item of items) {
      const choice = document.createElement('button');
      choice.type = 'button';
      choice.className = 'kind-menu-item';
      choice.tabIndex = -1;
      choice.setAttribute('role', 'menuitem');
      choice.textContent = item.label;
      if (item.value === current()) choice.setAttribute('aria-current', 'true');
      choice.addEventListener('click', () => { close(true); pick(item.value); });
      el.append(choice);
    }
    el.addEventListener('keydown', e => {
      const list = Array.from(el.querySelectorAll<HTMLButtonElement>('button'));
      const at = list.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === 'ArrowDown') list[(at + 1) % list.length].focus();
      else if (e.key === 'ArrowUp') list[(at - 1 + list.length) % list.length].focus();
      else if (e.key === 'Escape') close(true);
      else return;
      e.preventDefault();
      e.stopPropagation();
    });
    host.append(el);
    button.setAttribute('aria-expanded', 'true');
    document.addEventListener('mousedown', outside, true);
    (el.querySelector<HTMLButtonElement>('[aria-current]') ?? el.querySelector<HTMLButtonElement>('button'))?.focus();
  }
  button.addEventListener('mousedown', e => e.preventDefault());
  button.addEventListener('click', () => { if (menu) close(true); else open(); });
  return () => close(false);
}

export const CalloutNode = Node.create({
  name: 'callout',
  group: 'block',
  content: 'paragraph (paragraph | bulletList | orderedList | taskList)*',
  defining: true,
  addAttributes() {
    return {
      kind: {
        default: 'note',
        parseHTML: (el: HTMLElement) => kindOf(el.getAttribute('data-callout')).value,
        renderHTML: (attributes: Record<string, unknown>) => ({ 'data-callout': kindOf(attributes.kind).value }),
      },
    };
  },
  parseHTML() { return [{ tag: 'div[data-callout]' }]; },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { class: 'note-callout' }), 0];
  },
  addCommands() {
    return {
      // Only at the top level of a note or inside a toggle, where the note schema admits it.
      insertCallout: (kind = 'note') => ({ chain, state }) => {
        const { $from } = state.selection;
        const container = $from.depth > 0 ? $from.node($from.depth - 1).type.name : '';
        if (container !== 'doc' && container !== 'toggle') return false;
        return chain().insertContent({ type: 'callout', attrs: { kind }, content: [{ type: 'paragraph' }] }).run();
      },
    };
  },
  addKeyboardShortcuts() {
    return {
      // Enter on an empty last paragraph leaves the callout; Backspace on an empty only paragraph unwraps it.
      Enter: ({ editor }) => {
        const { $from, empty } = editor.state.selection;
        if (!empty || $from.depth < 2 || $from.parent.type.name !== 'paragraph' || $from.parent.content.size > 0 || $from.node(-1).type.name !== 'callout') return false;
        const callout = $from.node(-1);
        if ($from.index(-1) !== callout.childCount - 1) return false;
        const end = $from.after(-1);
        const chain = editor.chain();
        if (callout.childCount > 1) chain.deleteRange({ from: $from.before(), to: $from.after() });
        const at = callout.childCount > 1 ? end - $from.parent.nodeSize : end;
        return chain.insertContentAt(at, { type: 'paragraph' }).focus(at + 1).run();
      },
      Backspace: ({ editor }) => {
        const { $from, empty } = editor.state.selection;
        if (!empty || $from.depth < 2 || $from.parentOffset !== 0 || $from.parent.type.name !== 'paragraph' || $from.parent.content.size > 0 || $from.node(-1).type.name !== 'callout' || $from.node(-1).childCount !== 1) return false;
        return editor.chain().insertContentAt({ from: $from.before(-1), to: $from.after(-1) }, { type: 'paragraph' }).focus($from.before(-1) + 1).run();
      },
    };
  },
  // A callout pasted into a quote or list item would be refused when saving; unwrap it into its blocks instead.
  addProseMirrorPlugins() {
    return [new Plugin({
      appendTransaction: (_transactions, _old, state) => {
        const stray: { pos: number; node: import('@tiptap/pm/model').Node }[] = [];
        state.doc.descendants((node, pos, parent) => {
          if (node.type.name === 'callout' && parent && parent.type.name !== 'doc' && parent.type.name !== 'toggle') stray.push({ pos, node });
        });
        if (!stray.length) return null;
        const tr = state.tr;
        for (const { pos, node } of stray.reverse()) tr.replaceWith(pos, pos + node.nodeSize, node.content);
        return tr;
      },
    })];
  },
  addNodeView() {
    return ({ editor, getPos, node: initial }) => {
      let node = initial;
      const dom = document.createElement('div');
      dom.className = 'note-callout';
      dom.setAttribute('role', 'group');
      const head = document.createElement('div');
      head.className = 'note-callout-head';
      head.contentEditable = 'false';
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'note-callout-glyph';
      button.setAttribute('aria-haspopup', 'menu');
      button.setAttribute('aria-expanded', 'false');
      const word = document.createElement('span');
      head.append(button, word);
      const content = document.createElement('div');
      content.className = 'note-callout-content';
      dom.append(head, content);
      const render = () => {
        const kind = kindOf(node.attrs.kind);
        dom.setAttribute('data-kind', kind.value);
        dom.setAttribute('data-callout', kind.value);
        dom.setAttribute('aria-label', kind.label);
        button.textContent = kind.glyph;
        button.setAttribute('aria-label', `Callout kind: ${kind.label}, change`);
        button.disabled = !editor.isEditable;
        word.textContent = kind.label;
      };
      render();
      const closeMenu = attachKindMenu(button, head, CALLOUT_KINDS, () => kindOf(node.attrs.kind).value, value => {
        const pos = typeof getPos === 'function' ? getPos() : undefined;
        if (typeof pos !== 'number') return;
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...node.attrs, kind: value }));
      }, () => editor.view.focus());
      return {
        dom,
        contentDOM: content,
        update(next) {
          if (next.type !== node.type) return false;
          node = next;
          render();
          return true;
        },
        stopEvent: e => head.contains(e.target as globalThis.Node),
        // Only the content belongs to the document; the head and any open menu are this view's own.
        ignoreMutation(m) {
          if (m.type === 'selection') return false;
          return !content.contains(m.target as globalThis.Node) || (m.type === 'attributes' && m.target === content);
        },
        destroy() { closeMenu(); },
      };
    };
  },
});

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    callout: { insertCallout: (kind?: CalloutKind) => ReturnType };
  }
}
