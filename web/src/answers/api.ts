// Client for POST /api/v1/ask (docs/ask-contract.md).
export type Passage = { id: string; noteId: string; shareId?: string; title: string; chunkIndex: number; text: string };
export type Answer = { answer: string; insufficient: boolean; citations: Passage[]; passages: Passage[]; model: string };
export type Selected = { noteId: string; shareId?: string };

export class AskError extends Error {
  status: number; code: string;
  constructor(message: string, status: number, code = '') { super(message); this.status = status; this.code = code; }
}

export async function ask(question: string, sources: Selected[], signal?: AbortSignal, fetcher: typeof fetch = fetch): Promise<Answer> {
  let r: Response;
  try {
    r = await fetcher('/api/v1/ask', { method: 'POST', credentials: 'same-origin', cache: 'no-store', signal,
      headers: { Accept: 'application/json', 'Content-Type': 'application/json', 'X-Mindmax-Request': '1' },
      body: JSON.stringify({ question, sources }) });
  } catch (e) {
    if (signal?.aborted) throw e;
    throw new AskError('Ask AI needs a connection.', 0, 'offline');
  }
  const body: unknown = await r.json().catch(() => null);
  const b = body && typeof body === 'object' ? body as Record<string, unknown> : {};
  if (!r.ok) throw new AskError(typeof b.error === 'string' ? b.error : 'Ask AI could not answer. Try again.', r.status, typeof b.code === 'string' ? b.code : '');
  if (typeof b.answer !== 'string' || typeof b.insufficient !== 'boolean' || !Array.isArray(b.citations)) throw new AskError('Could not read the answer.', 0, 'bad_response');
  return body as Answer;
}

/** Splits an answer into text and [S#] citation markers that refer to the given citations. */
export function answerParts(text: string, citations: Passage[]): ({ text: string } | { cite: Passage })[] {
  const byId = new Map(citations.map(c => [c.id, c]));
  const out: ({ text: string } | { cite: Passage })[] = [];
  let last = 0;
  for (const m of text.matchAll(/\[S(\d{1,3})\]/g)) {
    const c = byId.get('S' + m[1]);
    if (!c) continue;
    if (m.index! > last) out.push({ text: text.slice(last, m.index) });
    out.push({ cite: c });
    last = m.index! + m[0].length;
  }
  if (last < text.length) out.push({ text: text.slice(last) });
  return out;
}
