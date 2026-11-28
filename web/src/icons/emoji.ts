// Note icons (docs/design/ui-refresh-storyboard.md, frame 2): a small curated set with names, so the
// picker is searchable and every emoji has an accessible name. No remote images.
export type Emoji = { e: string; n: string };
export const EMOJI: { group: string; items: Emoji[] }[] = [
  { group: 'Work', items: [
    ['📓', 'notebook'], ['📒', 'ledger'], ['📝', 'memo'], ['📌', 'pushpin'], ['📎', 'paperclip'], ['📅', 'calendar'], ['🗓️', 'spiral calendar'],
    ['📊', 'bar chart'], ['📈', 'chart up'], ['📉', 'chart down'], ['🗂️', 'card index dividers'], ['📁', 'folder'], ['🗃️', 'card file box'], ['📋', 'clipboard'],
    ['✅', 'check mark'], ['☑️', 'ballot box with check'], ['🎯', 'target'], ['🚀', 'rocket launch'], ['💡', 'light bulb idea'], ['🔍', 'magnifying glass search'],
    ['🧭', 'compass'], ['🧩', 'puzzle piece'], ['⚙️', 'gear settings'], ['🛠️', 'hammer and wrench tools'], ['🔧', 'wrench'], ['🧪', 'test tube experiment'],
    ['📣', 'megaphone announcement'], ['💬', 'speech balloon'], ['🗣️', 'speaking head meeting'], ['🤝', 'handshake'], ['👥', 'people team'], ['🏢', 'office building'],
    ['💼', 'briefcase'], ['💰', 'money bag'], ['🧾', 'receipt'], ['🔒', 'lock private'], ['🔑', 'key'], ['⏰', 'alarm clock'], ['⏳', 'hourglass'],
  ] },
  { group: 'Learning', items: [
    ['📚', 'books'], ['📖', 'open book'], ['🎓', 'graduation cap'], ['✏️', 'pencil'], ['🖊️', 'pen'], ['🧠', 'brain'], ['🔬', 'microscope'], ['🔭', 'telescope'],
    ['🌍', 'globe'], ['🗺️', 'map'], ['🧮', 'abacus'], ['🎨', 'palette art'], ['🎵', 'music note'], ['🎬', 'clapper film'], ['📷', 'camera photo'], ['🎙️', 'microphone podcast'],
  ] },
  { group: 'Life', items: [
    ['🏠', 'house home'], ['🍳', 'cooking'], ['🛒', 'shopping cart'], ['✈️', 'airplane travel'], ['🏖️', 'beach holiday'], ['🏃', 'running'], ['🧘', 'yoga'], ['💪', 'flexed biceps fitness'],
    ['❤️', 'red heart'], ['🎁', 'gift'], ['🎉', 'party popper'], ['🐶', 'dog'], ['🐱', 'cat'], ['🌱', 'seedling'], ['🌳', 'tree'], ['☕', 'coffee'], ['🍵', 'tea'],
    ['🩺', 'stethoscope health'], ['💊', 'pill'], ['👶', 'baby'], ['👪', 'family'],
  ] },
  { group: 'Symbols', items: [
    ['⭐', 'star'], ['🌟', 'glowing star'], ['🔥', 'fire'], ['⚡', 'lightning'], ['🌈', 'rainbow'], ['☀️', 'sun'], ['🌙', 'moon'], ['❄️', 'snowflake'],
    ['💎', 'gem'], ['🏆', 'trophy'], ['🎈', 'balloon'], ['🔔', 'bell'], ['❗', 'exclamation'], ['❓', 'question'], ['♻️', 'recycle'], ['🟢', 'green circle'],
    ['🟡', 'yellow circle'], ['🔴', 'red circle'], ['🔵', 'blue circle'], ['🟣', 'purple circle'], ['⚪', 'white circle'], ['⚫', 'black circle'],
  ] },
].map(g => ({ group: g.group, items: (g.items as string[][]).map(([e, n]) => ({ e, n })) }));

const ALL = EMOJI.flatMap(g => g.items);
export const emojiName = (e: string) => ALL.find(x => x.e === e)?.n ?? 'icon';

/** Emoji whose name has a word starting with every typed word. */
export function searchEmoji(query: string): Emoji[] {
  const want = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!want.length) return [];
  return ALL.filter(x => want.every(w => x.n.split(' ').some(word => word.startsWith(w))));
}

/** Recently chosen icons, newest first, at most 12 (kept on this device). */
export function rememberIcon(recent: string[], icon: string): string[] {
  return [icon, ...recent.filter(x => x !== icon)].slice(0, 12);
}
export function readRecentIcons(storage: Pick<Storage, 'getItem'> | undefined, key: string): string[] {
  try {
    const v: unknown = JSON.parse(storage?.getItem(key) ?? '[]');
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string' && x.length > 0 && x.length <= 64).slice(0, 12) : [];
  } catch { return []; }
}
