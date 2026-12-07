// Note templates (D4, docs/design/templates-task-filters-storyboard.md). Pure helpers, unit-tested.
// A template is an ordinary note that is a direct child of the member's Templates note (the note marked `templates`).
import type { JSONContent } from '@tiptap/core';
import { blocks } from '../notes/editor-extensions.ts';
import { dayKey, journalTitle } from '../journal/journal.ts';
import { isSchemaVersion, schemaVersionFor } from '../notes/schema-version.ts';

const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const BLOCKS: ReadonlySet<string> = new Set(blocks);

/** "7 Dec 2026", the short form used in the fallback title. */
export const shortDate = (d: Date) => `${d.getDate()} ${SHORT_MONTHS[d.getMonth()]} ${d.getFullYear()}`;

/** The title of a note made from a template when none was typed: "<template> · 7 Dec 2026". */
export const fallbackTitle = (template: string, d: Date) => `${template.trim() || 'Untitled'} · ${shortDate(d)}`;

/** Only these two placeholders are filled, matched exactly and case-sensitively. */
export function fillText(text: string, values: { date: string; title: string }): string {
  return text.split('{{date}}').join(values.date).split('{{title}}').join(values.title);
}

export type CopyOptions = { date: string; title: string; newId?: () => string };

/**
 * A deep copy of a template's content for a new note or an insertion: fresh block ids (never relying on the editor's
 * UniqueID), task items unchecked with owner and due kept, meeting blocks emptied, placeholders filled in text nodes only.
 */
export function copyTemplate(content: JSONContent, options: CopyOptions): JSONContent {
  const newId = options.newId ?? (() => crypto.randomUUID());
  const visit = (node: JSONContent): JSONContent => {
    const out: JSONContent = { ...node };
    if (node.type === 'text') {
      if (typeof node.text === 'string') out.text = fillText(node.text, options);
      return out;
    }
    if (node.attrs) out.attrs = { ...node.attrs };
    if (node.type && BLOCKS.has(node.type)) out.attrs = { ...out.attrs, id: newId() };
    if (node.type === 'taskItem') out.attrs = { ...out.attrs, checked: false };
    if (node.type === 'meetingBlock') out.attrs = { ...out.attrs, meetingId: null };
    if (node.content) out.content = node.content.map(visit);
    return out;
  };
  return visit(content);
}

/** The blocks of a copy, ready to insert (the document wrapper removed). */
export const copyBlocks = (content: JSONContent, options: CopyOptions): JSONContent[] => copyTemplate(content, options).content ?? [];

/** A template this client cannot read (a newer note version) is refused. */
export function readable(schemaVersion: unknown, content: JSONContent): boolean {
  return isSchemaVersion(schemaVersion) && schemaVersionFor(content) <= 5;
}

export const today = (d = new Date()) => ({ date: journalTitle(dayKey(d)), day: d });

/** A new note's title and content from a template: the typed title (or the fallback) fills {{title}}. */
export function noteFromTemplate(template: { title: string; content: JSONContent }, typedTitle: string, d = new Date(), newId?: () => string) {
  const title = typedTitle.trim() || fallbackTitle(template.title, d);
  const content = copyTemplate(template.content, { date: journalTitle(dayKey(d)), title, newId });
  return { title: Array.from(title).slice(0, 300).join(''), content, schemaVersion: schemaVersionFor(content) };
}

/** The content for a journal day opened with a template: {{date}} and {{title}} are that day's title. */
export function dayFromTemplate(content: JSONContent, key: string, newId?: () => string): JSONContent {
  const title = journalTitle(key);
  return copyTemplate(content, { date: title, title, newId });
}

// Per-device settings (try/catch: storage can be blocked).
export const journalTemplateKey = (user: string, workspace: string) => `mindmax.journalTemplate.${user}.${workspace}`;
export const dontOfferKey = (user: string, workspace: string) => `mindmax.templatesNoOffer.${user}.${workspace}`;
export function readSetting(key: string): string | null {
  try { return globalThis.localStorage?.getItem(key) ?? null; } catch { return null; }
}
export function writeSetting(key: string, value: string | null) {
  try { if (value === null) globalThis.localStorage?.removeItem(key); else globalThis.localStorage?.setItem(key, value); } catch { /* per-device convenience only */ }
}

