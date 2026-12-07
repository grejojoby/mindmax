// Offline Decisions: the hand-written decision blocks in the notes cached on this device. Decisions from meetings are
// not on the device (only the minutes note is), so they appear again when the connection returns.
import type { JSONContent } from '@tiptap/core';
import type { DeviceRecord } from '../offline/device-store.ts';
import { validTaskDue } from '../notes/schema-version.ts';
import { KINDS, type Decision } from './api.ts';
import { linkChains } from './logic.ts';

const MAX_TEXT = 500; // as the server's list

function textOf(node: JSONContent): string {
  if (node.type === 'text') return node.text ?? '';
  if (node.type === 'hardBreak') return ' ';
  return (node.content ?? []).map(textOf).join('');
}

function blocks(node: JSONContent, out: JSONContent[] = []): JSONContent[] {
  if (node.type === 'decision') { out.push(node); return out; }
  for (const child of node.content ?? []) blocks(child, out);
  return out;
}

const free = (v: unknown) => {
  if (typeof v !== 'string') return null;
  const s = v.split(/\s+/).filter(Boolean).join(' ');
  return s || null;
};

/** Decisions held on this device, newest first. A note in conflict and the note open in the editor are left out.
 *  A block without a date takes the day the cached copy was last changed (the device does not know when the note was created). */
export function decisionsFromRecords(records: DeviceRecord[], openId: string | null, exclude: ReadonlySet<string> = new Set()): Decision[] {
  const out: Decision[] = [];
  for (const r of records) {
    if (r.conflict || r.note.id === openId || exclude.has(r.note.id)) continue;
    for (const block of blocks(r.note.content)) {
      const id = block.attrs?.id;
      const kind = KINDS.find(k => k.value === block.attrs?.kind)?.value;
      if (typeof id !== 'string' || !kind) continue;
      let text = textOf(block).split(/\s+/).filter(Boolean).join(' ');
      if ([...text].length > MAX_TEXT) text = [...text].slice(0, MAX_TEXT).join('') + '…';
      const date = validTaskDue(block.attrs?.date) ? (block.attrs?.date as string) : (r.note.updatedAt ?? '').slice(0, 10);
      out.push({
        id: `note:${r.note.id}:${id}`, kind, text, condition: free(block.attrs?.condition), replaces: free(block.attrs?.replaces), date,
        source: { type: 'note', noteId: r.note.id, noteTitle: r.note.title }, replacedBy: null, alsoInMinutes: false,
      });
    }
  }
  return linkChains(out);
}
