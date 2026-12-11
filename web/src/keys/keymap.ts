// Keyboard set (docs/design/ui-refresh-storyboard.md, frame 6). One table for the handler, the
// shortcut sheet and the palette, so they never disagree. Pure, unit-tested.
export type Combo = { key: string; mod?: boolean; shift?: boolean; alt?: boolean };
export type Shortcut = { id: string; label: string; group: 'General' | 'Navigate' | 'Write'; combos: Combo[]; note?: string };

export const SHORTCUTS: Shortcut[] = [
  { id: 'palette', label: 'Search and commands', group: 'General', combos: [{ key: 'k', mod: true }] },
  // Browsers keep ⌘N for a new window, so ⌥⌘N works everywhere; ⌘N works in the Mac app.
  { id: 'new-note', label: 'New note', group: 'General', combos: [{ key: 'n', mod: true, alt: true }, { key: 'n', mod: true }], note: '⌘N in the Mac app' },
  { id: 'today', label: "Today's note", group: 'General', combos: [{ key: 'j', mod: true, shift: true }] },
  { id: 'sidebar', label: 'Show or hide the sidebar', group: 'General', combos: [{ key: '\\', mod: true }] },
  { id: 'theme', label: 'Switch light and dark', group: 'General', combos: [{ key: 'l', mod: true, shift: true }] },
  { id: 'save', label: 'Save now', group: 'General', combos: [{ key: 's', mod: true }] },
  { id: 'shortcuts', label: 'Keyboard shortcuts', group: 'General', combos: [{ key: '/', mod: true }, { key: '?', mod: true, shift: true }] },
  { id: 'back', label: 'Back', group: 'Navigate', combos: [{ key: '[', mod: true }] },
  { id: 'forward', label: 'Forward', group: 'Navigate', combos: [{ key: ']', mod: true }] },
  { id: 'home', label: 'Home', group: 'Navigate', combos: [{ key: 'h', mod: true, shift: true }] },
];
/** The editor's own keys, listed on the sheet only. */
export const WRITING: { label: string; keys: string }[] = [
  { label: 'Insert a block', keys: '/' },
  { label: 'Bold', keys: 'mod+b' }, { label: 'Italic', keys: 'mod+i' }, { label: 'Strikethrough', keys: 'mod+shift+s' },
  { label: 'Inline code', keys: 'mod+e' }, { label: 'Undo', keys: 'mod+z' }, { label: 'Redo', keys: 'mod+shift+z' },
  { label: 'Paste as plain text', keys: 'mod+shift+v' },
];

type KeyEventLike = { key: string; code?: string; metaKey: boolean; ctrlKey: boolean; altKey: boolean; shiftKey: boolean; isComposing?: boolean; keyCode?: number };

/** The shortcut a key press means, or null. ⌘ on a Mac, Ctrl elsewhere; nothing during IME composition. */
export function matchShortcut(e: KeyEventLike, mac: boolean): string | null {
  if (e.isComposing || e.keyCode === 229) return null;
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  if (!mod) return null;
  const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
  for (const s of SHORTCUTS) {
    for (const c of s.combos) {
      if (!!c.shift !== e.shiftKey || !!c.alt !== e.altKey) continue;
      // ⌥ changes e.key on a Mac (⌥N types "˜"), so a letter with ⌥ is matched by its key position.
      if (c.key === key || (c.alt && /^[a-z]$/.test(c.key) && e.code === 'Key' + c.key.toUpperCase())) return s.id;
    }
  }
  return null;
}

/** "⌘⇧J" on a Mac, "Ctrl+Shift+J" elsewhere. */
export function formatCombo(c: Combo, mac: boolean): string {
  const key = c.key === '\\' ? '\\' : c.key.length === 1 ? c.key.toUpperCase() : c.key;
  if (mac) return `${c.alt ? '⌥' : ''}${c.shift ? '⇧' : ''}${c.mod ? '⌘' : ''}${key}`;
  return [c.mod && 'Ctrl', c.alt && 'Alt', c.shift && 'Shift', key].filter(Boolean).join('+');
}
export function formatKeys(keys: string, mac: boolean): string {
  if (!keys.includes('+')) return keys;
  const parts = keys.split('+');
  return formatCombo({ key: parts.at(-1)!, mod: parts.includes('mod'), shift: parts.includes('shift'), alt: parts.includes('alt') }, mac);
}
export const shortcutLabel = (id: string, mac: boolean) => {
  const s = SHORTCUTS.find(x => x.id === id);
  return s ? formatCombo(s.combos[0], mac) : '';
};
export const isMac = () => typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

/** Back/forward through notes opened in this tab. */
export type NoteHistory = { stack: string[]; index: number };
export function pushHistory(h: NoteHistory, id: string, limit = 50): NoteHistory {
  if (h.stack[h.index] === id) return h;
  const stack = [...h.stack.slice(0, h.index + 1), id].slice(-limit);
  return { stack, index: stack.length - 1 };
}
export function stepHistory(h: NoteHistory, delta: -1 | 1): { history: NoteHistory; id: string } | null {
  const index = h.index + delta;
  if (index < 0 || index >= h.stack.length) return null;
  return { history: { ...h, index }, id: h.stack[index] };
}

/** Commands the Mac app's menus and Dock run through window.mindmaxCommand (UI refresh 13); the IDs
 * must match apps/macos/Sources/MindmaxCore/MenuCommand.swift. */
export const NATIVE_COMMANDS = ['save', 'palette', 'new-note', 'today', 'sidebar', 'back', 'forward', 'home', 'shortcuts',
  'theme-light', 'theme-dark', 'theme-system', 'go-tasks', 'go-settings', 'new-meeting'] as const;
export type NativeCommand = typeof NATIVE_COMMANDS[number];
