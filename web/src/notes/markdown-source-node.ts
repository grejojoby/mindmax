import { Node, mergeAttributes } from '@tiptap/core';

// Markdown that Mindmax cannot represent (note schema version 6, docs/files-contract.md section 9): raw HTML,
// footnote definitions, math blocks, embeds. It holds plain text only, no marks, and is saved exactly as written.
// The editor shows it as editable source; the file reader creates it, and nothing in the editor inserts one.
export const MarkdownSourceNode = Node.create({
  name: 'markdownSource',
  group: 'block',
  content: 'text*',
  marks: '',
  code: true,
  defining: true,
  whitespace: 'pre',
  parseHTML() { return [{ tag: 'pre[data-markdown-source]', preserveWhitespace: 'full' }]; },
  renderHTML({ HTMLAttributes }) {
    return ['pre', mergeAttributes(HTMLAttributes, { 'data-markdown-source': '', class: 'note-markdown-source' }), ['code', 0]];
  },
});
