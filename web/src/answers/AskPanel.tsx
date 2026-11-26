import { useEffect, useRef, useState } from 'react';
import { answerParts, ask, type Answer, type Passage, type Selected } from './api.ts';
import type { SearchResult } from '../search/api.ts';

const MAX = 8;

/** Ask AI over search results (docs/design/search-storyboard.md): explicit, from ticked notes, with citations. */
export function AskPanel({ query, results, openSource }: { query: string; results: SearchResult[]; openSource: (p: Passage) => void }) {
  const [open, setOpen] = useState(false);
  const [question, setQuestion] = useState(query);
  const [ticked, setTicked] = useState<Set<string>>(new Set());
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const cancelled = useRef(false);
  const controller = useRef<AbortController | null>(null);
  const key = (r: SearchResult) => (r.shareId ?? '') + r.noteId;
  useEffect(() => { setTicked(new Set(results.slice(0, 5).map(key))); setAnswer(null); setError(''); }, [results]);
  useEffect(() => { if (!open) setQuestion(query); }, [query, open]);
  useEffect(() => () => controller.current?.abort(), []);
  if (results.length === 0) return null;
  if (!open) return <p><button type="button" className="sr-meaning" onClick={() => setOpen(true)}>Ask AI about these notes</button></p>;

  async function run() {
    const sources: Selected[] = results.filter(r => ticked.has(key(r))).map(r => r.shareId ? { noteId: r.noteId, shareId: r.shareId } : { noteId: r.noteId });
    controller.current = new AbortController();
    cancelled.current = false;
    setBusy(true); setError(''); setNotice(''); setAnswer(null);
    try { setAnswer(await ask(question.trim(), sources, controller.current.signal)); }
    catch (e) {
      if (!controller.current.signal.aborted) setError(e instanceof Error ? e.message : 'Ask AI could not answer.');
      else if (cancelled.current) setNotice('Cancelled. If the question had already reached the provider, it still counts toward this month’s text budget.');
    }
    finally { setBusy(false); }
  }
  const count = ticked.size;
  return <section className="ask" aria-label="Ask AI">
    <h2>Ask AI</h2>
    <p className="sr-hint">Answers only from the notes you tick ({count} of at most {MAX}). Their text and your question are sent to the summary model in AI settings.</p>
    <ul className="ask-sources">{results.slice(0, 20).map(r => <li key={key(r)}><label>
      <input type="checkbox" checked={ticked.has(key(r))} disabled={!ticked.has(key(r)) && count >= MAX}
        onChange={e => setTicked(t => { const n = new Set(t); if (e.target.checked) n.add(key(r)); else n.delete(key(r)); return n; })} />
      {' '}{r.title || 'Untitled'}{r.ownerName ? ` · shared by ${r.ownerName}` : ''}</label></li>)}</ul>
    <form onSubmit={e => { e.preventDefault(); if (!busy && question.trim() && count) void run(); }}>
      <label className="sh-sr" htmlFor="ask-q">Question</label>
      <input id="ask-q" className="ask-q" value={question} maxLength={1000} onChange={e => setQuestion(e.target.value)} placeholder="Ask a question about the ticked notes" />
      <div className="ask-actions">
        <button type="submit" className="sr-meaning" disabled={busy || !question.trim() || count === 0}>{busy ? 'Asking…' : 'Ask'}</button>
        {busy && <button type="button" className="sr-meaning" onClick={() => { cancelled.current = true; controller.current?.abort(); }}>Cancel</button>}
        <button type="button" className="sr-meaning" onClick={() => { controller.current?.abort(); setOpen(false); setAnswer(null); setNotice(''); }}>Close</button>
      </div>
    </form>
    {error && <p role="alert" className="sr-error">{error}</p>}
    {notice && <p role="status" className="sr-hint">{notice}</p>}
    {answer && <div className="ask-answer" role="status">
      {answer.insufficient && <p className="sr-hint"><strong>Not enough evidence.</strong></p>}
      <p>{answerParts(answer.answer, answer.citations).map((part, i) => 'cite' in part
        ? <button key={i} type="button" className="ask-cite" title={part.cite.title} onClick={() => openSource(part.cite)}>{part.cite.id}</button>
        : <span key={i}>{part.text}</span>)}</p>
      {answer.citations.length > 0 && <ol className="ask-refs">{answer.citations.map(c => <li key={c.id}>
        <button type="button" className="sh-textlink" onClick={() => openSource(c)}>[{c.id}] {c.title || 'Untitled'}</button>
        <span className="sr-source">“{c.text.replace(/^[^\n]*\n/, '').slice(0, 220)}{c.text.length > 220 ? '…' : ''}”</span></li>)}</ol>}
      <p className="sr-hint">Answered by {answer.model} from {answer.passages.length} passages. Check the sources; AI answers can be wrong.</p>
    </div>}
  </section>;
}
