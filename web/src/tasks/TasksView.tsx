import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { TaskError, tasksApi, type Change, type Destination, type Task, type TasksApi } from './api.ts';
import { applyResult, dueLabel, dueOk, errorText, groupTasks, keepTask, localDate, ownerOk, parseTasksHash, projectPaths, tasksHash, type DueFilter, type Filters, type GroupBy } from './logic.ts';
import { projectTree } from '../projects/api.ts';
import type { ProjectChoice } from '../decisions/DecisionsView.tsx';
import type { QueuedTask } from '../offline/device-store.ts';
import './tasks.css';

const messageOf = (e: unknown) => e instanceof TaskError ? errorText(e.status, e.code, e.message) : 'Tasks need a connection. Try again when you are online.';
const store = {
  get: (k: string, d: string) => { try { return localStorage.getItem(k) ?? d; } catch { return d; } },
  set: (k: string, v: string) => { try { localStorage.setItem(k, v); } catch { /* per-device convenience only */ } },
};

/** The Tasks section (docs/design/tasks-storyboard.md): every to-do from every note in one list. */
/** Offline, the tasks held on this device; `change` edits the cached note and returns false if it could not. */
export type DeviceTasks = { tasks: Task[]; queued: QueuedTask[]; change: (t: Task, c: Change) => Promise<boolean>; add: (text: string, destination: Destination, date: string) => Promise<boolean> };

