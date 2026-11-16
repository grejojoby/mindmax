import type { JSONContent } from '@tiptap/core';

// Separate block children while keeping adjacent inline text together.
export function plainText(node: JSONContent): string {
  if (node.type === 'text') return node.text || '';
  if (node.type === 'hardBreak') return '\n';
  const children = node.content || [];
  const blockContainer = ['doc', 'bulletList', 'orderedList', 'taskList', 'listItem', 'taskItem', 'blockquote'].includes(node.type || '');
  return children.map(plainText).join(blockContainer ? '\n' : '');
}
