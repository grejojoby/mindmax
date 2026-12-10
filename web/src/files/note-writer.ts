// TypeScript mirror of the canonical writer in internal/notefile (blocks_write.go,
// inline_write.go, rewrite.go Write), following docs/files-contract.md sections 4-8.
// Both sides are checked against internal/notefile/testdata. File identity, path resolution, and the minimal
// rewrite of an existing file stay in Go.
import type { JSONContent } from '@tiptap/core';
import { escapeLineStart, escapeText, padSpaces, type EscCtx } from './escape.ts';
import { newFrontMatter, type NoteMeta } from './front-matter.ts';

export type { NoteMeta } from './front-matter.ts';

export type WriteOptions = {
  links?: { pathForNote(id: string): string | undefined; titleForNote(id: string): string | undefined };
  meetingFiles?: (meetingId: string) => string;
};

type Mark = NonNullable<JSONContent['marks']>[number];

const calloutNames: Record<string, string> = { note: 'NOTE', tip: 'TIP', warning: 'WARNING', risk: 'CAUTION' };
const decisionNames: Record<string, string> = { decision: 'DECISION', conditional: 'CONDITIONAL', rejected: 'REJECTED', proposal: 'PROPOSAL', open: 'QUESTION' };
// Mark nesting, outermost first (markRank in inline_read.go).
const markRank: Record<string, number> = { link: 0, bold: 1, italic: 2, strike: 3, underline: 4, code: 5 };
const listTypes = ['bulletList', 'orderedList', 'taskList'];

const attrStr = (n: JSONContent, k: string): string => (typeof n.attrs?.[k] === 'string' ? (n.attrs[k] as string) : '');
const attrInt = (n: JSONContent, k: string, def: number): number => {
  const v = n.attrs?.[k];
  return typeof v === 'number' ? Math.trunc(v) : def;
};
const text = (n: JSONContent): string => n.text ?? '';

function prefixLines(s: string, first: string, rest: string): string {
  return s.split('\n').map((l, i) => {
    const p = i === 0 ? first : rest;
    return l === '' ? p.replace(/ +$/, '') : p + l;
  }).join('\n');
}

