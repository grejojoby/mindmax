import type { Note } from './api';
import { fileName } from '../files/names.ts';
import { writeNote } from '../files/note-writer.ts';
import { plainText, type MeetingLookup } from './plain-text.ts';

export type ExportFormat = 'json' | 'markdown' | 'text';
const extensions: Record<ExportFormat, string> = { json: 'json', markdown: 'md', text: 'txt' };
const mimeTypes: Record<ExportFormat, string> = { json: 'application/json', markdown: 'text/markdown', text: 'text/plain' };

export function serializeNote(note: Note, format: ExportFormat, meetings?: MeetingLookup): string {
  if (format === 'json') return JSON.stringify(note, null, 2);
  if (format === 'text') return `${note.title}\n\n${plainText(note.content, meetings)}`;
  // The file name carries the title; front matter holds it only when the name cannot.
  const { needsTitle } = fileName(note.title);
  return writeNote({ id: note.id, ...(needsTitle && { title: note.title }) }, note.content);
}

export function exportFilename(title: string, format: ExportFormat): string {
  if (format === 'markdown') return `${fileName(title).name}.md`;
  const base = title.replace(/[<>:"/\\|?*\u0000-\u001f\u007f]+/g, '-').replace(/^[.\s-]+|[.\s-]+$/g, '').slice(0, 120).replace(/[.\s-]+$/g, '') || 'untitled';
  return `${base}.${extensions[format]}`;
}

export function downloadNote(note: Note, format: ExportFormat = 'json', meetings?: MeetingLookup): void {
  const url = URL.createObjectURL(new Blob([serializeNote(note, format, meetings)], { type: `${mimeTypes[format]};charset=utf-8` }));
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
