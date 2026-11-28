// Feedback and Undo toasts (docs/design/ui-refresh-storyboard.md, proposal 9). A tiny store, unit-tested.
export type Toast = { id: number; text: string; undo?: () => void | Promise<void>; at: number };
type Listener = (toasts: Toast[]) => void;

export function createToasts(limit = 3, now = () => Date.now()) {
  let toasts: Toast[] = [];
  let next = 1;
  const listeners = new Set<Listener>();
  const emit = () => { for (const l of listeners) l(toasts); };
  return {
    /** Shows a short past-tense message; the newest replaces the oldest beyond the limit. */
    show(text: string, undo?: Toast['undo']): number {
      const id = next++;
      toasts = [...toasts, { id, text, undo, at: now() }].slice(-limit);
      emit();
      return id;
    },
    dismiss(id: number) {
      const before = toasts.length;
      toasts = toasts.filter(t => t.id !== id);
      if (toasts.length !== before) emit();
    },
    /** Runs a toast's Undo once and removes it. */
    async undo(id: number): Promise<boolean> {
      const t = toasts.find(x => x.id === id);
      if (!t?.undo) return false;
      this.dismiss(id);
      await t.undo();
      return true;
    },
    subscribe(l: Listener) { listeners.add(l); l(toasts); return () => { listeners.delete(l); }; },
    list: () => toasts,
  };
}
export const toasts = createToasts();
