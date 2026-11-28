// Links between notes (docs/design/ui-refresh-storyboard.md, proposal 10). Pure, unit-tested.

/** `[[query` anywhere, or `@query` at the start or after a space (not inside an email address). */
export function matchLinkTrigger(before: string): { offset: number; query: string } | null {
  const brackets = /\[\[([^\]\n\r[]{0,60})$/.exec(before);
  if (brackets) return { offset: before.length - brackets[1].length - 2, query: brackets[1] };
  const at = /(?:^|\s)@([^\s@]{0,40})$/.exec(before);
  if (at) return { offset: before.length - at[1].length - 1, query: at[1] };
  return null;
}
export const noteHref = (id: string) => `#note=${id.toLowerCase()}`;
/** The text a link shows: the note's title, or "Untitled". */
export const linkText = (title: string) => (title.trim() || 'Untitled').slice(0, 300);
