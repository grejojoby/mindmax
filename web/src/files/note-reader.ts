// Clipboard-facing reader for the F1 Markdown format. Its input is document
// text, with no workspace path, attachment access or note identity.
import MarkdownIt from 'markdown-it';
import type Token from 'markdown-it/lib/token.mjs';
import type { JSONContent } from '@tiptap/core';
import { validTaskDue, validTaskOwner } from '../notes/schema-version.ts';

export const safeLink = (url: string) =>
  !/[\u0000- \u007f]/.test(url) &&
  (!/^(?:\/\/|[a-z][a-z0-9+.-]*:)/i.test(url) || /^(?:https?:|mailto:|tel:)/i.test(url));

const parserOptions = { html: true, maxNesting: 12 };
const markdown = new MarkdownIt(parserOptions);
markdown.validateLink = value => {
  if (!value || !safeLink(value) || /[\\\p{Cc}]|%(?![a-f0-9]{2})/iu.test(value) || new TextEncoder().encode(value).length > 4096) return false;
  if (/^https?:/i.test(value)) {
    if (!/^https?:\/\/[^/]/i.test(value)) return false;
    try { const url = new URL(value); return !!url.host && !url.username && !url.password; }
    catch { return false; }
  }
  return !/^(?:mailto|tel):$/i.test(value);
};

// Keep clipboard-only source as whole blocks. Markdown-it otherwise treats a
// footnote definition as a link reference, or splits raw blocks at blank lines.
markdown.block.ruler.before('reference', 'mindmax_source', (state, start, end, silent) => {
  if (state.parentType !== 'root' || state.sCount[start] >= 4) return false;
  const line = (i: number) => state.src.slice(state.bMarks[i], state.eMarks[i]);
  const first = line(start).trim();
  let stop = start + 1;
  let toggle: { title: string; body: string } | undefined;
  if (/^<details(?: open)?>$/i.test(first)) {
    const summary = /^<summary>(.*)<\/summary>$/i.exec(line(stop)?.trim() ?? '');
    if (!summary || stop + 1 >= end || !state.isEmpty(stop + 1)) return false;
    stop += 2;
    while (stop < end && line(stop).trim() !== '</details>') stop++;
    if (stop >= end || !state.isEmpty(stop - 1)) return false;
    toggle = { title: summary[1], body: state.getLines(start + 3, stop, 0, false) };
    stop++;
  } else if (first === '$$' || first.startsWith('%%')) {
    const delimiter = first === '$$' ? '$$' : '%%';
    if (!first.slice(delimiter.length).endsWith(delimiter)) {
      while (stop < end && !line(stop).trimEnd().endsWith(delimiter)) stop++;
      if (stop < end) stop++;
    }
  } else if (/^\[\^[^\]]+\]:/.test(first)) {
    while (stop < end && /^ {2,}\S/.test(line(stop))) stop++;
  } else return false;
  if (silent) return true;
  const token = state.push(toggle ? 'mindmax_toggle' : 'mindmax_source', '', 0);
  token.map = [start, stop];
  token.content = state.getLines(start, stop, 0, false);
  token.meta = toggle;
  state.line = stop;
  return true;
});
type Mark = NonNullable<JSONContent['marks']>[number];
type Block = { token: Token; children: Block[] };
const markNames: Record<string, string> = { em: 'italic', strong: 'bold', s: 'strike' };
const callouts: Record<string, string> = { NOTE: 'note', TIP: 'tip', WARNING: 'warning', IMPORTANT: 'warning', RISK: 'risk', CAUTION: 'risk' };
const decisions: Record<string, string> = { DECISION: 'decision', CONDITIONAL: 'conditional', REJECTED: 'rejected', PROPOSAL: 'proposal', QUESTION: 'open' };
const unsupported = new Error('Unsupported Markdown block');
const paragraph = (content: JSONContent[] = []): JSONContent => ({ type: 'paragraph', ...(content.length ? { content } : {}) });
const source = (text: string): JSONContent => ({ type: 'markdownSource', ...(text ? { content: [{ type: 'text', text }] } : {}) });

function tree(tokens: Token[]): Block[] {
  const root: Block[] = [];
  const stack = [root];
  for (const token of tokens) {
    if (token.nesting === -1) { stack.pop(); continue; }
    const node: Block = { token, children: [] };
    stack[stack.length - 1].push(node);
    if (token.nesting === 1) stack.push(node.children);
  }
  return root;
}

