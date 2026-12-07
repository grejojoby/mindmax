import type { NodeViewRenderer } from '@tiptap/core';
import type { Node as PMNode } from '@tiptap/pm/model';
import { dueLabel, dueOk, localDate, ownerOk } from '../tasks/logic.ts';

// Owner and due chips on a task item in the editor (D2, storyboard approved 7 December 2026). They set the same
// `owner` and `due` attributes the Tasks view sets, with the same validators, through the normal note save.

export type ChipEdit = { change: false } | { change: true; value: string | null; announce: string } | { error: string };

/** What committing the owner field does: an empty field clears, spaces only or control characters are refused. */
export function ownerEdit(raw: string, current: string | null): ChipEdit {
  if (raw === '') return current === null ? { change: false } : { change: true, value: null, announce: 'Owner removed' };
  const v = raw.trim();
  if (v === (current ?? '')) return { change: false };
  return v !== '' && ownerOk(v) ? { change: true, value: v, announce: `Owner set to ${v}` } : { error: 'That owner is not valid.' };
}

/** What a date field value does: an empty value clears, anything that is not a real YYYY-MM-DD date is refused. */
export function dueEdit(raw: string, current: string | null, today: string): ChipEdit {
  if (raw === '') return current === null ? { change: false } : { change: true, value: null, announce: 'Due date removed' };
  if (raw === current) return { change: false };
  return dueOk(raw) ? { change: true, value: raw, announce: `Due ${dueLabel(raw, today).text}` } : { error: 'That date is not valid.' };
}

/** How a due date reads on its chip. A ticked task is no longer overdue: no styling and no "Overdue" prefix. */
export function dueChip(due: string | null, checked: boolean, today: string): { text: string; overdue: boolean } | null {
  if (!due) return null;
  if (!dueOk(due)) return { text: due, overdue: false };
  const label = dueLabel(due, today);
  return { text: label.overdue && checked ? label.text.replace(/^Overdue · /, '') : label.text, overdue: label.overdue && !checked };
}

type View = {
  dom: HTMLElement;
  update?: (node: PMNode) => boolean;
  ignoreMutation?: (m: unknown) => boolean;
  stopEvent?: (e: Event) => boolean;
  destroy?: () => void;
};

