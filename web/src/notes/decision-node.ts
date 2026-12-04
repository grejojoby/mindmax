import { Node, mergeAttributes } from '@tiptap/core';
import { attachKindMenu } from './callout-node.ts';

// A decision (note schema version 5): a card with a kind pill, one line of inline text and optional condition,
// replaces and date fields. The "Replaces" field is plain text in this stage (a picker of earlier decisions is owed).
export const DECISION_KINDS = [
  { value: 'decision', label: 'Decision' },
  { value: 'conditional', label: 'Conditional' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'proposal', label: 'Proposal' },
  { value: 'open', label: 'Open' },
] as const;
export type DecisionKind = typeof DECISION_KINDS[number]['value'];
const kindOf = (value: unknown) => DECISION_KINDS.find(k => k.value === value) ?? DECISION_KINDS[0];

/** Today as YYYY-MM-DD in the viewer's own time zone. */
export function today(now = new Date()): string {
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
}

const textAttr = (data: string) => ({
  default: null,
  parseHTML: (el: HTMLElement) => el.getAttribute(data) || null,
  renderHTML: (attributes: Record<string, unknown>) => {
    const value = attributes[data.slice('data-decision-'.length)];
    return typeof value === 'string' && value ? { [data]: value } : {};
  },
});

export const DecisionNode = Node.create({
  name: 'decision',
  group: 'block',
  content: 'inline*',
  defining: true,
  addAttributes() {
    return {
      kind: {
        default: 'decision',
        parseHTML: (el: HTMLElement) => kindOf(el.getAttribute('data-decision-kind')).value,
        renderHTML: (attributes: Record<string, unknown>) => ({ 'data-decision-kind': kindOf(attributes.kind).value }),
      },
      condition: textAttr('data-decision-condition'),
      replaces: textAttr('data-decision-replaces'),
      date: textAttr('data-decision-date'),
    };
  },
  parseHTML() { return [{ tag: 'div[data-decision]' }]; },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-decision': '', class: 'note-decision' }), 0];
  },
  addCommands() {
    return {
      insertDecision: () => ({ chain }) => chain().insertContent({ type: 'decision', attrs: { kind: 'decision', date: today() } }).run(),
    };
  },
  addKeyboardShortcuts() {
    // Enter ends the one-line decision and continues in a paragraph after it.
    return {
      Enter: ({ editor }) => {
        const { $from } = editor.state.selection;
        if ($from.parent.type.name !== 'decision') return false;
        const after = $from.after();
        return editor.chain().insertContentAt(after, { type: 'paragraph' }).focus(after + 1).run();
      },
    };
  },
  addNodeView() {
    return ({ editor, getPos, node: initial }) => {
      let node = initial;
      const dom = document.createElement('div');
      dom.className = 'note-decision';
      dom.setAttribute('data-decision', '');
      dom.setAttribute('role', 'group');
      const head = document.createElement('div');
      head.className = 'note-decision-head';
      head.contentEditable = 'false';
      const pill = document.createElement('button');
      pill.type = 'button';
      pill.className = 'note-decision-pill';
      pill.setAttribute('aria-haspopup', 'menu');
      pill.setAttribute('aria-expanded', 'false');
      head.append(pill);
      const text = document.createElement('div');
      text.className = 'note-decision-text';
      const fields = document.createElement('div');
      fields.className = 'note-decision-fields';
      fields.contentEditable = 'false';
      dom.append(head, text, fields);

      const set = (patch: Record<string, unknown>) => {
        const pos = typeof getPos === 'function' ? getPos() : undefined;
        if (typeof pos !== 'number') return;
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...node.attrs, ...patch }));
      };
      const field = (name: string, label: string, input: HTMLInputElement, wide: boolean, commit: (value: string) => unknown) => {
        const wrap = document.createElement('label');
        wrap.className = `note-decision-field${wide ? ' is-wide' : ''}`;
        const caption = document.createElement('span');
        caption.textContent = label;
        input.className = 'note-decision-input';
        input.addEventListener('change', () => set({ [name]: commit(input.value) }));
        wrap.append(caption, input);
        fields.append(wrap);
        return wrap;
      };
      const free = (value: string) => value.replace(/[\p{Cc}]/gu, ' ').trim().slice(0, 500) || null;
      const conditionInput = Object.assign(document.createElement('input'), { type: 'text', maxLength: 500, placeholder: 'What must hold' });
      const replacesInput = Object.assign(document.createElement('input'), { type: 'text', maxLength: 500, placeholder: 'Earlier decision' });
      const dateInput = Object.assign(document.createElement('input'), { type: 'date' });
      const conditionField = field('condition', 'On condition', conditionInput, true, free);
      const replacesField = field('replaces', 'Replaces', replacesInput, true, free);
      const dateField = field('date', 'Date', dateInput, false, value => value || null);

      const render = () => {
        const kind = kindOf(node.attrs.kind);
        const editable = editor.isEditable;
        dom.setAttribute('data-kind', kind.value);
        dom.setAttribute('aria-label', `${kind.label}`);
        pill.textContent = editable ? `${kind.label} ▾` : kind.label;
        pill.setAttribute('aria-label', `Decision kind: ${kind.label}, change`);
        pill.disabled = !editable;
        const values: [HTMLInputElement, HTMLElement, unknown][] = [
          [conditionInput, conditionField, node.attrs.condition],
          [replacesInput, replacesField, node.attrs.replaces],
          [dateInput, dateField, node.attrs.date],
        ];
        for (const [input, wrap, value] of values) {
          const v = typeof value === 'string' ? value : '';
          if (document.activeElement !== input) input.value = v;
          input.disabled = !editable;
          wrap.classList.toggle('is-empty', !v);
          wrap.hidden = !editable && !v;
        }
        // Kept when the kind changes, so switching away and back does not lose it.
        conditionField.hidden = kind.value !== 'conditional' || (!editable && !node.attrs.condition);
      };
      render();
      const closeMenu = attachKindMenu(pill, head, DECISION_KINDS, () => kindOf(node.attrs.kind).value,
        value => set({ kind: value }), () => editor.view.focus());
      return {
        dom,
        contentDOM: text,
        update(next) {
          if (next.type !== node.type) return false;
          node = next;
          render();
          return true;
        },
        stopEvent: e => head.contains(e.target as globalThis.Node) || fields.contains(e.target as globalThis.Node),
        ignoreMutation(m) {
          if (m.type === 'selection') return false;
          return !text.contains(m.target as globalThis.Node) || (m.type === 'attributes' && m.target === text);
        },
        destroy() { closeMenu(); },
      };
    };
  },
});

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    decision: { insertDecision: () => ReturnType };
  }
}
