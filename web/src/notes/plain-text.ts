import type { JSONContent } from '@tiptap/core';

/** What an export knows about a meeting block. Only the ID is stored in the note. */
export type MeetingInfo = { title?: string; minutesNoteId?: string | null };
export type MeetingLookup = ReadonlyMap<string, MeetingInfo>;

export function meetingLabel(node: JSONContent, meetings?: MeetingLookup): { title: string; minutesNoteId: string | null } {
  const id = typeof node.attrs?.meetingId === 'string' ? node.attrs.meetingId : null;
  const info = id ? meetings?.get(id) : undefined;
  return { title: (info?.title ?? '').replace(/\s+/g, ' ').trim() || (id ? 'Meeting' : 'Meeting (not started)'), minutesNoteId: info?.minutesNoteId ?? null };
}

const oneLine = (value: string) => value.replace(/[\t\r\n]+/g, ' ').trim();

/** " (owner: X, due: 2026-12-01)" for a task item that has either; otherwise "". */
export function taskDetails(node: JSONContent, escape: (value: string) => string = value => value): string {
  if (node.type !== 'taskItem') return '';
  const parts = [typeof node.attrs?.owner === 'string' && node.attrs.owner ? `owner: ${escape(node.attrs.owner)}` : '', typeof node.attrs?.due === 'string' && node.attrs.due ? `due: ${node.attrs.due}` : ''].filter(Boolean);
  return parts.length ? ` (${parts.join(', ')})` : '';
}

// Separate block children while keeping adjacent inline text together. Tables become
// tab-separated cells, one row per line; a meeting block becomes "Meeting: <title>".
export function plainText(node: JSONContent, meetings?: MeetingLookup): string {
  if (node.type === 'text') return node.text || '';
  if (node.type === 'hardBreak') return '\n';
  if (node.type === 'meetingBlock') return `Meeting: ${meetingLabel(node, meetings).title}`;
  const children = node.content || [];
  if (node.type === 'table') return children.map(row => plainText(row, meetings)).join('\n');
  if (node.type === 'tableRow') return (node.content || []).map(cell => oneLine(plainText(cell, meetings))).join('\t');
  if (node.type === 'tableCell' || node.type === 'tableHeader') return children.map(child => plainText(child, meetings)).join(' ');
  const blockContainer = ['doc', 'bulletList', 'orderedList', 'taskList', 'listItem', 'taskItem', 'blockquote'].includes(node.type || '');
  if (node.type === 'taskItem') {
    // The owner and due date follow the task's first line, before any nested items.
    return children.map((child, index) => plainText(child, meetings) + (index === 0 ? taskDetails(node) : '')).join('\n');
  }
  return children.map(child => plainText(child, meetings)).join(blockContainer ? '\n' : '');
}

export function meetingIds(node: JSONContent, out = new Set<string>()): Set<string> {
  if (node.type === 'meetingBlock' && typeof node.attrs?.meetingId === 'string') out.add(node.attrs.meetingId);
  for (const child of node.content || []) meetingIds(child, out);
  return out;
}
