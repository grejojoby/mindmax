import type { JSONContent } from '@tiptap/core';

// Note schema versions. 1 is the original node set. 2 adds table nodes and the meeting
// block. 3 adds the optional `owner` and `due` attributes of a task item. The version a
// document needs is derived from its content (the highest any node requires), and the
// server and the device store both require the stated version to equal it. A client
// that only knows an older version therefore refuses such a note instead of loading it
// into an editor that would silently drop what it does not understand. A null or absent
// owner/due needs no more than version 1, so ordinary task lists stay readable by older clients.
// 4 adds the toggle block. 5 adds the callout and decision blocks. 6 adds heading levels 4-6 and the
// markdownSource block (Markdown a note cannot represent, kept verbatim; files contract sections 9 and 11).
export const SCHEMA_V2_NODES: ReadonlySet<string> = new Set(['table', 'tableRow', 'tableHeader', 'tableCell', 'meetingBlock']);
export type SchemaVersion = 1 | 2 | 3 | 4 | 5 | 6;
export const isSchemaVersion = (v: unknown): v is SchemaVersion => v === 1 || v === 2 || v === 3 || v === 4 || v === 5 || v === 6;

/** An owner is already-trimmed text of 1-100 characters without control characters. */
export const validTaskOwner = (v: unknown): v is string =>
  typeof v === 'string' && v !== '' && v === v.trim() && Array.from(v).length <= 100 && !/[\p{Cc}]/u.test(v);

/** A due date is a real calendar date written YYYY-MM-DD. */
export function validTaskDue(v: unknown): v is string {
  if (typeof v !== 'string') return false;
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  d.setUTCFullYear(Number(m[1])); // years 0-99 would otherwise map to 1900-1999
  return d.toISOString().slice(0, 10) === v;
}

const taskAttrSet = (node: JSONContent): boolean => node.type === 'taskItem' && (node.attrs?.owner != null || node.attrs?.due != null);

export function schemaVersionFor(content: JSONContent): SchemaVersion {
  const stack: JSONContent[] = [content];
  let visited = 0;
  let version: SchemaVersion = 1;
  while (stack.length) {
    const node = stack.pop()!;
    if (++visited > 1_000_000) return 6; // fail towards the stricter version
    if (node.type === 'markdownSource' || (node.type === 'heading' && Number(node.attrs?.level) > 3)) return 6; // nothing needs more
    if ((node.type === 'callout' || node.type === 'decision') && version < 5) version = 5;
    if (node.type === 'toggle' && version < 4) version = 4;
    if (node.type && SCHEMA_V2_NODES.has(node.type) && version < 2) version = 2;
    if (taskAttrSet(node) && version < 3) version = 3;
    if (node.content) for (const child of node.content) stack.push(child);
  }
  return version;
}

/** The editor reports owner/due as null on every task item; drop the empty ones so a note
 * that does not use them is stored exactly as before (and older clients can still read it). */
export function withoutEmptyTaskAttrs(node: JSONContent): JSONContent {
  let out = node;
  if (node.type === 'taskItem' && node.attrs && (node.attrs.owner == null || node.attrs.due == null)) {
    const { owner, due, ...rest } = node.attrs;
    out = { ...node, attrs: { ...rest, ...(owner != null ? { owner } : {}), ...(due != null ? { due } : {}) } };
  }
  if (node.content) out = { ...out, content: node.content.map(withoutEmptyTaskAttrs) };
  return out;
}

/** What the editor's JSON must lose before it is saved: empty task owner/due (above) and the
 * link mark's `title`, which TipTap 3 adds (as null) but the note schema, the server and the
 * device store do not have. Without this, any note holding a link failed to save. */
export function savedContent(node: JSONContent): JSONContent {
  const strip = (n: JSONContent): JSONContent => {
    let out = n;
    if (n.marks?.some(m => m.type === 'link' && m.attrs && 'title' in m.attrs)) {
      out = { ...out, marks: n.marks.map(m => {
        if (m.type !== 'link' || !m.attrs || !('title' in m.attrs)) return m;
        const { title: _title, ...attrs } = m.attrs;
        return { ...m, attrs };
      }) };
    }
    if (n.content) out = { ...out, content: n.content.map(strip) };
    return out;
  };
  return strip(withoutEmptyTaskAttrs(node));
}
