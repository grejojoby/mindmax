import type { JSONContent } from '@tiptap/core';
import { diffLines } from '../agents/diff.ts';
import type { Note } from './api.ts';

export type BlockRestore = { from: number; at: number; replace: boolean };
type Change = {
  removed: { index: number; block: JSONContent; restore?: BlockRestore }[];
  added: { index: number; block: JSONContent }[];
};

function ordered(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(ordered);
  if (value === null || typeof value !== 'object') return value;
  return Object.fromEntries(Object.entries(value).sort(([a], [b]) => a.localeCompare(b))
    .map(([key, entry]) => [key, ordered(entry)]));
}

function withoutIDs(block: JSONContent): JSONContent {
  const { id: _id, ...attrs } = block.attrs ?? {};
  const { content, marks, attrs: _attrs, ...rest } = block;
  return {
    ...rest,
    ...(Object.keys(attrs).length ? { attrs } : {}),
    ...(content?.length ? { content: content.map(withoutIDs) } : {}),
    ...(marks?.length ? { marks } : {}),
  };
}

export function historyChanges(earlier: Note, later: Note): Change[] {
  const before = earlier.content.content ?? [];
  const after = later.content.content ?? [];
  const signatures = (blocks: JSONContent[]) => blocks.map(block => JSON.stringify(ordered(withoutIDs(block))));
  const old = signatures(before), next = signatures(after);
  let prefix = 0, suffix = 0;
  while (prefix < old.length && old[prefix] === next[prefix]) prefix++;
  while (suffix < Math.min(old.length, next.length) - prefix &&
         old[old.length - 1 - suffix] === next[next.length - 1 - suffix]) suffix++;
  const lines = diffLines(old.slice(prefix, old.length - suffix), next.slice(prefix, next.length - suffix));
  const liveIDs = new Map(after.flatMap((block, index) => typeof block.attrs?.id === 'string' ? [[block.attrs.id, index] as const] : []));
  const changes: Change[] = [];
  let from = prefix, at = prefix;
  let change: Change = { removed: [], added: [] };
  function finish() {
    if (!change.removed.length && !change.added.length) return;
    for (const item of change.removed) {
      const id = liveIDs.get(item.block.attrs?.id);
      const replacement = change.removed.length === 1 && change.added.length === 1 &&
        change.added[0].block.type === item.block.type ? change.added[0].index : undefined;
      if (id !== undefined && old[item.index] === next[id]) continue;
      item.restore = { from: item.index, at: id ?? replacement ?? at, replace: id !== undefined || replacement !== undefined };
    }
    changes.push(change);
    change = { removed: [], added: [] };
  }
  for (const line of lines) {
    if (line.kind === 'same') {
      finish();
      from++;
      at++;
    } else if (line.kind === 'removed') {
      change.removed.push({ index: from, block: before[from++] });
    } else {
      change.added.push({ index: at, block: after[at++] });
    }
  }
  finish();
  return changes;
}

export function describeBlock(block: JSONContent): string {
  if (block.type === 'hardBreak') return '\n';
  if (block.type === 'text') {
    let text = block.text ?? '';
    for (const mark of block.marks ?? []) {
      if (mark.type === 'link') text = `[${text}](${mark.attrs?.href ?? ''})`;
      else text = `[${mark.type}] ${text}`;
    }
    return text;
  }
  const inline = ['paragraph', 'heading', 'decision', 'codeBlock', 'markdownSource'].includes(block.type ?? '');
  const text = (block.content ?? []).map(describeBlock).join(inline ? '' : '\n');
  if (block.type === 'paragraph') return text || 'Empty paragraph';
  if (block.type === 'heading') return `Heading ${block.attrs?.level ?? 1} · ${text}`;
  if (block.type === 'taskItem') return `${block.attrs?.checked ? 'Completed task' : 'Open task'} · ${text}`;
  const type = (block.type ?? 'Block').replace(/([a-z])([A-Z])/g, '$1 $2');
  const details = [block.attrs?.kind, block.attrs?.language, block.attrs?.due, block.attrs?.owner].filter(Boolean).join(' · ');
  return [type[0]?.toUpperCase() + type.slice(1), details, text].filter(Boolean).join(' · ');
}
