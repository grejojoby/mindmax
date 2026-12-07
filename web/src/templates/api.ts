// Server calls for templates (D4). The Templates note is the member's note marked `templates`; its direct children are the templates.
import { request, validNote } from '../notes/api.ts';
import { navigationDetail, navigationMutation, navigationPage } from '../notes/navigation-api.ts';
import { starterNote, type Starter } from './templates.ts';
import type { JSONContent } from '@tiptap/core';

export type TemplateItem = { id: string; title: string };
export type TemplateList = { templatesId: string | null; items: TemplateItem[] };

export async function fetchTemplateList(): Promise<TemplateList> {
  const roots = await navigationPage('view=templates');
  const root = roots.items[0];
  if (!root) return { templatesId: null, items: [] };
  const items: TemplateItem[] = [];
  let cursor: string | undefined;
  for (let pages = 0; pages < 10; pages++) {
    const page = await navigationPage('parentId=' + root.id, cursor);
    items.push(...page.items.map(i => ({ id: i.id, title: i.title || 'Untitled' })));
    if (!page.nextCursor) break;
    cursor = page.nextCursor;
  }
  return { templatesId: root.id, items };
}

// The last list seen online, kept on this device so templates work offline and the offline Tasks/Decisions views can leave them out.
const listKey = (user: string, workspace: string) => `mindmax.templateList.${user}.${workspace}`;
export function readCachedList(user: string, workspace: string): TemplateList | null {
  try {
    const v = JSON.parse(globalThis.localStorage?.getItem(listKey(user, workspace)) ?? 'null');
    if (v && typeof v === 'object' && (v.templatesId === null || typeof v.templatesId === 'string') && Array.isArray(v.items) &&
        v.items.every((i: unknown) => !!i && typeof (i as TemplateItem).id === 'string' && typeof (i as TemplateItem).title === 'string')) return v;
  } catch { /* unreadable: treated as none */ }
  return null;
}
export function writeCachedList(user: string, workspace: string, list: TemplateList) {
  try { globalThis.localStorage?.setItem(listKey(user, workspace), JSON.stringify(list)); } catch { /* per-device convenience only */ }
}
/** Ids of the Templates note and its known templates, for the device copies of Tasks and Decisions. */
export function templateIds(user: string, workspace: string): Set<string> {
  const list = readCachedList(user, workspace);
  return new Set(list ? [...(list.templatesId ? [list.templatesId] : []), ...list.items.map(i => i.id)] : []);
}

type Headers = Record<string, string>;
const put = (id: string, body: object, headers: Headers) => request('/api/v1/notes/' + id, { method: 'PUT', headers, body: JSON.stringify({ mutationId: crypto.randomUUID(), expectedRevision: 0, ...body }) });

/** Makes a new top-level note and marks it as the Templates note with its first save. */
export async function createTemplatesNote(headers: Headers): Promise<string> {
  const id = crypto.randomUUID();
  const content = { type: 'doc', content: [{ type: 'paragraph', attrs: { id: crypto.randomUUID() } }] };
  const data = await put(id, { title: 'Templates', schemaVersion: 1, content, templates: true }, headers);
  if (!validNote(data.note)) throw new Error('Invalid note');
  if (!(await navigationDetail(id)).item.templates) throw new Error('Another Templates note exists');
  return id;
}
/** Adds starters as direct children of the Templates note. */
export async function addStarters(parent: string, starters: Starter[], headers: Headers): Promise<number> {
  for (const s of starters) {
    const n = starterNote(s);
    const id = crypto.randomUUID();
    const data = await put(id, { title: n.title, schemaVersion: n.schemaVersion, content: n.content }, headers);
    if (!validNote(data.note)) throw new Error('Invalid note');
    await navigationMutation(id, '', 'PATCH', { expectedParentId: null, parentId: parent });
  }
  return starters.length;
}
export async function fetchTemplateNote(id: string): Promise<{ title: string; content: JSONContent; schemaVersion: number }> {
  const data = await request('/api/v1/notes/' + id);
  if (!validNote(data.note)) throw new Error('Invalid note');
  return { title: data.note.title, content: data.note.content, schemaVersion: data.note.schemaVersion };
}
