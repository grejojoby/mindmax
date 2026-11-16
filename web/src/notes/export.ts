import type { JSONContent } from '@tiptap/core';
import type { Note } from './api';
import { plainText } from './plain-text.ts';

export type ExportFormat = 'json' | 'markdown' | 'text';
const extensions: Record<ExportFormat, string> = { json: 'json', markdown: 'md', text: 'txt' };
const mimeTypes: Record<ExportFormat, string> = { json: 'application/json', markdown: 'text/markdown', text: 'text/plain' };

function escapeText(value: string): string {
  return value.replace(/&/g, '&amp;').replace(/[\\`*{}\[\]()#+\-.!_>|~<]/g, '\\$&');
}

function backtickFence(value: string, minimum: number): string {
  return '`'.repeat(Math.max(minimum, ...Array.from(value.matchAll(/`+/g), match => match[0].length + 1)));
}

// Group shared marks before wrapping, avoiding ambiguous adjacent delimiter runs.
const markOrder = ['link', 'strike', 'bold', 'italic', 'code'];
function inlineNodes(nodes: JSONContent[], depth = 0): string {
  if (depth === markOrder.length) return nodes.map(node =>
    node.type === 'hardBreak' ? '  \n' : escapeText(node.text || '')).join('');
  const type = markOrder[depth];
  let result = '';
  for (let index = 0; index < nodes.length;) {
    const mark = nodes[index].marks?.find(candidate => candidate.type === type);
    let end = index + 1;
    const key = JSON.stringify(mark?.attrs || {});
    while (end < nodes.length) {
      const next = nodes[end].marks?.find(candidate => candidate.type === type);
      if (!!mark !== !!next || JSON.stringify(next?.attrs || {}) !== key) break;
      end++;
    }
    const group = nodes.slice(index, end);
    let value = inlineNodes(group, depth + 1);
    if (mark) {
      if (type === 'code') {
        const raw = group.map(node => node.text || '').join('');
        const fence = backtickFence(raw, 1);
        const pad = raw.startsWith('`') || raw.endsWith('`') || (/^ .* $/.test(raw) && /[^ ]/.test(raw)) ? ' ' : '';
        value = `${fence}${pad}${raw}${pad}${fence}`;
      } else if (type === 'link' && typeof mark.attrs?.href === 'string') {
        const destination = mark.attrs.href.replace(/[\s<>\\()\u0000-\u001f\u007f]/g,
          character => encodeURIComponent(character).replace(/[()]/g, bracket => '%' + bracket.charCodeAt(0).toString(16).toUpperCase()));
        value = `[${value}](<${destination}>)`;
      } else if (type !== 'link') {
        const delimiter = type === 'bold' ? '**' : type === 'italic' ? '*' : '~~';
        value = value.replace(/^(\s*)([\s\S]*?)(\s*)$/, (_, before, body, after) =>
          body ? `${before}${delimiter}${body}${delimiter}${after}` : before + after);
      }
    }
    result += value;
    index = end;
  }
  return result;
}

function inline(node: JSONContent): string {
  return inlineNodes(node.type === 'text' || node.type === 'hardBreak' ? [node] : node.content || []);
}

function list(node: JSONContent): string {
  const start = Number.isSafeInteger(node.attrs?.start) ? Number(node.attrs?.start) : 1;
  return (node.content || []).map((item, index) => {
    const prefix = node.type === 'orderedList' ? `${start + index}. `
      : node.type === 'taskList' ? `- [${item.attrs?.checked ? 'x' : ' '}] ` : '- ';
    const indent = ' '.repeat(node.type === 'taskList' ? 2 : prefix.length);
    let body = '';
    (item.content || []).forEach((child, childIndex) => {
      const nested = ['bulletList', 'orderedList', 'taskList'].includes(child.type || '');
      body += (childIndex ? (nested ? '\n' : '\n\n') : '') + block(child);
    });
    return prefix + body.replace(/\n/g, `\n${indent}`).replace(/^ +$/gm, '');
  }).join('\n');
}

function block(node: JSONContent): string {
  const children = node.content || [];
  switch (node.type) {
    case 'paragraph': return inline(node);
    case 'heading': return '#'.repeat(Math.min(3, Math.max(1, Number(node.attrs?.level) || 1))) + ' ' + inline(node);
    case 'bulletList': case 'orderedList': case 'taskList': return list(node);
    case 'blockquote': return children.map(block).join('\n\n').split('\n').map(line => line ? `> ${line}` : '>').join('\n');
    case 'horizontalRule': return '---';
    case 'codeBlock': {
      const value = plainText(node);
      const fence = backtickFence(value, 3);
      const language = typeof node.attrs?.language === 'string' ? node.attrs.language.replace(/[^\w+#.-]/g, '') : '';
      return `${fence}${language}\n${value}${value.endsWith('\n') ? '' : '\n'}${fence}`;
    }
    case 'text': case 'hardBreak': return inline(node);
    default: return children.map(block).join('\n\n');
  }
}

export function markdown(content: JSONContent): string {
  return block(content);
}

export function serializeNote(note: Note, format: ExportFormat): string {
  if (format === 'json') return JSON.stringify(note, null, 2);
  if (format === 'text') return `${note.title}\n\n${plainText(note.content)}`;
  return `# ${escapeText(note.title.replace(/[\r\n]+/g, ' '))}\n\n${markdown(note.content)}\n`;
}

export function exportFilename(title: string, format: ExportFormat): string {
  const base = title.replace(/[<>:"/\\|?*\u0000-\u001f\u007f]+/g, '-').replace(/^[.\s-]+|[.\s-]+$/g, '').slice(0, 120).replace(/[.\s-]+$/g, '') || 'untitled';
  return `${base}.${extensions[format]}`;
}

export function downloadNote(note: Note, format: ExportFormat = 'json'): void {
  const url = URL.createObjectURL(new Blob([serializeNote(note, format)], { type: `${mimeTypes[format]};charset=utf-8` }));
  const anchor = document.createElement('a');
  try {
    anchor.href = url;
    anchor.download = exportFilename(note.title, format);
    document.body.append(anchor);
    anchor.click();
  } finally {
    anchor.remove();
    // Let the browser consume the URL before releasing the backing blob.
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}
