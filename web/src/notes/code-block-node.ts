import { CodeBlockLowlight } from '@tiptap/extension-code-block-lowlight';
import { CODE_LANGUAGES, codeLowlight, languageEntry } from './code-languages.ts';

// The code block (D1): the stock block with syntax colours plus a language picker. The stored shape is unchanged: the
// `language` attribute, or none for plain text. A stored language outside the curated list (an imported ```rust)
// is shown as the picker's first option and never rewritten. Read-only views show the language as plain text.
// The header follows the code in the DOM so Tab from the code reaches the picker; CSS places it top right.
export const CodeBlockNode = CodeBlockLowlight.extend({
  addInputRules() { return []; },
  addNodeView() {
    return ({ editor, getPos, node: initial }) => {
      let node = initial;
      const dom = document.createElement('div');
      dom.className = 'note-code';
      const pre = document.createElement('pre');
      const code = document.createElement('code');
      pre.append(code);
      const head = document.createElement('div');
      head.className = 'note-code-head';
      head.contentEditable = 'false';
      const select = document.createElement('select');
      select.className = 'note-code-picker';
      select.setAttribute('aria-label', 'Language of this code block');
      const label = document.createElement('span');
      label.className = 'note-code-label';
      head.append(select, label);
      dom.append(pre, head);
      let shown = '';
      const render = () => {
        const stored = typeof node.attrs.language === 'string' ? node.attrs.language : '';
        const editable = editor.isEditable;
        const key = `${stored}|${editable}`;
        if (key === shown) return;
        shown = key;
        const known = languageEntry(stored);
        select.replaceChildren();
        const add = (value: string, text: string) => {
          const option = document.createElement('option');
          option.value = value;
          option.textContent = text;
          select.append(option);
        };
        if (stored && !known) add(stored, `${Array.from(stored).slice(0, 40).join('')} (no highlighting)`);
        add('', 'Plain text');
        for (const l of CODE_LANGUAGES) add(l.value, l.label);
        select.value = known ? known.value : stored;
        select.hidden = !editable;
        label.hidden = editable || !stored;
        label.textContent = known ? known.label : stored;
      };
      render();
      // Editable can change without the block changing, so the view is refreshed when the person reaches it.
      dom.addEventListener('pointerenter', render);
      dom.addEventListener('focusin', render);
      select.addEventListener('change', () => {
        const pos = typeof getPos === 'function' ? getPos() : undefined;
        if (typeof pos !== 'number' || !editor.isEditable) return;
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...node.attrs, language: select.value || null }));
      });
      return {
        dom,
        contentDOM: code,
        update(next) {
          if (next.type !== node.type) return false;
          node = next;
          render();
          return true;
        },
        stopEvent: e => head.contains(e.target as globalThis.Node),
        // Only the code belongs to the document; the picker and label are this view's own.
        ignoreMutation(m) {
          if (m.type === 'selection') return false;
          return !code.contains(m.target as globalThis.Node) || (m.type === 'attributes' && m.target === code);
        },
      };
    };
  },
}).configure({ lowlight: codeLowlight });
