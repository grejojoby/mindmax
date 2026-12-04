import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { DecisionError, KINDS, decisionsApi, type Decision, type DecisionKind, type DecisionsApi } from './api.ts';
import { DEFAULT_KINDS, dateLabel, earlier, errorText, groupByMonth, keep, norm, rangeDays, type Range } from './logic.ts';
import { localDate } from '../tasks/logic.ts';
import { projectTree } from '../projects/api.ts';
import './decisions.css';

const store = {
  get: (k: string, d: string) => { try { return localStorage.getItem(k) ?? d; } catch { return d; } },
  set: (k: string, v: string) => { try { localStorage.setItem(k, v); } catch { /* per-device convenience only */ } },
};
const messageOf = (e: unknown) => e instanceof DecisionError ? errorText(e.status, e.message) : 'Decisions need a connection. Try again when you are online.';
const kindLabel = (k: DecisionKind) => KINDS.find(x => x.value === k)?.label ?? k;
const storedKinds = (): DecisionKind[] => {
  const raw = store.get('decisions.kinds', DEFAULT_KINDS.join(','));
  return KINDS.map(k => k.value).filter(k => raw.split(',').includes(k));
};
const DAY = /^\d{4}-\d{2}-\d{2}$/;

/** Offline, the hand-written decisions in the notes held on this device. */
export type DeviceDecisions = { decisions: Decision[] };
export type ProjectChoice = { id: string; name: string; parentId: string | null };

