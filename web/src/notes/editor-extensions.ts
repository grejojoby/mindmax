import StarterKit from '@tiptap/starter-kit';
import TaskList from '@tiptap/extension-task-list';
import TaskItem from '@tiptap/extension-task-item';
import UniqueID from '@tiptap/extension-unique-id';
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table';
import type { AnyExtension } from '@tiptap/core';
import { MeetingBlockNode } from './meeting-node.ts';
import { ToggleNode } from './toggle-node.ts';
import { CalloutNode } from './callout-node.ts';
import { DecisionNode } from './decision-node.ts';
import { PlainPaste } from './plain-paste.ts';
import { CodeBlockNode } from './code-block-node.ts';
import { MarkdownSourceNode } from './markdown-source-node.ts';
import { DevLinkChips } from './dev-links.ts';
import { taskItemView } from './task-chips.ts';

export const blocks = ['paragraph', 'heading', 'bulletList', 'orderedList', 'listItem', 'taskList', 'taskItem', 'blockquote', 'codeBlock', 'horizontalRule', 'toggle', 'callout', 'decision', 'markdownSource'];
export const safeLink = (url: string) =>
  !/[\u0000- \u007f]/.test(url) &&
  (!/^(?:\/\/|[a-z][a-z0-9+.-]*:)/i.test(url) || /^(?:https?:|mailto:|tel:)/i.test(url));

/** The note ID in an internal link (`#note=<uuid>`, as written by the Markdown import), or null. */
export const noteLinkTarget = (href: string | null | undefined, origin: string = typeof location === 'undefined' ? '' : location.origin): string | null => {
  let value = href ?? '';
  // A full address of this server (as Copy link writes it) is the same link (review, 30 November 2026).
  if (origin && value.startsWith(origin + '/')) value = value.slice(origin.length + 1);
  const m = /^#note=([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/i.exec(value);
  return m ? m[1].toLowerCase() : null;
};

// A cell holds only paragraphs (no nested tables, lists or headings), matching the
// server validator and the note contract. Cell paragraphs get IDs like any paragraph.
// The stock cells also carry an `align` attribute; the note schema does not include it,
// so it is removed rather than letting the editor emit attributes the server refuses.
function withoutAlign(this: { parent?: () => Record<string, unknown> }) {
  const { align: _align, ...attributes } = this.parent?.() ?? {};
  return attributes;
}
// A task item may carry an owner and a due date (note schema version 3). Both default to
// null, which the editor strips from saved JSON (see withoutEmptyTaskAttrs). The chips at the right end of the
// item (task-chips.ts, D2) set and clear them.
const Task = TaskItem.extend({
  addAttributes() {
    return { ...this.parent?.(), owner: { default: null, rendered: false }, due: { default: null, rendered: false } };
  },
  addNodeView() {
    const stock = this.parent?.();
    return stock ? taskItemView(stock) : null;
  },
});
const Cell = TableCell.extend({ content: 'paragraph+', addAttributes: withoutAlign });
const Header = TableHeader.extend({ content: 'paragraph+', addAttributes: withoutAlign });

/** The editor's node and mark set. `meetingBlock` may be replaced by a node with a view. */
export function buildExtensions(newID: () => string = () => crypto.randomUUID(), meetingBlock: AnyExtension = MeetingBlockNode): AnyExtension[] {
  return [
    StarterKit.configure({
      heading: { levels: [1, 2, 3, 4, 5, 6] },
      codeBlock: false,
      underline: false,
      link: { openOnClick: false, HTMLAttributes: { target: null, rel: null, class: null }, isAllowedUri: safeLink },
    }),
    CodeBlockNode,
    MarkdownSourceNode,
    DevLinkChips,
    TaskList,
    Task.configure({ nested: false }),
    Table.configure({ resizable: false }),
    TableRow,
    Header,
    Cell,
    meetingBlock,
    ToggleNode,
    CalloutNode,
    DecisionNode,
    PlainPaste,
    UniqueID.configure({ types: blocks, generateID: newID }),
  ];
}