/** Wraps the stock task item view: the chips are added at the right end of the item and belong to the view, not the document. */
export function taskItemView(stock: NodeViewRenderer): NodeViewRenderer {
  return props => {
    const view = stock(props) as unknown as View;
    const { editor, getPos } = props;
    let node = props.node;
    let editing: 'owner' | 'due' | null = null;
    let message = '';
    let focusAfter: 'input' | 'owner' | 'due' | null = null;
    let shown = '';

    const el = document.createElement('span');
    el.className = 'task-chips';
    el.contentEditable = 'false';
    const slots = document.createElement('span');
    slots.className = 'task-chips-slots';
    const note = document.createElement('span');
    note.className = 'task-chip-msg';
    note.setAttribute('role', 'alert');
    const status = document.createElement('span');
    status.className = 'sr-only';
    status.setAttribute('role', 'status');
    el.append(slots, note, status);
    view.dom.append(el);

    const attr = (name: 'owner' | 'due'): string | null => (typeof node.attrs[name] === 'string' ? node.attrs[name] : null);
    const setAttr = (name: 'owner' | 'due', value: string | null) => {
      const pos = typeof getPos === 'function' ? getPos() : undefined;
      if (typeof pos !== 'number' || !editor.isEditable) return;
      editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...editor.state.doc.nodeAt(pos)?.attrs, [name]: value }));
    };
    const apply = (name: 'owner' | 'due', result: ChipEdit) => {
      if ('error' in result) { message = result.error; return; }
      message = '';
      if (!result.change) return;
      status.textContent = result.announce;
      setAttr(name, result.value);
    };
    const taskText = () => node.textContent.trim().slice(0, 80) || 'this task';

    const chip = (kind: 'owner' | 'due', text: string, label: string, cls: string, title?: string) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'task-chip' + cls;
      b.dataset.chip = kind;
      b.textContent = text;
      b.setAttribute('aria-label', label);
      if (title) b.title = title;
      b.addEventListener('click', () => { if (!editor.isEditable) return; message = ''; editing = kind; focusAfter = 'input'; render(); });
      return b;
    };
    const close = (refocus: 'owner' | 'due' | null) => { editing = null; focusAfter = refocus; render(); };

    function ownerInput(owner: string | null) {
      const input = document.createElement('input');
      input.className = 'task-chip-input';
      input.type = 'text';
      input.placeholder = 'Owner';
      input.maxLength = 100;
      input.value = owner ?? '';
      input.setAttribute('aria-label', `Owner of ${taskText()}`);
      let done = false;
      const finish = (commit: boolean, refocus: boolean) => {
        if (done) return;
        done = true;
        if (commit) apply('owner', ownerEdit(input.value, attr('owner')));
        close(refocus ? 'owner' : null);
      };
      input.addEventListener('keydown', e => {
        if (e.key === 'Enter') { e.preventDefault(); finish(true, true); }
        else if (e.key === 'Escape') { e.preventDefault(); finish(false, true); }
      });
      input.addEventListener('blur', () => finish(true, false));
      return input;
    }

    function dueInput(due: string | null) {
      const wrap = document.createElement('span');
      wrap.className = 'task-chip-edit';
      const input = document.createElement('input');
      input.className = 'task-chip-input';
      input.type = 'date';
      input.value = due ?? '';
      input.setAttribute('aria-label', `Due date of ${taskText()}`);
      wrap.append(input);
      let done = false;
      const finish = (refocus: boolean) => { if (done) return; done = true; close(refocus ? 'due' : null); };
      // The date is set as soon as a whole valid date is entered; the control stays open until focus leaves it.
      input.addEventListener('change', () => apply('due', dueEdit(input.value, attr('due'), localDate())));
      input.addEventListener('keydown', e => {
        if (e.key === 'Enter' || e.key === 'Escape') { e.preventDefault(); finish(true); }
      });
      if (due) {
        const clear = document.createElement('button');
        clear.type = 'button';
        clear.className = 'task-chip task-chip-clear';
        clear.textContent = 'Clear';
        clear.setAttribute('aria-label', `Clear the due date of ${taskText()}`);
        clear.addEventListener('click', () => { apply('due', dueEdit('', attr('due'), localDate())); finish(true); });
        wrap.append(clear);
      }
      wrap.addEventListener('focusout', e => { if (!wrap.contains(e.relatedTarget as globalThis.Node | null)) finish(false); });
      return wrap;
    }

    function render() {
      const owner = attr('owner');
      const due = attr('due');
      const checked = !!node.attrs.checked;
      const editable = editor.isEditable;
      const today = localDate();
      // While a field is open its own value is not part of the key, so typing a date does not rebuild the field.
      const key = JSON.stringify([editable, editing, editing === 'owner' ? 0 : owner, editing === 'due' ? 0 : due, checked, message, editing ? '' : taskText(), today]);
      if (key === shown) return;
      shown = key;
      note.textContent = message;
      slots.replaceChildren();
      const dueView = dueChip(due, checked, today);
      if (!editable) {
        // Read-only: plain text, no buttons and no placeholders. Overdue still shows, in words and colour.
        if (owner) { const s = document.createElement('span'); s.className = 'task-chip task-chip-static'; s.textContent = `@${owner}`; s.title = owner; slots.append(s); }
        if (dueView) { const s = document.createElement('span'); s.className = 'task-chip task-chip-static' + (dueView.overdue ? ' task-chip-overdue' : ''); s.textContent = dueView.text; slots.append(s); }
        el.hidden = slots.childElementCount === 0;
        return;
      }
      el.hidden = false;
      const text = taskText();
      slots.append(
        editing === 'owner' ? ownerInput(owner)
          : chip('owner', owner ? `@${owner}` : '＋ Owner', owner ? `Owner ${owner}, change` : `Add an owner to ${text}`, owner ? '' : ' task-chip-empty', owner ?? undefined),
        editing === 'due' ? dueInput(due)
          : chip('due', dueView ? dueView.text : '＋ Due', dueView ? `Due ${dueView.text}, change` : `Add a due date to ${text}`, dueView ? (dueView.overdue ? ' task-chip-overdue' : '') : ' task-chip-empty'),
      );
      const target = focusAfter;
      focusAfter = null;
      if (target === 'input') {
        const input = slots.querySelector<HTMLInputElement>('input');
        input?.focus();
        if (editing === 'due') { try { input?.showPicker?.(); } catch { /* needs a user gesture; the field still works */ } } else input?.select();
      } else if (target) slots.querySelector<HTMLElement>(`[data-chip=${target}]`)?.focus();
    }
    render();
    // Editable can change without the item changing, so the chips are refreshed when the person reaches the item.
    view.dom.addEventListener('pointerenter', render);
    view.dom.addEventListener('focusin', render);

    const update = view.update?.bind(view);
    view.update = next => {
      const ok = update ? update(next) : false;
      if (ok) { node = next; render(); }
      return ok;
    };
    const ignore = view.ignoreMutation?.bind(view);
    view.ignoreMutation = m => el.contains((m as { target: globalThis.Node }).target) || (ignore ? ignore(m) : false);
    const stop = view.stopEvent?.bind(view);
    view.stopEvent = e => el.contains(e.target as globalThis.Node) || (stop ? stop(e) : false);
    return view as unknown as ReturnType<NodeViewRenderer>;
  };
}
