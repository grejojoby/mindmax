// Client for GET /api/v1/decisions (docs/decisions-contract.md). Read only: a decision lives in its note or meeting.

export type DecisionKind = 'decision' | 'conditional' | 'rejected' | 'proposal' | 'open';
export type Decision = {
  id: string; kind: DecisionKind; text: string; condition: string | null; replaces: string | null; date: string;
  source: { type: 'note' | 'meeting'; noteId: string; noteTitle: string; meetingId?: string; meetingTitle?: string };
  replacedBy: { id: string; text: string; date: string } | null;
  alsoInMinutes: boolean;
};
export type Query = { kinds: DecisionKind[]; project: string; from: string; to: string };

export class DecisionError extends Error {
  status: number; code: string;
  constructor(message: string, status: number, code = '') { super(message); this.status = status; this.code = code; }
}

export const KINDS: { value: DecisionKind; label: string }[] = [
  { value: 'decision', label: 'Decision' }, { value: 'conditional', label: 'Conditional' }, { value: 'rejected', label: 'Rejected' },
  { value: 'proposal', label: 'Proposal' }, { value: 'open', label: 'Open' },
];

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): v is string => typeof v === 'string';
const optional = (v: unknown) => v === null || v === undefined || str(v);

export function parseDecision(v: unknown): Decision | null {
  if (!object(v) || !str(v.id) || !KINDS.some(k => k.value === v.kind) || !str(v.text) || !str(v.date) || !optional(v.condition) || !optional(v.replaces)) return null;
  const s = v.source;
  if (!object(s) || (s.type !== 'note' && s.type !== 'meeting') || !str(s.noteId) || !str(s.noteTitle)) return null;
  const r = v.replacedBy;
  if (r != null && (!object(r) || !str(r.id) || !str(r.text) || !str(r.date))) return null;
  return {
    id: v.id, kind: v.kind as DecisionKind, text: v.text, condition: (v.condition as string | null) ?? null, replaces: (v.replaces as string | null) ?? null, date: v.date,
    source: { type: s.type, noteId: s.noteId, noteTitle: s.noteTitle, ...(str(s.meetingId) ? { meetingId: s.meetingId } : {}), ...(str(s.meetingTitle) ? { meetingTitle: s.meetingTitle } : {}) },
    replacedBy: r ? { id: (r as Record<string, string>).id, text: (r as Record<string, string>).text, date: (r as Record<string, string>).date } : null,
    alsoInMinutes: v.alsoInMinutes === true,
  };
}

const bad = () => new DecisionError('Could not read the server response. Please try again.', 0, 'bad_response');

export function decisionsApi(fetcher: typeof fetch = fetch) {
  return {
    async list(q: Query, signal?: AbortSignal): Promise<{ decisions: Decision[]; truncated: boolean }> {
      const params = new URLSearchParams();
      if (q.kinds.length) params.set('kind', q.kinds.join(','));
      if (q.project) params.set('project', q.project);
      if (q.from) params.set('from', q.from);
      if (q.to) params.set('to', q.to);
      const timeout = new AbortController();
      const timer = setTimeout(() => timeout.abort(), 30_000);
      try {
        const qs = params.toString();
        const response = await fetcher('/api/v1/decisions' + (qs ? '?' + qs : ''), { headers: { Accept: 'application/json' }, credentials: 'same-origin', cache: 'no-store', signal: signal ? AbortSignal.any([signal, timeout.signal]) : timeout.signal });
        const body: unknown = await response.json().catch(() => null);
        if (!response.ok) {
          const b = object(body) ? body : {};
          throw new DecisionError(str(b.error) ? b.error : 'Something went wrong. Please try again.', response.status, str(b.code) ? b.code : '');
        }
        if (!object(body) || !Array.isArray(body.decisions)) throw bad();
        const rows = body.decisions.map(parseDecision);
        if (rows.some(r => r === null)) throw bad();
        return { decisions: rows as Decision[], truncated: body.truncated === true };
      } finally { clearTimeout(timer); }
    },
  };
}
export type DecisionsApi = ReturnType<typeof decisionsApi>;
