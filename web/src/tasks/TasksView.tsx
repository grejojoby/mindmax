import { useCallback, useEffect, useRef, useState } from 'react';
import { TaskError, tasksApi, type Change, type Destination, type Task, type TasksApi } from './api.ts';
import { applyResult, dueOk, errorText, groupTasks, localDate, ownerOk, type GroupBy } from './logic.ts';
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

export function TasksView({ api: given, active, offline = false, device, reloadKey = 0, openNote }: { api?: TasksApi; active: boolean; offline?: boolean; device?: DeviceTasks; reloadKey?: number; openNote: (id: string) => void }) {
  const api = useRef(given ?? tasksApi()).current;
  const [tasks, setTasks] = useState<Task[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState('');
  const [announce, setAnnounce] = useState('');
  const [text, setText] = useState('');
  const [destination, setDestination] = useState<Destination>(store.get('tasks.destination', 'shared') === 'today' ? 'today' : 'shared');
  const [showClosed, setShowClosed] = useState(store.get('tasks.showClosed', 'no') === 'yes');
  const [by, setBy] = useState<GroupBy>(store.get('tasks.groupBy', 'source') === 'due' ? 'due' : 'source');
  const [busy, setBusy] = useState(false);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const heading = useRef<HTMLHeadingElement>(null);

  const load = useCallback(async () => {
    try {
      const r = await api.list();
      setTasks(r.tasks); setTruncated(r.truncated); setError(''); setLoaded(true);
    } catch (e) { setError(messageOf(e)); setLoaded(true); }
  }, [api]);

  useEffect(() => { if (active && !offline) { void load(); heading.current?.focus(); } }, [active, offline, load, reloadKey]);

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

  const shown = local ? device.tasks : tasks;
  const groups = groupTasks(shown, by, showClosed, localDate());
  const disabled = offline && !local;

  return (
    <div className="tk">
      <h1 tabIndex={-1} ref={heading} className="tk-title">Tasks</h1>
      <p role="status" className="tk-live">{announce}</p>
      {offline && !local && <p role="status">Tasks need a connection. Reconnect to see and change them.</p>}
      {local && <p role="status">Showing this device's copy. Changes and new tasks sync when you are back online.</p>}
      <form className="tk-add" onSubmit={e => void add(e)}>
        <label className="tk-sr" htmlFor="tk-new">Add a task</label>
        <input id="tk-new" value={text} maxLength={500} placeholder="Add a task" disabled={disabled} onChange={e => setText(e.target.value)} />
        <label className="tk-sr" htmlFor="tk-dest">Add to</label>
        <select id="tk-dest" value={destination} disabled={disabled} onChange={e => { const v = e.target.value === 'today' ? 'today' : 'shared'; setDestination(v); store.set('tasks.destination', v); }}>
          <option value="shared">Tasks</option>
          <option value="today">Today</option>
        </select>
        <button type="submit" disabled={disabled || busy || !text.trim()}>Add</button>
      </form>
      <div className="tk-controls">
        <label><input type="checkbox" role="switch" checked={showClosed} onChange={e => { setShowClosed(e.target.checked); store.set('tasks.showClosed', e.target.checked ? 'yes' : 'no'); }} /> Show closed tasks</label>
        <label>Group by <select value={by} onChange={e => { const v = e.target.value === 'due' ? 'due' : 'source'; setBy(v); store.set('tasks.groupBy', v); }}>
          <option value="source">Note</option><option value="due">Due date</option>
        </select></label>
      </div>
      {error && <p role="alert" className="tk-error">{error} <button type="button" onClick={() => void load()}>Retry</button></p>}
      {!loaded && !offline && <p role="status">Loading tasks…</p>}
      {(loaded || local) && !error && groups.length === 0 && <p>{shown.length === 0 ? 'No tasks yet. Add one above, or use the to-do checkbox in any note.' : 'No open tasks. Turn on “Show closed tasks” to see finished ones.'}</p>}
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
                <input className="tk-owner" aria-label={`Owner of ${t.text}`} placeholder="Owner" maxLength={100} defaultValue={t.owner ?? ''} key={`o${t.owner ?? ''}`} disabled={disabled}
                  onBlur={e => {
                    const v = e.target.value.trim();
                    if (v === (t.owner ?? '')) return;
                    if (v === '') change(t, { owner: null }); else if (ownerOk(v)) change(t, { owner: v }); else { setError('That owner is not valid.'); e.target.value = t.owner ?? ''; }
                  }} />
                <input className="tk-due" type="date" aria-label={`Due date of ${t.text}`} defaultValue={t.due ?? ''} key={`d${t.due ?? ''}`} disabled={disabled}
                  onChange={e => { const v = e.target.value; if (v === '') change(t, { due: null }); else if (dueOk(v)) change(t, { due: v }); }} />
              </li>
            ))}
          </ul>
        </section>
      ))}
      {truncated && <p>Only the first 2000 tasks are shown.</p>}
    </div>
  );
}