function inline(tokens: Token[], tableCell = false): JSONContent[][] {
  const paragraphs: JSONContent[][] = [[]];
  let nodes = paragraphs[0];
  let marks: Mark[] = [];
  function text(value: string, extra: Mark[] = []) {
    if (!value) return;
    const active = [...marks, ...extra];
    const last = nodes.at(-1);
    if (last?.type === 'text' && JSON.stringify(last.marks ?? []) === JSON.stringify(active)) last.text += value;
    else nodes.push({ type: 'text', text: value, ...(active.length ? { marks: active } : {}) });
  }
  for (const t of tokens) {
    switch (t.type) {
      case 'text':
        if (t.content.includes('![[')) throw unsupported;
        text(t.content);
        break;
      case 'code_inline': text(t.content, [{ type: 'code' }]); break;
      case 'softbreak': text(' '); break;
      case 'hardbreak': nodes.push({ type: 'hardBreak' }); break;
      case 'html_inline':
        if (/^<u>$/i.test(t.content)) marks = [...marks.filter(m => m.type !== 'underline'), { type: 'underline' }];
        else if (/^<\/u>$/i.test(t.content)) marks = marks.filter(m => m.type !== 'underline');
        else if (tableCell && /^<br\s*\/>$/i.test(t.content)) nodes.push({ type: 'hardBreak' });
        else if (tableCell && /^<br>$/i.test(t.content)) { nodes = []; paragraphs.push(nodes); }
        else throw unsupported;
        break;
      default: {
        const name = t.type.split('_')[0];
        const type = name === 'link' ? 'link' : markNames[name];
        if (!type) throw unsupported;
        if (t.nesting === 1) {
          const href = t.attrGet('href');
          const mark = type === 'link' && href && safeLink(href) ? { type, attrs: { href } } : { type };
          if (type === 'link' && !mark.attrs) throw unsupported;
          marks = [...marks, mark];
        } else {
          for (let at = marks.length - 1; at >= 0; at--) {
            if (marks[at].type === type) { marks = [...marks.slice(0, at), ...marks.slice(at + 1)]; break; }
          }
        }
      }
    }
  }
  return paragraphs;
}

/** Inline formatting for table cells entered with the pipe-row shortcut. */
export function readMarkdownInline(text: string): JSONContent[] {
  try { return inline(markdown.parseInline(text, {})[0].children ?? [])[0]; }
  catch (reason) {
    if (reason !== unsupported) throw reason;
    return text ? [{ type: 'text', text }] : [];
  }
}

function list(node: Block): JSONContent[] {
  const ordered = node.token.type === 'ordered_list_open';
  const groups: JSONContent[] = [];
  for (const item of node.children) {
    const first = item.children[0]?.children[0]?.token;
    const task = !ordered && first?.type === 'inline' && /^\[([ xX])\](?:[ \t]+|$)/.exec(first.content);
    let child: JSONContent;
    if (task) {
      let body = first!.content.slice(task[0].length);
      const attrs: Record<string, unknown> = { checked: task[1] !== ' ' };
      for (;;) {
        const field = /[ \t]+\[(owner|due)::\s*((?:\\.|[^\\\]])*)\]$/.exec(body.split('\n')[0]);
        if (!field) break;
        const key = field[1], value = field[2].replace(/\\([\\\]])/g, '$1').trim();
        if (attrs[key] !== undefined || !(key === 'owner' ? validTaskOwner(value) : validTaskDue(value))) break;
        attrs[key] = value;
        body = body.slice(0, field.index) + body.slice(field.index + field[0].length);
      }
      const rest = item.children.slice(1).flatMap(block => readBlock(block));
      if (rest.some(block => block.type !== 'paragraph')) throw unsupported;
      child = { type: 'taskItem', attrs, content: [paragraph(readMarkdownInline(body)), ...rest] };
    } else {
      const content = item.children.flatMap(block => readBlock(block));
      if (content[0]?.type !== 'paragraph') content.unshift(paragraph());
      child = { type: 'listItem', content };
    }
    const type = task ? 'taskList' : ordered ? 'orderedList' : 'bulletList';
    if (groups.at(-1)?.type === type) groups.at(-1)!.content!.push(child);
    else {
      const start = Number(node.token.attrGet('start') ?? 1);
      groups.push({ type, ...(ordered ? { attrs: { start: Math.max(1, start) } } : {}), content: [child] });
    }
  }
  return groups;
}

