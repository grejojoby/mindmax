import { useEffect, useState } from 'react';
import type { Task } from '../tasks/api.ts';
import type { Meeting } from '../meetings/api.ts';
import { localDate } from '../tasks/logic.ts';
import { relativeTime } from '../notes/time.ts';
import type { PaletteNote } from '../palette/palette.ts';
import { dueTasks, greeting, MEETING_STATUS } from './home-logic.ts';
import { toasts } from '../ui/toast.ts';
import './home.css';

/** Home (docs/design/ui-refresh-storyboard.md, frame 3): your recent notes, what is due, and recent meetings. */
export function Home({ user, offline, loadRecents, loadTasks, toggleTask, loadMeetings, openNote, createNote, importNotes, today, canCreate, refresh, projects = [], openProject }: {
  user: string;
  offline: boolean;
  loadRecents: () => Promise<PaletteNote[]>;
  loadTasks: () => Promise<Task[]>;
  toggleTask: (task: Task) => Promise<boolean>;
  loadMeetings?: () => Promise<Meeting[]>;
  openNote: (id: string) => void;
  createNote: () => void;
  importNotes?: () => void;
  /** Today's note (UI refresh 5); hidden until it exists. */
  today?: { label: string; open: () => void };
  canCreate: boolean;
  refresh: number;
  /** Active projects, in the sidebar's order, shown as cards that open each project's page. */
  projects?: { id: string; name: string; noteCount: number; subprojects?: number }[];
  openProject?: (id: string) => void;
}) {
  const [recents, setRecents] = useState<PaletteNote[] | null>(null);
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [meetings, setMeetings] = useState<Meeting[]>([]);
  const [taskError, setTaskError] = useState('');
  const [busy, setBusy] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    loadRecents().then(r => { if (live) setRecents(r); }, () => { if (live) setRecents([]); });
    loadTasks().then(t => { if (live) setTasks(t); }, () => { if (live) setTasks([]); });
    if (loadMeetings) loadMeetings().then(m => { if (live) setMeetings(m); }, () => { if (live) setMeetings([]); });
    else setMeetings([]);
    return () => { live = false; };
  }, [loadRecents, loadTasks, loadMeetings, refresh]);
  const day = localDate();
  const due = tasks ? dueTasks(tasks, day) : [];
  const empty = recents !== null && recents.length === 0 && tasks !== null && tasks.length === 0;
  return <div className="home">
    <h1 className="home-greeting">{empty ? 'A place for your thinking.' : greeting(new Date().getHours(), user)}</h1>
    {empty && <p className="home-intro">Start with a note, today's note, or bring in notes you already have.</p>}
    <div className="home-actions">
      <button type="button" onClick={createNote} disabled={!canCreate}>＋ New note</button>
      {today && <button type="button" onClick={today.open} disabled={!canCreate}>{today.label}</button>}
      {empty && importNotes && <button type="button" onClick={importNotes} disabled={offline}>Import notes</button>}
    </div>
    {recents && recents.length > 0 && <section className="home-section" aria-labelledby="home-continue">
      <h2 id="home-continue">Continue</h2>
      <ul className="home-cards">
        {recents.map(n => <li key={n.id}><button type="button" className="home-card" onClick={() => openNote(n.id)}>
          {n.icon && <span className="home-card-icon" aria-hidden="true">{n.icon}</span>}
          <span className="home-card-title">{n.title || 'Untitled'}</span>
          {n.updatedAt && <span className="home-card-meta">Edited {relativeTime(n.updatedAt)}</span>}
        </button></li>)}
      </ul>
    </section>}
    {projects.length > 0 && openProject && <section className="home-section" aria-labelledby="home-projects">
      <h2 id="home-projects">Projects</h2>
      <ul className="home-cards">
        {projects.map(p => <li key={p.id}><button type="button" className="home-card home-project-card" onClick={() => openProject(p.id)}>
          <span className="home-card-icon" aria-hidden="true">▦</span>
          <span className="home-card-title">{p.name}</span>
          <span className="home-card-meta">{p.noteCount === 1 ? '1 note' : `${p.noteCount} notes`}{p.subprojects ? ` · ${p.subprojects === 1 ? '1 sub-project' : `${p.subprojects} sub-projects`}` : ''}</span>
        </button></li>)}
      </ul>
    </section>}
    {due.length > 0 && <section className="home-section" aria-labelledby="home-today">
      <h2 id="home-today">Due today</h2>
      <ul className="home-tasks">
        {due.map(({ task, overdue }) => <li key={task.noteId + task.itemId}>
          <input type="checkbox" aria-label={`Done: ${task.text}`} checked={task.checked} disabled={busy !== null}
            onChange={async () => {
              setBusy(task.itemId); setTaskError('');
              const ok = await toggleTask(task).catch(() => false);
              if (ok) {
                setTasks(list => list?.map(t => t.noteId === task.noteId && t.itemId === task.itemId ? { ...t, checked: !t.checked } : t) ?? null);
                toasts.show(`Done: ${task.text || 'task'}`, async () => {
                  const fresh = (await loadTasks()).find(t => t.noteId === task.noteId && t.itemId === task.itemId);
                  if (!fresh || !fresh.checked || !(await toggleTask(fresh))) throw new Error('undo failed');
                  setTasks(list => list?.map(t => t.noteId === task.noteId && t.itemId === task.itemId ? { ...fresh, checked: false } : t) ?? null);
                });
              }
              else setTaskError('Could not update the task. Open its note and try again.');
              setBusy(null);
            }} />
          <span className="home-task-text">{task.text || 'Untitled task'}</span>
          <button type="button" className="home-task-source" onClick={() => openNote(task.noteId)}>{task.noteTitle || 'Untitled'}</button>
          {overdue && <span className="home-overdue">Overdue · {task.due}</span>}
        </li>)}
      </ul>
      {taskError && <p role="alert" className="home-error">{taskError}</p>}
    </section>}
    {meetings.length > 0 && <section className="home-section" aria-labelledby="home-meetings">
      <h2 id="home-meetings">Recent meetings</h2>
      <ul className="home-list">
        {meetings.filter(m => m.noteId).map(m => <li key={m.id}><button type="button" onClick={() => openNote(m.noteId!)}>
          <span className="home-card-title">{m.title || 'Meeting'}</span>
          <span className="home-card-meta">{relativeTime(m.createdAt)} · {MEETING_STATUS[m.status]}</span>
        </button></li>)}
      </ul>
    </section>}
  </div>;
}