export function TasksView({ api: given, active, offline = false, device, projects = [], reloadKey = 0, openNote }: { api?: TasksApi; active: boolean; offline?: boolean; device?: DeviceTasks; projects?: ProjectChoice[]; reloadKey?: number; openNote: (id: string) => void }) {
  const api = useRef(given ?? tasksApi()).current;
  const [tasks, setTasks] = useState<Task[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState('');
  const [announce, setAnnounce] = useState('');
  const [text, setText] = useState('');
  const [destination, setDestination] = useState<Destination>(store.get('tasks.destination', 'shared') === 'today' ? 'today' : 'shared');
  // The address (/#tasks?project=…) wins over the remembered Show closed and Group by.
  const [filters, setFilters] = useState<Filters>(() => parseTasksHash(window.location.hash) ?? {
    project: '', owner: '', ownerless: false, due: '', closed: store.get('tasks.showClosed', 'no') === 'yes',
    group: ((g: string): GroupBy => g === 'due' || g === 'project' ? g : 'source')(store.get('tasks.groupBy', 'source')),
  });
  const [updating, setUpdating] = useState(false);
  const [notice, setNotice] = useState('');
  const [sheet, setSheet] = useState(false);
  const set = (p: Partial<Filters>) => setFilters(f => ({ ...f, ...p }));
  const showClosed = filters.closed, by = filters.group;
  const [busy, setBusy] = useState(false);
  // Owner and due are chips (UI refresh 12); one of them is edited at a time.
  const [editing, setEditing] = useState<{ key: string; field: 'owner' | 'due' } | null>(null);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const heading = useRef<HTMLHeadingElement>(null);

  const request = useRef(0);
  const today = localDate();
  const load = useCallback(async () => {
    const mine = ++request.current;
    setUpdating(true);
    try {
      const r = await api.list({ project: filters.project, owner: filters.owner.trim(), ownerless: filters.ownerless, due: filters.due, hideClosed: !filters.closed, today });
      if (mine !== request.current) return;
      setTasks(r.tasks); setTruncated(r.truncated); setError(''); setLoaded(true);
    } catch (e) { if (mine === request.current) { setError(messageOf(e)); setLoaded(true); } }
    finally { if (mine === request.current) setUpdating(false); }
  }, [api, filters.project, filters.owner, filters.ownerless, filters.due, filters.closed, today]);

  useEffect(() => { if (active && !offline) void load(); }, [active, offline, load, reloadKey]);
  useEffect(() => { if (active) heading.current?.focus(); }, [active]);

  // Filters live in the address, written without history entries and read again when it changes.
  useEffect(() => {
    if (!active) return;
    const h = tasksHash(filters);
    if (window.location.hash !== h) window.history.replaceState(null, '', window.location.pathname + window.location.search + h);
  }, [active, filters]);
  useEffect(() => {
    const changed = () => { const f = parseTasksHash(window.location.hash); if (f) setFilters(f); };
    window.addEventListener('hashchange', changed);
    return () => window.removeEventListener('hashchange', changed);
  }, []);

  // A project that is gone (or archived) is dropped with a notice, so the list is never silently empty.
  useEffect(() => {
    if (filters.project && filters.project !== 'none' && projects.length > 0 && !projects.some(p => p.id === filters.project)) {
      setFilters(f => ({ ...f, project: '' })); setNotice('That project is no longer available. The project filter was cleared.');
    }
  }, [filters.project, projects]);

  // Changes run one at a time so each carries the note's latest revision.
  const run = (fn: () => Promise<void>) => { queue.current = queue.current.then(fn, fn); };

  const local = offline && !!device;
  const change = (t: Task, c: Change, said = '') => run(async () => {
    if (local) {
      if (await device.change(t, c)) { setError(''); if (said) setAnnounce(said); }
      else setError('This task could not be changed on this device. Reconnect and try again.');
      return;
    }
    const current = tasksRef.current.find(x => x.noteId === t.noteId && x.itemId === t.itemId) ?? t;
    try {
      const updated = await api.update(current, c);
      setTasks(list => applyResult(list, updated));
      setError('');
      if (said) setAnnounce(said);
    } catch (e) {
      setError(messageOf(e));
      if (e instanceof TaskError && (e.code === 'conflict' || e.code === 'not_found')) await load();
    }
  });
  const tasksRef = useRef(tasks);
  tasksRef.current = tasks;

  async function add(e: React.FormEvent) {
    e.preventDefault();
    const value = text.trim();
    if (!value || busy) return;
    setBusy(true);
    if (local) {
      try {
        if (await device.add(value, destination, localDate())) { setText(''); setAnnounce('Task saved on this device. It will be added when you are back online.'); }
        else setError('This task could not be saved on this device.');
      } finally { setBusy(false); }
      return;
    }
    try {
      await api.add(value, destination, localDate());
      setText(''); setAnnounce('Task added'); await load();
    } catch (err) { setError(messageOf(err)); } finally { setBusy(false); }
  }

  // Offline the device copy is filtered here; its notes' projects are not known, so the project filter waits for a connection.
  const shown = local ? device.tasks.filter(t => keepTask(t, filters, today)) : tasks;
  const paths = useMemo(() => projectPaths(projectTree(projects)), [projects]);
  const groups = groupTasks(shown, by, showClosed, today, paths);
  const disabled = offline && !local;
  const filtered = !!(filters.project || filters.owner.trim() || filters.ownerless || filters.due);
  const activeCount = [filters.project, filters.owner.trim() || filters.ownerless, filters.due].filter(Boolean).length;
  const owners = useMemo(() => [...new Set(tasks.map(t => t.owner?.trim()).filter((o): o is string => !!o))].sort(), [tasks]);
  const count = groups.reduce((n, g) => n + g.tasks.length, 0);
  const clear = () => { setFilters(f => ({ ...f, project: '', owner: '', ownerless: false, due: '' })); setNotice(''); };
  const dueNames: Record<string, string> = { overdue: 'overdue', today: 'due today', week: 'due this week', none: 'without a date' };

  return (
    <div className="tk">
      <h1 tabIndex={-1} ref={heading} className="tk-title">Tasks</h1>
      <p role="status" className="tk-live">{announce}</p>
      {offline && !local && <p role="status">Tasks need a connection. Reconnect to see and change them.</p>}
      {local && <p role="status">Showing this device's copy. Changes and new tasks sync when you are back online.</p>}
      <form className="tk-add" onSubmit={e => void add(e)}>
        <span className="tk-add-mark" aria-hidden="true">＋</span>
        <label className="tk-sr" htmlFor="tk-new">Add a task</label>
        <input id="tk-new" value={text} maxLength={500} placeholder="Add a task, then press Enter" disabled={disabled} onChange={e => setText(e.target.value)} />
        <label className="tk-sr" htmlFor="tk-dest">Add to</label>
        <select id="tk-dest" value={destination} disabled={disabled} onChange={e => { const v = e.target.value === 'today' ? 'today' : 'shared'; setDestination(v); store.set('tasks.destination', v); }}>
          <option value="shared">Tasks</option>
          <option value="today">Today</option>
        </select>
        <button type="submit" disabled={disabled || busy || !text.trim()}>Add</button>
      </form>
      <button type="button" className="tk-filters-button" aria-expanded={sheet} aria-controls="tk-filters" onClick={() => setSheet(s => !s)}>Filters{activeCount ? ` (${activeCount})` : ''}</button>
      <div id="tk-filters" className={'tk-controls tk-filters' + (sheet ? ' open' : '')}>
        <label>Project <select value={filters.project} disabled={local} onChange={e => set({ project: e.target.value })}>
          <option value="">All projects</option><option value="none">No project</option>
          {paths.map(p => <option key={p.id} value={p.id}>{p.path}</option>)}
        </select></label>
        <label>Owner <input type="text" list="tk-owners" maxLength={100} value={filters.owner} disabled={filters.ownerless} placeholder="Anyone" onChange={e => set({ owner: e.target.value })} /></label>
        <datalist id="tk-owners">{owners.map(o => <option key={o} value={o} />)}</datalist>
        <label><input type="checkbox" checked={filters.ownerless} onChange={e => set({ ownerless: e.target.checked, owner: e.target.checked ? '' : filters.owner })} /> No owner</label>
        <label>Due <select value={filters.due} onChange={e => set({ due: e.target.value as DueFilter })}>
          <option value="">Any</option><option value="overdue">Overdue</option><option value="today">Today</option><option value="week">This week</option><option value="none">No date</option>
        </select></label>
        <label>Group by <select value={by} onChange={e => { const v = e.target.value === 'due' ? 'due' : e.target.value === 'project' ? 'project' : 'source'; set({ group: v }); store.set('tasks.groupBy', v); }}>
          <option value="source">Note</option><option value="due">Due date</option><option value="project">Project</option>
        </select></label>
        <label><input type="checkbox" role="switch" checked={showClosed} onChange={e => { set({ closed: e.target.checked }); store.set('tasks.showClosed', e.target.checked ? 'yes' : 'no'); }} /> Show closed tasks</label>
        {local && <p className="tk-source">Projects need a connection.</p>}
        <button type="button" className="tk-done" onClick={() => setSheet(false)}>Done</button>
      </div>
      {notice && <p role="status">{notice}</p>}
      {(loaded || local) && !error && <p role="status" className="tk-live">{updating ? 'Updating…' : `${count} ${count === 1 ? 'task' : 'tasks'}${filters.due ? ', ' + dueNames[filters.due] : ''}`}</p>}
      {error && <p role="alert" className="tk-error">{error} <button type="button" onClick={() => void load()}>Retry</button></p>}
      {!loaded && !offline && <p role="status">Loading tasks…</p>}
      {(loaded || local) && !error && groups.length === 0 && (filtered
        ? <p>{filters.due === 'overdue' && !filters.project && !filters.owner.trim() && !filters.ownerless ? 'Nothing is overdue.' : 'No tasks match these filters.'} <button type="button" onClick={clear}>Clear filters</button></p>
        : <p>{shown.length === 0 ? 'No tasks yet. Add one above, or use the to-do checkbox in any note.' : 'No open tasks. Turn on “Show closed tasks” to see finished ones.'}</p>)}
      {local && device.queued.length > 0 && (
        <section className="tk-group" aria-label="Waiting to sync">
          <h2>Waiting to sync</h2>
          <ul className="tk-list">{device.queued.map(q => <li key={q.id}><span className="tk-text">{q.text}</span> <span className="tk-source">{q.destination === 'today' ? 'Today' : 'Tasks'}</span></li>)}</ul>
        </section>
      )}
      {groups.map(g => (
        <section key={g.key} className="tk-group" aria-label={g.title}>
          <h2>{by === 'source' ? <button type="button" className="tk-link" onClick={() => openNote(g.key)}>{g.title}</button> : g.title}</h2>
          <ul className="tk-list">
            {g.tasks.map(t => (
              <li key={t.noteId + t.itemId} className={t.checked ? 'done' : ''}>
                <input type="checkbox" aria-label={t.text} checked={t.checked} disabled={disabled}
                  onChange={e => change(t, { checked: e.target.checked }, e.target.checked ? 'Marked done' : 'Marked open')} />
                <span className="tk-text">{t.text}</span>
                {by === 'due' && <button type="button" className="tk-link tk-source" onClick={() => openNote(t.noteId)}>{t.noteTitle || 'Untitled'}</button>}
                {(() => {
                  const key = t.noteId + t.itemId;
                  const edit = editing?.key === key ? editing.field : null;
                  const due = t.due ? dueLabel(t.due, localDate()) : null;
                  return <span className="tk-chips">
                    {edit === 'owner' ? <input className="tk-owner" autoFocus aria-label={`Owner of ${t.text}`} placeholder="Owner" maxLength={100} defaultValue={t.owner ?? ''} disabled={disabled}
                      onKeyDown={e => { if (e.key === 'Enter') (e.target as HTMLInputElement).blur(); if (e.key === 'Escape') { (e.target as HTMLInputElement).value = t.owner ?? ''; setEditing(null); } }}
                      onBlur={e => {
                        setEditing(null);
                        const v = e.target.value.trim();
                        if (v === (t.owner ?? '')) return;
                        if (v === '') change(t, { owner: null }, 'Owner removed'); else if (ownerOk(v)) change(t, { owner: v }, `Owner set to ${v}`); else setError('That owner is not valid.');
                      }} />
                      : <button type="button" className={'tk-chip' + (t.owner ? '' : ' tk-chip-empty')} disabled={disabled} aria-label={t.owner ? `Owner ${t.owner}, change` : `Add an owner to ${t.text}`} onClick={() => setEditing({ key, field: 'owner' })}>{t.owner ? `@${t.owner}` : '＋ Owner'}</button>}
                    {edit === 'due' ? <input className="tk-due" type="date" autoFocus aria-label={`Due date of ${t.text}`} defaultValue={t.due ?? ''} disabled={disabled}
                      onKeyDown={e => { if (e.key === 'Escape' || e.key === 'Enter') setEditing(null); }}
                      onBlur={() => setEditing(null)}
                      onChange={e => { const v = e.target.value; if (v === '') change(t, { due: null }, 'Due date removed'); else if (dueOk(v)) change(t, { due: v }, `Due ${dueLabel(v, localDate()).text}`); }} />
                      : <button type="button" className={'tk-chip' + (due ? (due.overdue && !t.checked ? ' tk-chip-overdue' : '') : ' tk-chip-empty')} disabled={disabled} aria-label={due ? `Due ${due.text}, change` : `Add a due date to ${t.text}`} onClick={() => setEditing({ key, field: 'due' })}>{due ? due.text : '＋ Due'}</button>}
                  </span>;
                })()}
              </li>
            ))}
          </ul>
        </section>
      ))}
      {truncated && <p>{filtered ? 'Only the first 2000 matching tasks are shown. Narrow the filters.' : 'Only the first 2000 tasks are shown.'}</p>}
    </div>
  );
}