function quote(node: Block): JSONContent {
  const head = node.children[0]?.children[0]?.token;
  const marker = head?.type === 'inline' && /^\[!([a-z]+)\][+-]?(?:[ \t]+([^\n]+))?(?:\n|$)/i.exec(head.content);
  const kind = marker && marker[1].toUpperCase();
  if (kind && (callouts[kind] || decisions[kind])) {
    const body = head!.content.slice(marker[0].length);
    const rest = node.children.slice(1).flatMap(block => readBlock(block));
    if (callouts[kind]) {
      if (rest.some(b => !['paragraph', 'bulletList', 'orderedList', 'taskList'].includes(b.type ?? ''))) throw unsupported;
      const lead = [marker[2], body].filter(Boolean).join('\n');
      if (lead || rest[0]?.type !== 'paragraph') rest.unshift(paragraph(readMarkdownInline(lead)));
      return { type: 'callout', attrs: { kind: callouts[kind] }, content: rest };
    }
    if (rest.length || (marker[2] && !validTaskDue(marker[2]))) throw unsupported;
    const [text, ...fields] = body.split('\n');
    const attrs: Record<string, string> = { kind: decisions[kind] };
    if (marker[2]) attrs.date = marker[2];
    const fieldText = fields.join(' ');
    const parts = [...fieldText.matchAll(/\[(condition|replaces)::\s*((?:\\.|[^\\\]])*)\]/g)];
    if (parts.map(p => p[0]).join(' ') !== fieldText) throw unsupported;
    for (const [, key, escaped] of parts) {
      const value = escaped.replace(/\\([\\\]])/g, '$1').trim();
      if (!value || Array.from(value).length > 500 || /[\p{Cc}]/u.test(value)) throw unsupported;
      attrs[key] = value;
    }
    return { type: 'decision', attrs, content: readMarkdownInline(text) };
  }
  const content = node.children.flatMap(block => readBlock(block));
  return { type: 'blockquote', content: content.length ? content : [paragraph()] };
}

function table(node: Block): JSONContent {
  const rows = node.children.flatMap(section => section.children);
  const width = rows[0]?.children.length ?? 0;
  if (width > 8 || !width || rows.length > 5000) throw unsupported;
  return {
    type: 'table', content: rows.map(row => ({
      type: 'tableRow', content: row.children.map(cell => ({
        type: cell.token.tag === 'th' ? 'tableHeader' : 'tableCell',
        content: inline(cell.children[0]?.token.children ?? [], true).map(paragraph),
      })),
    })),
  };
}

function readBlock(node: Block, depth = 0): JSONContent[] {
  const t = node.token;
  switch (t.type) {
    case 'paragraph_open': case 'heading_open': {
      const content = inline(node.children[0]?.token.children ?? [])[0];
      return [t.type === 'paragraph_open' ? paragraph(content) : { type: 'heading', attrs: { level: Number(t.tag[1]) }, content }];
    }
    case 'hr': return [{ type: 'horizontalRule' }];
    case 'mindmax_source': return [source(t.content)];
    case 'mindmax_toggle':
      if (depth >= 8) throw unsupported;
      return [{ type: 'toggle', content: [paragraph(readMarkdownInline(t.meta.title)), ...readMarkdown(t.meta.body, depth + 1)] }];
    case 'fence': case 'code_block': {
      const language = t.info.trim().split(/\s/u)[0] || null;
      if (language === 'mindmax-meeting' || (language && new TextEncoder().encode(language).length > 100)) throw unsupported;
      const text = t.content.replace(/\n$/, '');
      return [{ type: 'codeBlock', attrs: { language }, ...(text ? { content: [{ type: 'text', text }] } : {}) }];
    }
    case 'bullet_list_open': case 'ordered_list_open': return list(node);
    case 'blockquote_open': return [quote(node)];
    case 'table_open': return [table(node)];
    default: throw unsupported;
  }
}

export function readMarkdown(text: string, depth = 0): JSONContent[] {
  const lines = text.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n').split('\n');
  const closing = lines[0] === '---' ? lines.findIndex((line, i) => i > 0 && line === '---') : -1;
  const output = closing > 0 ? [source(lines.slice(0, closing + 1).join('\n'))] : [];
  const body = lines.slice(closing + 1);
  const blocks = tree(markdown.parse(body.join('\n'), {}));
  for (const block of blocks) {
    const map = block.token.map;
    try {
      if (block.token.type === 'paragraph_open' && /^\s*(?:\$\$|%%|\[\^[^\]]+\]:)/.test(block.children[0]?.token.content ?? '')) throw unsupported;
      output.push(...readBlock(block, depth));
    } catch (reason) {
      if (reason !== unsupported) throw reason;
      if (map) output.push(source(body.slice(map[0], map[1]).join('\n')));
    }
  }
  return output;
}

export function hasMarkdown(blocks: JSONContent[]): boolean {
  return blocks.some(block => block.type !== 'paragraph' || block.content?.some(node => node.type !== 'text' || node.marks?.length));
}
