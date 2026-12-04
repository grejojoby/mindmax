import type { JSONContent } from '@tiptap/core';

/** What an export knows about a meeting block. Only the ID is stored in the note. */
export type MeetingInfo = { title?: string; minutesNoteId?: string | null };
export type MeetingLookup = ReadonlyMap<string, MeetingInfo>;

export function meetingLabel(node: JSONContent, meetings?: MeetingLookup): { title: string; minutesNoteId: string | null } {
  const id = typeof node.attrs?.meetingId === 'string' ? node.attrs.meetingId : null;
  const info = id ? meetings?.get(id) : undefined;
  return { title: (info?.title ?? '').replace(/\s+/g, ' ').trim() || (id ? 'Meeting' : 'Meeting (not started)'), minutesNoteId: info?.minutesNoteId ?? null };
}

const calloutLabels: Record<string, string> = { note: 'Note', tip: 'Tip', warning: 'Warning', risk: 'Risk' };
const decisionLabels: Record<string, string> = { decision: 'Decision', conditional: 'Conditional decision', rejected: 'Rejected decision', proposal: 'Proposal', open: 'Open question' };
export const calloutLabel = (node: JSONContent) => calloutLabels[String(node.attrs?.kind)] ?? 'Note';
export const decisionLabel = (node: JSONContent) => decisionLabels[String(node.attrs?.kind)] ?? 'Decision';
const attrText = (node: JSONContent, name: string) => typeof node.attrs?.[name] === 'string' ? node.attrs[name] as string : '';

/** The lead text and the "On condition:" / "Replaces:" lines of a decision, shared by the exports. */
export function decisionLines(node: JSONContent, escape: (value: string) => string = value => value): { label: string; date: string; lines: string[] } {
  const lines = [attrText(node, 'condition') && `On condition: ${escape(attrText(node, 'condition'))}`, attrText(node, 'replaces') && `Replaces: ${escape(attrText(node, 'replaces'))}`].filter(Boolean);
  return { label: decisionLabel(node), date: attrText(node, 'date'), lines };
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
  if (node.type === 'callout') return `${calloutLabel(node)}: ${children.map(child => plainText(child, meetings)).join('\n')}`;
  if (node.type === 'decision') {
    const { label, date, lines } = decisionLines(node);
    return [`${label}${date ? ` (${date})` : ''}: ${children.map(child => plainText(child, meetings)).join('')}`, ...lines].join('\n');
  }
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
