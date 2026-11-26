import { useMemo, useState } from 'react';
import { ApiError, type CorrectedLine, type Meeting, type MeetingsApi } from './api.ts';
import { formatClock, renameSpeaker, speakersOf } from './format.ts';

const PAGE = 50;

/** Inline transcript corrections (storyboard §12): text, speaker labels, rename/merge/split; times never change. */
export function TranscriptEditor({ meeting, api, onSaved, onClose }: { meeting: Meeting; api: Pick<MeetingsApi, 'correctTranscript' | 'restoreTranscript' | 'get'>; onSaved: (m: Meeting) => void; onClose: () => void }) {
  const t = meeting.transcript!;
  const initial = useMemo<CorrectedLine[]>(() => t.segments.map(s => ({ id: s.id, text: s.text, speaker: s.speaker ?? '' })), [t]);
  const [lines, setLines] = useState(initial);
  const [page, setPage] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [conflict, setConflict] = useState(false);
  const speakers = speakersOf(initial);
  const current = speakersOf(lines);
  const pages = Math.max(1, Math.ceil(lines.length / PAGE));
  const shown = lines.slice(page * PAGE, page * PAGE + PAGE);
  const prefix = t.timing === 'estimated' ? '~' : '';
  const changed = lines.some((l, i) => l.text !== initial[i].text || l.speaker !== initial[i].speaker);
  const listId = `mt-speakers-${meeting.id}`;

  async function act(task: () => Promise<Meeting>) {
    setBusy(true); setError(''); setConflict(false);
    try { onSaved(await task()); }
    catch (e) {
      if (e instanceof ApiError && e.code === 'conflict') setConflict(true);
      setError(e instanceof Error ? e.message : 'The corrections could not be saved.');
    } finally { setBusy(false); }
  }
  const setLine = (index: number, patch: Partial<CorrectedLine>) => setLines(ls => ls.map((l, i) => (i === index ? { ...l, ...patch } : l)));

  return <div className="mt-panel mt-editor" role="group" aria-label="Edit transcript">
    <p><strong>Edit transcript</strong></p>
    {speakers.length > 0 && <fieldset className="mt-fieldset"><legend>Speakers</legend>
      {speakers.map(name => {
        const now = current.includes(name) ? name : null;
        return <div key={name} className="mt-speaker-row">
          <label htmlFor={`mt-sp-${meeting.id}-${name}`}>{name}</label>
          <input id={`mt-sp-${meeting.id}-${name}`} type="text" maxLength={40} defaultValue={name} disabled={busy || now === null}
            onBlur={e => { if (now !== null && e.target.value.trim() !== now) setLines(ls => renameSpeaker(ls, now, e.target.value)); }} />
        </div>;
      })}
      <p className="mt-hint">Renaming changes every line of that speaker. Give two speakers the same name to merge them; change one line's speaker below to split it off.</p>
    </fieldset>}
    <datalist id={listId}>{current.map(s => <option key={s} value={s} />)}</datalist>
    <p className="mt-hint" role="status">Lines {page * PAGE + 1}–{Math.min(lines.length, page * PAGE + PAGE)} of {lines.length}. Times do not change.</p>
    <ol className="mt-lines" start={page * PAGE + 1}>
      {shown.map((l, k) => {
        const i = page * PAGE + k, seg = t.segments[i];
        return <li key={l.id} className="mt-line">
          <span className="mt-line-time">{prefix}{formatClock(seg.start)}</span>
          <label className="sh-sr" htmlFor={`mt-ls-${l.id}`}>Speaker for line {i + 1}</label>
          <input id={`mt-ls-${l.id}`} className="mt-line-speaker" type="text" list={listId} maxLength={40} value={l.speaker} placeholder="Speaker" disabled={busy} onChange={e => setLine(i, { speaker: e.target.value })} />
          <label className="sh-sr" htmlFor={`mt-lt-${l.id}`}>Text of line {i + 1}</label>
          <textarea id={`mt-lt-${l.id}`} className="mt-line-text" value={l.text} rows={Math.min(6, Math.max(1, Math.ceil(l.text.length / 70)))} maxLength={5000} disabled={busy} onChange={e => setLine(i, { text: e.target.value })} />
        </li>;
      })}
    </ol>
    {pages > 1 && <div className="mt-actions">
      <button type="button" className="secondary" disabled={page === 0} onClick={() => setPage(p => p - 1)}>Previous</button>
      <button type="button" className="secondary" disabled={page >= pages - 1} onClick={() => setPage(p => p + 1)}>Next</button>
    </div>}
    {error && <p role="alert" className="mt-alert">{error}</p>}
    <div className="mt-actions">
      {conflict ? <button type="button" className="primary" disabled={busy} onClick={() => void act(() => api.get(meeting.id))}>Reload</button>
        : <button type="button" className="primary" disabled={busy || !changed || lines.some(l => !l.text.trim())} onClick={() => void act(() => api.correctTranscript(meeting.id, meeting.transcriptRevision, lines.map(l => ({ ...l, text: l.text.trim(), speaker: l.speaker.trim() }))))}>{busy ? 'Saving…' : 'Save corrections'}</button>}
      <button type="button" className="secondary" disabled={busy} onClick={onClose}>Cancel</button>
      {meeting.transcriptEdited && <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm("Restore the provider's original transcript? Your corrections are replaced.")) void act(() => api.restoreTranscript(meeting.id, meeting.transcriptRevision)); }}>Restore original</button>}
    </div>
  </div>;
}
