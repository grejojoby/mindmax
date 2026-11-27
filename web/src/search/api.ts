// Client for GET /api/v1/search (docs/search-contract.md), and the offline fallback over cached notes.
import type { JSONContent } from '@tiptap/core';
import { plainText } from '../notes/plain-text.ts';

export type Source = { chunkIndex: number; text: string; score: number };
export type SearchResult = { noteId: string; title: string; snippet: string; updatedAt: string; shareId?: string; ownerName?: string; match?: 'keyword' | 'meaning' | 'both'; sources?: Source[];
  /** L5: the words were found in this attached file (its text is extracted on the server). */
  file?: string };
export type Meaning = { status: 'used' | 'off' | 'unavailable'; reason?: string };
export type Segment = { text: string; hit: boolean };

export class SearchError extends Error {
  status: number;
  constructor(message: string, status: number) { super(message); this.status = status; }
}

/** Splits a snippet on the server's match markers (\u0002 … \u0003) into plain text segments. */
export function segments(snippet: string): Segment[] {
  const out: Segment[] = [];
  let hit = false, text = '';
  for (const ch of snippet) {
    if (ch === '\u0002' || ch === '\u0003') {
      if (text) out.push({ text, hit });
      text = ''; hit = ch === '\u0002';
    } else text += ch;
  }
  if (text) out.push({ text, hit });
  return out;
}

/** Words as the server splits them: runs of letters, combining marks and digits, lower-cased. */
export function words(q: string): string[] {
  return (q.toLowerCase().match(/[\p{L}\p{M}\p{N}]+/gu) ?? []).slice(0, 8);
}

/** project limits the search (P7.4): "" everything, "none" notes outside every project, or a project id. */
export async function search(q: string, signal?: AbortSignal, fetcher: typeof fetch = fetch, project = ''): Promise<SearchResult[]> {
  return (await searchWith(q, false, signal, fetcher, project)).results;
}

export function searchURL(q: string, meaning: boolean, project = ''): string {
  return `/api/v1/search?q=${encodeURIComponent(q)}&limit=30${meaning ? '&mode=meaning' : ''}${project ? '&project=' + encodeURIComponent(project) : ''}`;
}

/** meaning=true also asks the server to search by meaning (it embeds the query, which uses the embedding budget). */
export async function searchWith(q: string, meaning: boolean, signal?: AbortSignal, fetcher: typeof fetch = fetch, project = ''): Promise<{ results: SearchResult[]; meaning?: Meaning }> {
  let r: Response;
  try {
    r = await fetcher(searchURL(q, meaning, project), { credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' }, signal });
  } catch (e) {
    if (signal?.aborted) throw e;
    throw new SearchError('Search needs a connection.', 0);
  }
  const body: unknown = await r.json().catch(() => null);
  if (!r.ok || !body || typeof body !== 'object' || !Array.isArray((body as { results?: unknown }).results)) {
    const msg = body && typeof body === 'object' && typeof (body as { error?: unknown }).error === 'string' ? (body as { error: string }).error : 'Search is unavailable. Try again.';
    throw new SearchError(msg, r.status);
  }
  return body as { results: SearchResult[]; meaning?: Meaning };
}

type Cached = { note: { id: string; title: string; updatedAt: string; content: JSONContent } };

/** Offline: every word must start a word in the note's title or text (as the server's prefix match). */
export function searchCached(records: Cached[], q: string): SearchResult[] {
  const want = words(q);
  if (!want.length) return [];
  const out: (SearchResult & { score: number })[] = [];
  for (const { note } of records) {
    const title = note.title || '';
    const body = plainText(note.content);
    const titleWords = words(title), bodyWords = (body.toLowerCase().match(/[\p{L}\p{M}\p{N}]+/gu) ?? []);
    const has = (list: string[], w: string) => list.some(x => x.startsWith(w));
    if (!want.every(w => has(titleWords, w) || has(bodyWords, w))) continue;
    const score = want.filter(w => has(titleWords, w)).length;
    const lower = body.toLowerCase();
    const at = Math.max(0, lower.indexOf(want[0]));
    const start = Math.max(0, at - 60);
    const piece = body.slice(start, start + 180).replace(/\s+/g, ' ').trim();
    const marked = want.reduce((s, w) => s.replace(new RegExp(`(${w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'giu'), '\u0002$1\u0003'), piece);
    out.push({ noteId: note.id, title, snippet: (start > 0 ? '… ' : '') + marked, updatedAt: note.updatedAt, score });
  }
  return out.sort((a, b) => b.score - a.score || (b.updatedAt > a.updatedAt ? 1 : -1)).slice(0, 30).map(({ score: _s, ...r }) => r);
}
