import { useCallback, useEffect, useRef, useState } from 'react';
import { AgentError, agentsApi, type AgentsApi, type Operation, type Proposal, type Run } from './api.ts';
import { diffLines, stepText } from './diff.ts';
import { meetingsApi, textModel, textReady, type Settings } from '../meetings/api.ts';
import './agents.css';

const STATE_LABEL: Record<Proposal['state'], string> = { pending: 'Waiting for review', applied: 'Applied', undone: 'Undone', discarded: 'Discarded', expired: 'Expired' };
const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });

/** The Agent area (docs/design/agents-storyboard.md): request, progress, review, apply and undo. */
export function AgentView({ api: given, loadSettings, context, clearContext, openNote, openSettings, active, onChanged }: {
  api?: AgentsApi; loadSettings?: () => Promise<Settings>; context: { id: string; title: string } | null; clearContext: () => void; onChanged?: () => void;
  openNote: (id: string) => void; openSettings: () => void; active: boolean;
}) {
  const api = useRef(given ?? agentsApi()).current;
  const [settings, setSettings] = useState<Settings | null>(null);
  useEffect(() => { if (active) (loadSettings ?? (() => meetingsApi().settings()))().then(setSettings, () => {}); }, [active, loadSettings]);
  const [request, setRequest] = useState('');
  const [run, setRun] = useState<Run | null>(null);
  const [proposal, setProposal] = useState<Proposal | null>(null);
  const [decisions, setDecisions] = useState<Record<string, boolean>>({});
  const [stale, setStale] = useState<string[]>([]);
  const [history, setHistory] = useState<Proposal[]>([]);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);

  const refreshHistory = useCallback(() => { api.proposals().then(setHistory, () => {}); }, [api]);
  useEffect(() => { if (active) refreshHistory(); }, [active, refreshHistory]);

  // Poll a running run once a second; open its proposal when it finishes.
  useEffect(() => {
    if (!run || run.state !== 'running') return;
    const timer = setTimeout(() => {
      api.run(run.id).then(async next => {
        setRun(next);
        if (next.state !== 'running') {
          refreshHistory();
          if (next.proposalId) open(await api.proposal(next.proposalId));
        }
      }, e => setError(e instanceof Error ? e.message : 'Lost track of the agent.'));
    }, 1000);
    return () => clearTimeout(timer);
  }, [run, api, refreshHistory]);

  function open(p: Proposal) {
    setProposal(p); setStale([]); setNotice('');
    setDecisions(Object.fromEntries(p.operations.map(o => [o.id, o.decision ? o.decision === 'accepted' : true])));
  }
  async function act(task: () => Promise<void>) {
    setBusy(true); setError('');
    try { await task(); }
    catch (e) {
      if (e instanceof AgentError && e.code === 'stale') setStale(e.stale);
      setError(e instanceof Error ? e.message : 'Something went wrong.');
    } finally { setBusy(false); }
  }

  const missing = !settings ? '' : !settings.consentAgents ? 'Agents are off. Allow them in AI settings.' : !textReady(settings) ? (settings.textProvider === 'anthropic' ? 'Set a Claude API key and model in AI settings.' : 'Set a summary model and an API key in AI settings.') : '';
  const start = () => act(async () => {
    setProposal(null); setNotice('');
    setRun(await api.start(request.trim(), context?.id ?? null));
  });
  const accepted = proposal ? proposal.operations.filter(o => decisions[o.id]).length : 0;

  return <div className="ag">
    <h1>Agent</h1>
    <p className="ag-hint">The agent can search and read your notes and the notes shared with you, then propose new notes, edits and moves. Nothing changes until you review and apply. Requests and the notes it reads are sent to <strong>{settings?.textHost || settings?.providerHost || 'the provider'}</strong> using <strong>{(settings && textModel(settings)) || 'the summary model'}</strong>.</p>
    {missing ? <div role="status" className="ag-alert"><p>{missing} Nothing has been sent.</p><button type="button" className="secondary" onClick={openSettings}>Open AI settings</button></div> : <>
      <label htmlFor="ag-request">What should the agent do?</label>
      <textarea id="ag-request" rows={3} maxLength={2000} value={request} onChange={e => setRequest(e.target.value)} disabled={busy || run?.state === 'running'} placeholder="For example: move the launch to Monday in my launch notes and add a checklist." />
      {context && <p className="ag-chip">About: {context.title || 'Untitled'} <button type="button" aria-label="Remove the note from the request" onClick={clearContext}>✕</button></p>}
      <div className="ag-actions">
        <button type="button" className="primary" disabled={busy || !request.trim() || run?.state === 'running'} onClick={() => void start()}>Start</button>
        {run?.state === 'running' && <button type="button" className="secondary" disabled={busy} onClick={() => void act(async () => setRun(await api.cancel(run.id)))}>Cancel</button>}
      </div>
      <p className="ag-hint">At most 8 model calls and 5 minutes per request.</p>
    </>}
    {error && <p role="alert" className="ag-alert">{error}</p>}

    {run && <section className="ag-run" aria-label="Progress">
      <p role="status"><strong>{run.state === 'running' ? 'Working…' : run.state === 'cancelled' ? 'Cancelled. Nothing was proposed.' : run.state === 'failed' ? (run.errorMessage || 'The agent failed. Nothing was proposed.') : run.proposalId ? 'Done. Review the proposal below.' : 'Done. The agent proposed no changes.'}</strong></p>
      {run.steps.length > 0 && <ol className="ag-steps">{run.steps.map((s, i) => <li key={i}>{stepText(s)}</li>)}</ol>}
    </section>}

    {proposal && <section className="ag-proposal" aria-label="Proposal">
      <h2>Proposal · {STATE_LABEL[proposal.state]}</h2>
      <p className="ag-hint">Request: {proposal.request}</p>
      {proposal.summary && <p>{proposal.summary}</p>}
      {notice && <p role="status">{notice}</p>}
      {proposal.operations.map(op => <OperationCard key={op.id} op={op} pending={proposal.state === 'pending'} accepted={!!decisions[op.id]} stale={stale.includes(op.id)}
        onToggle={v => setDecisions(d => ({ ...d, [op.id]: v }))} openNote={openNote} />)}
      {proposal.state === 'pending' && <div className="ag-actions">
        <button type="button" className="primary" disabled={busy || accepted === 0} onClick={() => void act(async () => { const p = await api.apply(proposal.id, decisions); open(p); onChanged?.(); setNotice(`Applied ${p.operations.filter(o => o.decision === 'accepted').length} changes.`); refreshHistory(); })}>Apply accepted changes</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => void act(async () => { open(await api.discard(proposal.id)); refreshHistory(); })}>Discard proposal</button>
      </div>}
      {proposal.canUndo && <div className="ag-actions">
        <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm('Undo these changes? New notes go to the Trash, edits and moves are reversed.')) void act(async () => { open(await api.undo(proposal.id)); onChanged?.(); setNotice('Undone.'); refreshHistory(); }); }}>Undo</button>
      </div>}
    </section>}

    {history.length > 0 && <section aria-label="Recent proposals" className="ag-history">
      <h2>Recent proposals</h2>
      <ul>{history.map(p => <li key={p.id}><button type="button" className="sh-textlink" onClick={() => open(p)}>{p.request.length > 80 ? p.request.slice(0, 80) + '…' : p.request}</button> <span className="ag-hint">{when(p.createdAt)} · {STATE_LABEL[p.state]}</span></li>)}</ul>
    </section>}
  </div>;
}

