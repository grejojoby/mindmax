// Offline Tasks: the list is derived from the notes cached on this device and a change edits the
// cached note, which then syncs like any other note edit (revision-checked, with conflicts).
import type { JSONContent } from '@tiptap/core';
import type { DeviceRecord } from '../offline/device-store.ts';
import { schemaVersionFor, validTaskDue, validTaskOwner } from '../notes/schema-version.ts';
import type { Change, Task } from './api.ts';

const MAX_TEXT = 500; // as the server's list

function textOf(node: JSONContent): string {
  if (node.type === 'text') return node.text ?? '';
  if (node.type === 'hardBreak') return ' ';
  return (node.content ?? []).map(textOf).join('');
}

function items(node: JSONContent, out: JSONContent[] = []): JSONContent[] {
  if (node.type === 'taskItem') out.push(node);
  for (const child of node.content ?? []) items(child, out);
  return out;
}

/** Tasks held on this device. A note with a conflict, the note open in the editor and the known templates (D4) are left out. */
export function tasksFromRecords(records: DeviceRecord[], openId: string | null, exclude: ReadonlySet<string> = new Set()): Task[] {
  const out: Task[] = [];
  for (const r of [...records].sort((a, b) => (b.storedAt ?? '').localeCompare(a.storedAt ?? '') || (a.note.id < b.note.id ? -1 : 1))) {
    if (r.conflict || r.note.id === openId || exclude.has(r.note.id)) continue;
    for (const item of items(r.note.content)) {
      const id = item.attrs?.id;
      if (typeof id !== 'string') continue;
      let text = textOf(item).split(/\s+/).filter(Boolean).join(' ');
      if ([...text].length > MAX_TEXT) text = [...text].slice(0, MAX_TEXT).join('') + '…';
      out.push({
        noteId: r.note.id, noteTitle: r.note.title, noteRevision: r.note.revision, itemId: id, text,
        checked: item.attrs?.checked === true,
        owner: typeof item.attrs?.owner === 'string' ? item.attrs.owner : null,
        due: typeof item.attrs?.due === 'string' ? item.attrs.due : null,
      });
    }
  }
  return out;
}

function edit(node: JSONContent, itemId: string, change: Change): JSONContent {
  let out = node;
  if (node.type === 'taskItem' && node.attrs?.id === itemId) {
    const attrs: Record<string, unknown> = { ...node.attrs };
    if (change.checked !== undefined) attrs.checked = change.checked;
    for (const key of ['owner', 'due'] as const) {
      if (change[key] === undefined) continue;
      if (change[key] === null) delete attrs[key]; else attrs[key] = change[key];
    }
    out = { ...node, attrs };
  }
  if (node.content) out = { ...out, content: node.content.map(c => edit(c, itemId, change)) };
  return out;
}

/** The record with one task changed, marked as an unsent edit. Returns null when the change does not apply. */
export function changeRecord(record: DeviceRecord, itemId: string, change: Change): DeviceRecord | null {
  if (record.conflict) return null;
  if (change.owner != null && !validTaskOwner(change.owner)) return null;
  if (change.due != null && !validTaskDue(change.due)) return null;
  if (!items(record.note.content).some(i => i.attrs?.id === itemId)) return null;
  const content = edit(record.note.content, itemId, change);
  return { ...record, dirty: true, note: { ...record.note, content, schemaVersion: schemaVersionFor(content) } };
}
