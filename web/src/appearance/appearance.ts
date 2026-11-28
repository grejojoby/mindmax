// Appearance (docs/design/ui-refresh-storyboard.md, frame 7), kept on this device.
export type Theme = 'system' | 'light' | 'dark';
export type Font = 'sans' | 'serif' | 'mono';
export type Size = 'default' | 'small';
export type Appearance = { theme: Theme; font: Font; size: Size };
export const DEFAULT_APPEARANCE: Appearance = { theme: 'system', font: 'sans', size: 'default' };
export const APPEARANCE_KEY = 'mindmax.appearance';

export function parseAppearance(raw: string | null | undefined): Appearance {
  try {
    const v = JSON.parse(raw ?? '{}') as Record<string, unknown>;
    return {
      theme: v.theme === 'light' || v.theme === 'dark' ? v.theme : 'system',
      font: v.font === 'serif' || v.font === 'mono' ? v.font : 'sans',
      size: v.size === 'small' ? 'small' : 'default',
    };
  } catch { return { ...DEFAULT_APPEARANCE }; }
}
export function readAppearance(storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): Appearance {
  try { return parseAppearance(storage?.getItem(APPEARANCE_KEY)); } catch { return { ...DEFAULT_APPEARANCE }; }
}
/** Sets data-theme / data-font / data-size on <html>; "system" leaves the theme to the device. */
export function applyAppearance(a: Appearance, root: { dataset: DOMStringMap } = document.documentElement) {
  if (a.theme === 'system') delete root.dataset.theme; else root.dataset.theme = a.theme;
  if (a.font === 'sans') delete root.dataset.font; else root.dataset.font = a.font;
  if (a.size === 'default') delete root.dataset.size; else root.dataset.size = a.size;
}
export function saveAppearance(a: Appearance) {
  applyAppearance(a);
  try { localStorage.setItem(APPEARANCE_KEY, JSON.stringify(a)); } catch { /* per-device convenience only */ }
  window.dispatchEvent(new CustomEvent('mindmax-appearance', { detail: a }));
}
/** ⇧⌘L: switch to the opposite of what is showing now. */
export function toggledTheme(a: Appearance, systemDark: boolean): Appearance {
  const dark = a.theme === 'dark' || (a.theme === 'system' && systemDark);
  return { ...a, theme: dark ? 'light' : 'dark' };
}

/** Notes shown full width on this device (frame 2's ⋯ ▸ Full width). */
export const FULL_WIDTH_KEY = 'mindmax.fullWidth';
export function readFullWidth(storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): Set<string> {
  try {
    const v: unknown = JSON.parse(storage?.getItem(FULL_WIDTH_KEY) ?? '[]');
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(-500) : []);
  } catch { return new Set(); }
}
export function toggleFullWidth(set: Set<string>, id: string): Set<string> {
  const next = new Set(set);
  if (next.has(id)) next.delete(id); else next.add(id);
  return next;
}