const isEmptyPara = (n: JSONContent) => n.type === 'paragraph' && !(n.content?.length);
const escField = (s: string) => s.replace(/\\/g, '\\\\').replace(/]/g, '\\]');
const longestRun = (s: string) => Math.max(0, ...Array.from(s.matchAll(/`+/g), m => m[0].length));

function codeSpan(s: string): string {
  const fence = '`'.repeat(longestRun(s) + 1);
  const pad = s.startsWith('`') || s.endsWith('`') || (s.startsWith(' ') && s.endsWith(' ') && s.replace(/^ +| +$/g, '') !== '') ? ' ' : '';
  return fence + pad + s + pad + fence;
}

const escapeDest = (s: string) => s.replace(/[ ()<>]/g, c => ({ ' ': '%20', '(': '%28', ')': '%29', '<': '%3C', '>': '%3E' })[c] as string);

const markKey = (m: Mark) => m.type + (typeof m.attrs?.href === 'string' ? '=' + m.attrs.href : '');
const sameMark = (a: Mark, b: Mark) => a.type === b.type && markKey(a) === markKey(b);

// Marks that continue into the next text node stay open, so marks are opened longest-extent
// first; marks already open keep their place, ties break by markRank, code is innermost.
function orderMarks(input: JSONContent[]): JSONContent[] {
  let prev: Mark[] = [];
  return input.map((n, i) => {
    if (n.type !== 'text') { prev = []; return { ...n }; }
    const marks = n.marks ?? [];
    const has = (m: Mark) => marks.some(x => sameMark(x, m));
    const ext = (m: Mark) => {
      let k = i;
      while (k < input.length && input[k].type === 'text' && (input[k].marks ?? []).some(x => sameMark(x, m))) k++;
      return k - i;
    };
    const cur = prev.filter(has);
    const code = marks.some(m => m.type === 'code');
    const fresh = marks.filter(m => m.type !== 'code' && !cur.some(x => sameMark(x, m)));
    fresh.sort((a, b) => (ext(b) - ext(a)) || ((markRank[a.type] ?? 0) - (markRank[b.type] ?? 0)));
    cur.push(...fresh);
    prev = [...cur];
    if (code) cur.push({ type: 'code' });
    return { ...n, marks: cur };
  });
}

class Writer {
  private opts: WriteOptions;
  constructor(opts: WriteOptions) { this.opts = opts; }

  // Paragraph-level inline content as one Markdown string (lines joined by "\n").
  inline(content: JSONContent[] | undefined, cell: boolean): string {
    let nodes = content ?? [];
    while (nodes.length && nodes[nodes.length - 1].type === 'hardBreak') nodes = nodes.slice(0, -1);
    const pairs = new Set<string>();
    for (const n of nodes) if (n.type === 'text') for (const c of '*_~]') if (text(n).includes(c)) pairs.add(c);
        return this.emit(orderMarks(nodes), 0, { pairs, cell, link: false }).split('\n').map(l => escapeLineStart(padSpaces(l))).join('\n');
  }

  private emit(nodes: JSONContent[], level: number, ctx: EscCtx): string {
    let out = '';
    for (let i = 0; i < nodes.length;) {
      const n = nodes[i];
      // In a table cell "<br/>" is a line break; "<br>" separates the cell's paragraphs (see table()).
      if (n.type === 'hardBreak') { out += ctx.cell ? '<br/>' : '\\\n'; i++; continue; }
      const marks = n.marks ?? [];
      if (marks.length <= level) { out += escapeText(text(n).replace(/\n/g, ' '), ctx); i++; continue; }
      const m = marks[level];
      let j = i + 1;
      while (j < nodes.length && nodes[j].type === 'text' && (nodes[j].marks?.length ?? 0) > level && sameMark(nodes[j].marks![level], m)) j++;
      out += this.wrap(m, nodes.slice(i, j), level, ctx);
      i = j;
    }
    return out;
  }

  private wrap(m: Mark, run: JSONContent[], level: number, ctx: EscCtx): string {
    if (m.type === 'code') {
      const t = run.map(text).join('');
      return codeSpan(ctx.cell ? t.replace(/\|/g, '\\|') : t);
    }
    if (m.type === 'link') return this.link(m, run, level, ctx);
    const inner = this.emit(run, level + 1, ctx);
    const core = inner.replace(/^ +| +$/g, '');
    if (core === '') return inner;
    const at = inner.indexOf(core);
    const lead = inner.slice(0, at), trail = inner.slice(at + core.length);
    const [open, close] = ({ bold: ['**', '**'], italic: ['*', '*'], strike: ['~~', '~~'], underline: ['<u>', '</u>'] } as Record<string, string[]>)[m.type] ?? ['', ''];
    return lead + open + core + close + trail;
  }

  private link(m: Mark, run: JSONContent[], level: number, ctx: EscCtx): string {
    let href = typeof m.attrs?.href === 'string' ? m.attrs.href : '';
    const plain = run.every(n => (n.marks?.length ?? 0) <= level + 1);
    const t = run.map(text).join('');
    const lk = this.opts.links;
    if (href.startsWith('#note=')) {
      let id = href.slice('#note='.length);
      let wiki = false;
      const i = id.indexOf('&form=wiki');
      if (i >= 0) { id = id.slice(0, i); wiki = true; }
      if (wiki && plain && lk && !/[[\]|\n]/.test(t)) {
        const title = lk.titleForNote(id);
        if (title !== undefined && !/[[\]|\n]/.test(title)) return t === title ? `[[${title}]]` : `[[${title}|${t}]]`;
      }
      href = '#note=' + id;
      const p = lk?.pathForNote(id);
      if (p !== undefined) href = escapeDest(p);
    } else {
      href = escapeDest(href);
    }
    return '[' + this.emit(run, level + 1, { ...ctx, link: true }) + '](' + href + ')';
  }

  // Blocks separated by one blank line; empty paragraphs are dropped.
  blocks(nodes: JSONContent[] | undefined): string {
    return (nodes ?? []).filter(n => !isEmptyPara(n)).map(n => this.block(n)).join('\n\n');
  }

  block(n: JSONContent): string {
    const kids = n.content;
    switch (n.type) {
      case 'paragraph': return this.inline(kids, false);
      case 'heading': {
        const h = '#'.repeat(attrInt(n, 'level', 1));
        return kids?.length ? h + ' ' + this.inline(kids, false) : h;
      }
      case 'horizontalRule': return '---';
      case 'markdownSource': return kids?.length ? text(kids[0]) : '';
      case 'codeBlock': return this.codeFence(n);
      case 'bulletList': case 'orderedList': case 'taskList': return this.list(n);
      case 'blockquote': return prefixLines(this.blocks(kids), '> ', '> ');
      case 'callout': return prefixLines('[!' + (calloutNames[attrStr(n, 'kind')] ?? '') + ']\n' + this.blocks(kids), '> ', '> ');
      case 'decision': return this.decision(n);
      case 'toggle': {
        const title = kids?.length ? this.inline(kids[0].content, true).replace(/\n/g, ' ') : '';
        const body = this.blocks(kids?.slice(1));
        return '<details>\n<summary>' + title + '</summary>' + (body ? '\n\n' + body : '') + '\n\n</details>';
      }
      case 'table': return this.table(n);
      case 'meetingBlock': {
        const id = attrStr(n, 'meetingId');
        const f = this.opts.meetingFiles?.(id);
        return '```mindmax-meeting\nid: ' + id + '\n' + (f ? 'files: ' + f + '\n' : '') + '```';
      }
    }
    return '';
  }

  private codeFence(n: JSONContent): string {
    const t = n.content?.length ? text(n.content[0]) : '';
    const fence = '`'.repeat(Math.max(3, longestRun(t) + 1));
    return fence + attrStr(n, 'language') + '\n' + (t !== '' ? t + '\n' : '') + fence;
  }

  private list(n: JSONContent): string {
    let num = attrInt(n, 'start', 1);
    return (n.content ?? []).map(it => {
      let marker = '- ';
      if (n.type === 'orderedList') marker = `${num++}. `;
      else if (n.type === 'taskList') marker = it.attrs?.checked === true ? '- [x] ' : '- [ ] ';
      return this.item(it, marker, n.type === 'taskList');
    }).join('\n');
  }

  private item(it: JSONContent, marker: string, task: boolean): string {
    const kids = it.content ?? [];
    let first = kids.length ? this.inline(kids[0].content, false) : '';
    if (task) {
      const owner = attrStr(it, 'owner'), due = attrStr(it, 'due');
      if (owner) first += ' [owner:: ' + escField(owner) + ']';
      if (due) first += ' [due:: ' + due + ']';
      if (first.startsWith(' ')) first = first.slice(1);
    }
    let s = first;
    for (const c of kids.slice(1)) {
      if (isEmptyPara(c)) continue;
      s += (listTypes.includes(c.type ?? '') ? '\n' : '\n\n') + this.block(c);
    }
    return prefixLines(s, marker, ' '.repeat(marker.length));
  }

  private decision(n: JSONContent): string {
    let head = '[!' + (decisionNames[attrStr(n, 'kind')] ?? '') + ']';
    const date = attrStr(n, 'date');
    if (date) head += ' ' + date;
    let s = head + '\n' + this.inline(n.content, false);
    const f: string[] = [];
    if (attrStr(n, 'condition')) f.push('[condition:: ' + escField(attrStr(n, 'condition')) + ']');
    if (attrStr(n, 'replaces')) f.push('[replaces:: ' + escField(attrStr(n, 'replaces')) + ']');
    if (f.length) s += '\n' + f.join(' ');
    return prefixLines(s, '> ', '> ');
  }

  private table(n: JSONContent): string {
    const lines: string[] = [];
    (n.content ?? []).forEach((row, ri) => {
      // A merged cell keeps later columns aligned by padding with empty cells.
      const cells = (row.content ?? []).flatMap(c => [
        (c.content ?? []).map(p => this.inline(p.content, true).replace(/\n/g, ' ')).join('<br>'),
        ...Array<string>(Math.max(0, attrInt(c, 'colspan', 1) - 1)).fill(''),
      ]);
      lines.push('| ' + cells.join(' | ') + ' |');
      if (ri === 0) lines.push('| ' + cells.map(() => '---').join(' | ') + ' |');
    });
    return lines.join('\n');
  }
}

/** The canonical file for a new note: LF, one blank line between blocks, one final newline. */
export function writeNote(meta: NoteMeta, doc: JSONContent, opts: WriteOptions = {}): string {
  let body = new Writer(opts).blocks(doc.content);
  const fm = newFrontMatter(meta);
  if (body === '') return fm;
  // A leading "---" line would be read as front matter, so the rule is written as "***".
  if (fm === '' && body.startsWith('---\n')) body = '***' + body.slice(3);
  return fm === '' ? body + '\n' : fm + '\n' + body + '\n';
}