// The starter set. Outlines are from the storyboard; no checklist items (they would show in Tasks).
const p = (text?: string): JSONContent => (text ? { type: 'paragraph', content: [{ type: 'text', text }] } : { type: 'paragraph' });
const h = (text: string): JSONContent => ({ type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text }] });
const li = (text?: string): JSONContent => ({ type: 'listItem', content: [p(text)] });
const bullets = (...items: (string | undefined)[]): JSONContent => ({ type: 'bulletList', content: (items.length ? items : [undefined]).map(li) });
const numbered = (): JSONContent => ({ type: 'orderedList', attrs: { start: 1 }, content: [li()] });
const section = (title: string, ...body: JSONContent[]): JSONContent[] => [h(title), ...(body.length ? body : [bullets()])];

export type Starter = { title: string; content: JSONContent };
const doc = (...parts: (JSONContent | JSONContent[])[]): JSONContent => ({ type: 'doc', content: parts.flat() });

export const STARTERS: Starter[] = [
  { title: 'PRD', content: doc(p('Product requirements for {{title}}. Written {{date}}.'),
    section('Problem', p('What is going wrong today, for whom, and how do we know?')), section('Goals'), section('Non-goals'), section('Users and use cases'),
    section('Requirements'), section('Success measures'), section('Open questions'), section('Rollout and risks', p('Order of release, who is told, how to roll back.'))) },
  { title: 'ADR', content: doc(p('Status: Proposed · Date: {{date}}'),
    section('Context', p('What forces are at play? What is the problem that needs a decision?')), section('Decision', p('We will …')), section('Options considered'),
    section('Consequences', bullets('Good: ', 'Bad: ', 'To watch:')), section('Links')) },
  { title: '1:1', content: doc(p('1:1 with {{title}} · {{date}}'),
    section('Check-in', p('How are things, in their words?')), section('Follow-ups from last time'), section('Topics'), section('Feedback'), section('Growth and career'), section('Follow-ups')) },
  { title: 'Retro', content: doc(p('Retrospective: {{title}} · {{date}}'),
    section('What went well'), section('What did not'), section('What we learned'), section('Ideas to try'), section('Actions', p('One line each: what, who, by when.'), bullets())) },
  { title: 'Meeting prep', content: doc(p('Prep for {{title}} · {{date}}'),
    section('Purpose', p('Why are we meeting, and what should be true afterwards?')), section('Attendees'), section('Agenda', numbered()), section('Questions to ask'),
    section('Context and links'), section('Decisions needed'), section('After the meeting', p('Add the meeting with /meeting to record minutes and action items.'))) },
  { title: 'Bug report', content: doc(p('Bug: {{title}}. Reported {{date}}.'),
    section('Summary', p('One sentence: what happens, and where.')), section('Environment', bullets('Version or build: ', 'Device or browser: ', 'Account or workspace:')),
    section('Steps to reproduce', numbered()), section('Expected', p()), section('Actual', p()), section('Evidence', p('Logs, links, screenshots (attach files to this note).')),
    section('Impact and severity', p()), section('Cause and fix', p('Suspected cause, then the fix and how it was verified.'))) },
];

/** Starters whose title is not already a child of the Templates note. */
export const missingStarters = (existingTitles: string[]): Starter[] => {
  const have = new Set(existingTitles.map(t => t.trim()));
  return STARTERS.filter(s => !have.has(s.title));
};

/** The same content with ids on every block, for saving as a note. */
export const starterNote = (s: Starter, newId?: () => string) => {
  const content = copyTemplate(s.content, { date: '{{date}}', title: '{{title}}', newId });
  return { title: s.title, content, schemaVersion: schemaVersionFor(content) };
};
