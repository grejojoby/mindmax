export const slashCommands = [
  { id: 'text', label: 'Text', detail: 'Plain paragraph', icon: 'T', keywords: 'paragraph normal' },
  { id: 'h1', label: 'Heading 1', detail: 'Large section heading', icon: 'H₁', keywords: 'h1 title' },
  { id: 'h2', label: 'Heading 2', detail: 'Medium section heading', icon: 'H₂', keywords: 'h2 subtitle' },
  { id: 'h3', label: 'Heading 3', detail: 'Small section heading', icon: 'H₃', keywords: 'h3 subtitle' },
  { id: 'bullet', label: 'Bullet list', detail: 'Unordered list', icon: '•', keywords: 'bullets unordered' },
  { id: 'ordered', label: 'Numbered list', detail: 'Ordered list', icon: '1.', keywords: 'numbers ordered' },
  { id: 'task', label: 'Checklist', detail: 'Tasks to check off', icon: '☑', keywords: 'todo task check list' },
  { id: 'quote', label: 'Quote', detail: 'Set a passage apart', icon: '“', keywords: 'blockquote' },
  { id: 'codeBlock', label: 'Code block', detail: 'A block of code', icon: '{}', keywords: 'pre fenced' },
  { id: 'divider', label: 'Divider', detail: 'Horizontal rule', icon: '—', keywords: 'line separator horizontal' },
  { id: 'noteLink', label: 'Link to note', detail: 'Link another note (or type [[)', icon: '↗', keywords: 'page reference mention note link' },
  { id: 'toggle', label: 'Toggle', detail: 'A title with content that folds away', icon: '▸', keywords: 'collapse fold details expand' },
  { id: 'callout', label: 'Callout', detail: 'A note, tip, warning or risk', icon: 'ℹ', keywords: 'admonition aside' },
  { id: 'note', label: 'Note callout', detail: 'A highlighted note', icon: 'ℹ', keywords: 'callout info' },
  { id: 'tip', label: 'Tip callout', detail: 'A highlighted tip', icon: '✦', keywords: 'callout hint' },
  { id: 'warning', label: 'Warning callout', detail: 'A highlighted warning', icon: '!', keywords: 'callout caution' },
  { id: 'risk', label: 'Risk callout', detail: 'A highlighted risk', icon: '▲', keywords: 'callout danger' },
  { id: 'decision', label: 'Decision', detail: 'Record what was decided', icon: '✓', keywords: 'decide agreed adr' },
  { id: 'table', label: 'Table', detail: 'Rows and columns of text', icon: '▦', keywords: 'grid rows columns' },
  { id: 'template', label: 'Template', detail: 'Insert one of your templates', icon: '⎘', keywords: 'insert outline boilerplate' },
  { id: 'meeting', label: 'Meeting', detail: 'Record or upload a conversation', icon: '●', keywords: 'record audio minutes transcript' },
  { id: 'bold', label: 'Bold', detail: 'Type bold text', icon: 'B', keywords: 'strong' },
  { id: 'italic', label: 'Italic', detail: 'Type italic text', icon: 'I', keywords: 'emphasis' },
  { id: 'strike', label: 'Strikethrough', detail: 'Type crossed-out text', icon: 'S', keywords: 'strike delete' },
  { id: 'code', label: 'Inline code', detail: 'Type inline code', icon: '<>', keywords: 'monospace' },
  { id: 'link', label: 'Link', detail: 'Add a web address', icon: '↗', keywords: 'url hyperlink' },
] as const;
export type SlashCommand = typeof slashCommands[number];

// Only inspect the current textblock up to the cursor, never text across blocks.
export function matchSlash(before: string): { offset: number; query: string } | null {
  const match = /(?:^|\s)\/([^/\n\r]*)$/.exec(before);
  if (!match || /^\s/.test(match[1]) || match[1].length > 40) return null;
  return { offset: before.length - match[1].length - 1, query: match[1] };
}

export function filterCommands(query: string): readonly SlashCommand[] {
  const words = query.trim().toLowerCase().split(/\s+/);
  return slashCommands.filter(command => words.every(word =>
    `${command.label} ${command.keywords}`.toLowerCase().includes(word)));
}

export function menuPosition(
  caret: { left: number; top: number; bottom: number },
  viewportWidth: number, viewportHeight: number, width: number, height: number,
) {
  const gap = 6, edge = 12;
  const below = caret.bottom + gap;
  const top = below + height <= viewportHeight - edge ? below : caret.top - height - gap;
  return {
    left: Math.max(edge, Math.min(caret.left, viewportWidth - width - edge)),
    top: Math.max(edge, Math.min(top, viewportHeight - height - edge)),
  };
}
