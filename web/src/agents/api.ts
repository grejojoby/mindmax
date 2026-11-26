// Client for /api/v1/agents (docs/agents-contract.md). Responses are validated before use.

export type Step = { tool: string; detail?: string; noteId?: string; result: string };
export type Run = {
  id: string; request: string; contextNoteId: string | null; state: 'running' | 'done' | 'failed' | 'cancelled'; steps: Step[];
  modelCalls: number; toolCalls: number; errorCode?: string; errorMessage?: string; proposalId: string | null; createdAt: string; finishedAt: string | null;
};
export type Operation = {
  id: string; kind: 'create' | 'edit' | 'move'; noteId?: string; title: string; parentId: string | null; parentTitle?: string;
  baseRevision?: number; baseParentId?: string | null; baseParentTitle?: string; before?: string[]; after?: string[];
  sharingLost?: string[]; sharingGained?: string[]; decision?: 'accepted' | 'rejected'; resultNoteId?: string;
};
export type Proposal = {
  id: string; request: string; summary: string; operations: Operation[]; state: 'pending' | 'applied' | 'undone' | 'discarded' | 'expired';
  createdAt: string; expiresAt: string; appliedAt: string | null; canUndo: boolean;
};

export class AgentError extends Error {
  status: number; code: string; stale: string[];
  constructor(message: string, status: number, code = '', stale: string[] = []) { super(message); this.status = status; this.code = code; this.stale = stale; }
}

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): v is string => typeof v === 'string';
const strings = (v: unknown) => v === undefined || (Array.isArray(v) && v.every(str));
const RUN_STATES = ['running', 'done', 'failed', 'cancelled'];
const PROPOSAL_STATES = ['pending', 'applied', 'undone', 'discarded', 'expired'];

export function validRun(v: unknown): v is Run {
  return object(v) && str(v.id) && str(v.request) && RUN_STATES.includes(v.state as string) && Array.isArray(v.steps)
    && v.steps.every(s => object(s) && str(s.tool) && str(s.result)) && typeof v.modelCalls === 'number' && typeof v.toolCalls === 'number'
    && (v.proposalId === null || str(v.proposalId));
}
export function validOperation(v: unknown): v is Operation {
  return object(v) && str(v.id) && ['create', 'edit', 'move'].includes(v.kind as string) && str(v.title)
    && (v.parentId === null || v.parentId === undefined || str(v.parentId)) && strings(v.before) && strings(v.after) && strings(v.sharingLost) && strings(v.sharingGained);
}
export function validProposal(v: unknown): v is Proposal {
  return object(v) && str(v.id) && str(v.request) && str(v.summary) && Array.isArray(v.operations) && v.operations.every(validOperation)
    && PROPOSAL_STATES.includes(v.state as string) && str(v.createdAt) && typeof v.canUndo === 'boolean';
}

async function call(path: string, init: RequestInit = {}): Promise<unknown> {
  const mutating = !!init.method && init.method !== 'GET';
  // Mutating requests are JSON: the session middleware refuses them otherwise.
  const res = await fetch(path, { ...init, credentials: 'same-origin', cache: 'no-store', headers: mutating ? { Accept: 'application/json', 'Content-Type': 'application/json' } : { Accept: 'application/json' } });
  const body: unknown = await res.json().catch(() => null);
  if (!res.ok) {
    const b = object(body) ? body : {};
    throw new AgentError(str(b.error) ? b.error : 'Agents are unavailable. Try again shortly.', res.status, str(b.code) ? b.code : '', Array.isArray(b.stale) ? (b.stale as unknown[]).filter(str) : []);
  }
  return body;
}
const bad = () => new AgentError('Could not read the server response. Please try again.', 0, 'bad_response');
const run = (b: unknown): Run => { if (!object(b) || !validRun(b.run)) throw bad(); return b.run; };
const proposal = (b: unknown): Proposal => { if (!object(b) || !validProposal(b.proposal)) throw bad(); return b.proposal; };
const post = (body: unknown = {}): RequestInit => ({ method: 'POST', body: JSON.stringify(body) });
const base = '/api/v1/agents';

export const agentsApi = (request: typeof call = call) => ({
  async start(text: string, contextNoteId: string | null): Promise<Run> { return run(await request(`${base}/runs`, post({ request: text, contextNoteId }))); },
  async run(id: string): Promise<Run> { return run(await request(`${base}/runs/${id}`)); },
  async cancel(id: string): Promise<Run> { return run(await request(`${base}/runs/${id}/cancel`, post())); },
  async proposals(): Promise<Proposal[]> {
    const b = await request(`${base}/proposals`);
    if (!object(b) || !Array.isArray(b.proposals) || !b.proposals.every(validProposal)) throw bad();
    return b.proposals as Proposal[];
  },
  async proposal(id: string): Promise<Proposal> { return proposal(await request(`${base}/proposals/${id}`)); },
  async apply(id: string, decisions: Record<string, boolean>): Promise<Proposal> { return proposal(await request(`${base}/proposals/${id}/apply`, post({ decisions }))); },
  async discard(id: string): Promise<Proposal> { return proposal(await request(`${base}/proposals/${id}/discard`, post())); },
  async undo(id: string): Promise<Proposal> { return proposal(await request(`${base}/proposals/${id}/undo`, post())); },
});
export type AgentsApi = ReturnType<typeof agentsApi>;