function OperationCard({ op, pending, accepted, stale, onToggle, openNote }: { op: Operation; pending: boolean; accepted: boolean; stale: boolean; onToggle: (v: boolean) => void; openNote: (id: string) => void }) {
  const heading = op.kind === 'create' ? `New note "${op.title}"${op.parentTitle ? ` under "${op.parentTitle}"` : ' at the top level'}`
    : op.kind === 'edit' ? `Edit "${op.title}"`
    : `Move "${op.title}" from ${op.baseParentTitle ? `"${op.baseParentTitle}"` : 'the top level'} to ${op.parentTitle ? `"${op.parentTitle}"` : 'the top level'}`;
  const target = op.resultNoteId || op.noteId;
  return <article className={`ag-op${stale ? ' ag-stale' : ''}${!accepted && pending ? ' ag-off' : ''}`}>
    <h3>{heading}</h3>
    {op.kind === 'create' && <ul className="ag-lines">{(op.after ?? []).map((l, i) => <li key={i} className="ag-added">{l}</li>)}</ul>}
    {op.kind === 'edit' && <ul className="ag-lines">{diffLines(op.before ?? [], op.after ?? []).map((l, i) => <li key={i} className={`ag-${l.kind}`}>
      <span className="sh-sr">{l.kind === 'added' ? 'Added: ' : l.kind === 'removed' ? 'Removed: ' : ''}</span>{l.text}</li>)}</ul>}
    {op.kind === 'move' && <>{(op.sharingLost ?? []).map(w => <p key={'l' + w} className="ag-alert">{w} will no longer see this note.</p>)}
      {(op.sharingGained ?? []).map(w => <p key={'g' + w} className="ag-alert">This note will be visible to {w}.</p>)}</>}
    {stale && <p role="alert" className="ag-alert">This note changed after the proposal was made. Reject this change or ask the agent again.</p>}
    {pending ? <div className="ag-decide" role="radiogroup" aria-label={`Decision for: ${heading}`}>
      <label><input type="radio" checked={accepted} onChange={() => onToggle(true)} /> Accept</label>
      <label><input type="radio" checked={!accepted} onChange={() => onToggle(false)} /> Reject</label>
    </div> : <p className="ag-hint">{op.decision === 'accepted' ? 'Applied' : op.decision === 'rejected' ? 'Rejected' : ''}{target && op.decision === 'accepted' ? <> · <button type="button" className="sh-textlink" onClick={() => openNote(target)}>Open note</button></> : null}</p>}
  </article>;
}