/** The Decisions section (docs/design/decisions-callouts-storyboard.md): every decision from every note and meeting, read only. */
export function DecisionsView({ api: given, active, offline = false, device, projects = [], reloadKey = 0, openNote }: {
  api?: DecisionsApi; active: boolean; offline?: boolean; device?: DeviceDecisions; projects?: ProjectChoice[]; reloadKey?: number; openNote: (id: string) => void;
}) {
  const api = useRef(given ?? decisionsApi()).current;
  const [kinds, setKinds] = useState<DecisionKind[]>(storedKinds);
  const [project, setProject] = useState(store.get('decisions.project', ''));
  const [range, setRange] = useState<Range>(() => { const v = store.get('decisions.range', 'any'); return v === '7' || v === '30' || v === 'custom' ? v : 'any'; });
  const [custom, setCustom] = useState({ from: store.get('decisions.from', ''), to: store.get('decisions.to', '') });
  const [showReplaced, setShowReplaced] = useState(store.get('decisions.showReplaced', 'no') === 'yes');
  const [rows, setRows] = useState<Decision[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState('');
  const [announce, setAnnounce] = useState('');
  const [sheet, setSheet] = useState(false);
  const [open, setOpen] = useState<Set<string>>(new Set());
  const heading = useRef<HTMLHeadingElement>(null);
  const request = useRef(0);

  const tree = useMemo(() => projectTree(projects), [projects]);
  // A remembered project that no longer exists is dropped, so the list is never silently empty.
  const projectId = project === '' || project === 'none' || projects.length === 0 || projects.some(p => p.id === project) ? project : '';
  const { from, to } = rangeDays(range, custom);
  const local = offline && !!device;
  const kindKey = kinds.join(',');

  const load = useCallback(async () => {
    const mine = ++request.current;
    try {
      const r = await api.list({ kinds: kindKey ? kindKey.split(',') as DecisionKind[] : [], project: projectId, from: DAY.test(from) ? from : '', to: DAY.test(to) ? to : '' });
      if (mine !== request.current) return;
      setRows(r.decisions); setTruncated(r.truncated); setError(''); setLoaded(true);
    } catch (e) { if (mine === request.current) { setError(messageOf(e)); setLoaded(true); } }
  }, [api, kindKey, projectId, from, to]);

  useEffect(() => { if (active && !offline) void load(); }, [active, offline, load, reloadKey]);
  useEffect(() => { if (active) heading.current?.focus(); }, [active]);

  const all = local ? device.decisions : rows;
  const shown = useMemo(() => local ? all.filter(d => keep(d, kinds, DAY.test(from) ? from : '', DAY.test(to) ? to : '')) : all, [local, all, kinds, from, to]);
  const visible = showReplaced ? shown : shown.filter(d => !d.replacedBy);
  const months = groupByMonth(visible);
  const inLog = useMemo(() => new Set(shown.map(d => norm(d.text))), [shown]);
  const shownIds = useMemo(() => new Set(visible.map(d => d.id)), [visible]);
  const today = localDate();
  const filtered = kindKey !== DEFAULT_KINDS.join(',') || projectId !== '' || range !== 'any';

  useEffect(() => { if (loaded || local) setAnnounce(`${visible.length} ${visible.length === 1 ? 'decision' : 'decisions'}`); }, [visible.length, loaded, local]);

  const toggleKind = (k: DecisionKind) => {
    const next = KINDS.map(x => x.value).filter(v => v === k ? !kinds.includes(v) : kinds.includes(v));
    setKinds(next); store.set('decisions.kinds', next.join(','));
  };
  const chooseProject = (v: string) => { setProject(v); store.set('decisions.project', v); };
  const chooseRange = (v: Range) => { setRange(v); store.set('decisions.range', v); };
  const chooseDay = (key: 'from' | 'to', v: string) => { setCustom(c => ({ ...c, [key]: v })); store.set('decisions.' + key, v); };
  const clear = () => {
    setKinds(DEFAULT_KINDS); store.set('decisions.kinds', DEFAULT_KINDS.join(','));
    chooseProject(''); chooseRange('any'); setShowReplaced(false); store.set('decisions.showReplaced', 'no');
  };
  const jump = (id: string) => document.getElementById('dc-' + id)?.scrollIntoView({ block: 'center' });

  const row = (d: Decision, nested = false) => {
    const label = kindLabel(d.kind);
    const chain = nested ? [] : earlier(d, shown);
    const isOpen = open.has(d.id);
    return (
      <li key={d.id} id={nested ? undefined : 'dc-' + d.id} className={'dc-row' + (d.replacedBy ? ' dc-old' : '')}>
        <article aria-label={`${label}, ${d.text}`}>
          <div className="dc-l1"><span className={'dc-pill dc-' + d.kind}>{label}</span>{d.replacedBy && <span className="dc-flag">Replaced</span>}<span className="dc-when">{dateLabel(d.date, today)}</span></div>
          <p className="dc-text">{d.text}</p>
          {d.condition ? <p className="dc-field">On condition: {d.condition}</p>
            : d.kind === 'conditional' && <p className="dc-field"><button type="button" className="dc-link" onClick={() => openNote(d.source.noteId)}>Add what this depends on</button></p>}
          {d.replaces && <p className="dc-field"><b>Replaces:</b> {d.replaces}{!inLog.has(norm(d.replaces)) && <span className="dc-muted"> (earlier outcome not in the log)</span>}</p>}
          {d.replacedBy && <p className="dc-field">Replaced by {shownIds.has(d.replacedBy.id)
            ? <button type="button" className="dc-link" onClick={() => jump(d.replacedBy!.id)}>{d.replacedBy.text}</button> : d.replacedBy.text} · {dateLabel(d.replacedBy.date, today)}</p>}
          {chain.length > 0 && <p className="dc-field"><button type="button" className="dc-link" aria-expanded={isOpen} aria-controls={'dc-chain-' + d.id}
            onClick={() => setOpen(s => { const n = new Set(s); if (n.has(d.id)) n.delete(d.id); else n.add(d.id); return n; })}>Replaces {chain.length} earlier {isOpen ? '▴' : '▾'}</button></p>}
          {chain.length > 0 && isOpen && <ul id={'dc-chain-' + d.id} className="dc-chain">{chain.map(c => row(c, true))}</ul>}
          <p className="dc-source">{d.source.type === 'meeting' ? 'Meeting: ' : 'Note: '}
            <button type="button" className="dc-link" onClick={() => openNote(d.source.noteId)}>{(d.source.type === 'meeting' ? d.source.meetingTitle : d.source.noteTitle) || 'Untitled'}</button>
            {d.alsoInMinutes && ' · also in the meeting minutes'}</p>
        </article>
      </li>
    );
  };

  return (
    <div className="dc">
      <h1 tabIndex={-1} ref={heading} className="dc-title">Decisions</h1>
      <p role="status" className="dc-live">{announce}</p>
      {offline && !local && <p role="status">Decisions need a connection. Reconnect to see them.</p>}
      {local && <p role="status">Showing this device's copy. Decisions from meetings need a connection.</p>}
      <button type="button" className="dc-filters-button" aria-expanded={sheet} aria-controls="dc-filters" onClick={() => setSheet(s => !s)}>Filters{filtered ? ' (on)' : ''}</button>
      <div id="dc-filters" className={'dc-filters' + (sheet ? ' open' : '')}>
        <div className="dc-bar" role="group" aria-label="Kind">
          {KINDS.map(k => <button key={k.value} type="button" className={'dc-chip' + (kinds.includes(k.value) ? ' on' : '')} aria-pressed={kinds.includes(k.value)} onClick={() => toggleKind(k.value)}>{k.label}</button>)}
        </div>
        <div className="dc-bar">
          <label>Project <select value={projectId} disabled={local} onChange={e => chooseProject(e.target.value)}>
            <option value="">All</option><option value="none">No project</option>
            {tree.map(p => <option key={p.id} value={p.id}>{'  '.repeat(p.depth)}{p.name}</option>)}
          </select></label>
          <label>Date <select value={range} onChange={e => chooseRange(e.target.value as Range)}>
            <option value="any">Any time</option><option value="7">Last 7 days</option><option value="30">Last 30 days</option><option value="custom">Custom range</option>
          </select></label>
          {range === 'custom' && <>
            <label>From <input type="date" value={custom.from} max={custom.to || undefined} onChange={e => chooseDay('from', e.target.value)} /></label>
            <label>To <input type="date" value={custom.to} min={custom.from || undefined} onChange={e => chooseDay('to', e.target.value)} /></label>
          </>}
          <label className="dc-switch"><input type="checkbox" role="switch" checked={showReplaced} onChange={e => { setShowReplaced(e.target.checked); store.set('decisions.showReplaced', e.target.checked ? 'yes' : 'no'); }} /> Show replaced decisions</label>
        </div>
        {local && <p className="dc-muted">The project filter needs a connection.</p>}
      </div>
      {error && <p role="alert" className="dc-error">{error} <button type="button" onClick={() => void load()}>Retry</button></p>}
      {!loaded && !offline && <p role="status">Loading decisions…</p>}
      {(loaded || local) && !error && visible.length === 0 && (filtered
        ? <p>No decisions match these filters. <button type="button" onClick={clear}>Clear filters</button></p>
        : <p>No decisions yet. Type /decision in any note, or generate minutes from a meeting.</p>)}
      {months.map(g => (
        <section key={g.key} className="dc-group" aria-label={g.title}>
          <h2>{g.title}</h2>
          <ul className="dc-list">{g.rows.map(d => row(d))}</ul>
        </section>
      ))}
      {truncated && <p>Showing the newest 2000 decisions.</p>}
    </div>
  );
}
