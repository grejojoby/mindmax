import { useEffect, useState } from 'react';
import type { NavigationItem } from '../notes/navigation-api.ts';
import type { Task } from '../tasks/api.ts';
import type { Meeting } from '../meetings/api.ts';
import { relativeTime } from '../notes/time.ts';
import { localDate } from '../tasks/logic.ts';
import { MEETING_STATUS } from './home-logic.ts';
import { toasts } from '../ui/toast.ts';
import './home.css';

/** A project's own home (review, 30 November 2026): its notes as cards, newest first, with ways to add to it. */
export function ProjectHome({ project, loadNotes, loadTasks, toggleTask, loadMeetings, openNote, createNote, createMeeting, search, back, canCreate, refresh, path = [], subprojects = [], openProject }: {
  project: { id: string; name: string; noteCount: number };
  /** The project's top-level notes (sub-notes stay with their parent). */
  loadNotes: () => Promise<NavigationItem[]>;
  /** Tasks in the project's notes (sub-notes included); open ones are shown. */
  loadTasks?: () => Promise<Task[]>;
  toggleTask?: (task: Task) => Promise<boolean>;
  /** Recent meetings whose note is in the project. */
  loadMeetings?: () => Promise<Meeting[]>;
  openNote: (id: string) => void;
  createNote: () => void;
  createMeeting?: () => void;
  search?: () => void;
  back: () => void;
  canCreate: boolean;
  refresh: number;
  /** Parent projects, top first (nested projects). */
  path?: { id: string; name: string }[];
  subprojects?: { id: string; name: string; noteCount: number; subprojects: number }[];
  openProject?: (id: string) => void;
}) {
  const [notes, setNotes] = useState<NavigationItem[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [meetings, setMeetings] = useState<Meeting[]>([]);
  const [busy, setBusy] = useState(false), [taskError, setTaskError] = useState('');
  useEffect(() => {
    let live = true;
    if (loadTasks) loadTasks().then(t => { if (live) setTasks(t); }, () => { if (live) setTasks([]); }); else setTasks([]);
    if (loadMeetings) loadMeetings().then(m => { if (live) setMeetings(m); }, () => { if (live) setMeetings([]); }); else setMeetings([]);
    return () => { live = false; };
  }, [loadTasks, loadMeetings, project.id, refresh]);
  const today = localDate();
  // Open tasks: overdue and dated first (by date), then undated.
  const open = (tasks ?? []).filter(t => !t.checked).sort((a, b) => (a.due ?? '9999').localeCompare(b.due ?? '9999'));
  useEffect(() => {
    let live = true;
    setFailed(false);
    loadNotes().then(list => { if (live) setNotes([...list].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))); }, () => { if (live) { setNotes([]); setFailed(true); } });
    return () => { live = false; };
  }, [loadNotes, project.id, refresh]);
  return <div className="home project-home">
    <nav className="project-home-path" aria-label="Project path">
      <button type="button" className="project-home-back" onClick={back}>← Home</button>
      {openProject && path.map(p => <span key={p.id}><span aria-hidden="true"> / </span><button type="button" className="project-home-back" onClick={() => openProject(p.id)}>{p.name}</button></span>)}
    </nav>
    <h1 className="home-greeting">{project.name}</h1>
    <p className="home-intro">{project.noteCount === 1 ? '1 note' : `${project.noteCount} notes`}</p>
    <div className="home-actions">
      <button type="button" onClick={createNote} disabled={!canCreate}>＋ New note</button>
      {createMeeting && <button type="button" onClick={createMeeting} disabled={!canCreate}>● New meeting</button>}
      {search && <button type="button" onClick={search}>Search in project</button>}
    </div>
    {subprojects.length > 0 && openProject && <section className="home-section" aria-labelledby="project-subprojects">
      <h2 id="project-subprojects">Sub-projects</h2>
      <ul className="home-cards">
        {subprojects.map(p => <li key={p.id}><button type="button" className="home-card home-project-card" onClick={() => openProject(p.id)}>
          <span className="home-card-icon" aria-hidden="true">▦</span>
          <span className="home-card-title">{p.name}</span>
          <span className="home-card-meta">{p.noteCount === 1 ? '1 note' : `${p.noteCount} notes`}{p.subprojects ? ` · ${p.subprojects} sub-projects` : ''}</span>
        </button></li>)}
      </ul>
    </section>}
    {open.length > 0 && <section className="home-section" aria-labelledby="project-tasks">
      <h2 id="project-tasks">Open tasks</h2>
      <ul className="home-tasks">
        {open.slice(0, 20).map(task => <li key={task.noteId + task.itemId}>
          <input type="checkbox" aria-label={`Done: ${task.text}`} checked={false} disabled={busy || !toggleTask}
            onChange={async () => {
              setBusy(true); setTaskError('');
              const ok = await toggleTask!(task).catch(() => false);
              if (ok) {
                setTasks(list => list?.map(t => t.noteId === task.noteId && t.itemId === task.itemId ? { ...t, checked: true } : t) ?? null);
                toasts.show(`Done: ${task.text || 'task'}`);
              } else setTaskError('Could not update the task. Open its note and try again.');
              setBusy(false);
            }} />
          <span className="home-task-text">{task.text || 'Untitled task'}</span>
          {task.owner && <span className="home-card-meta">{task.owner}</span>}
          {task.due && <span className={task.due < today ? 'home-overdue' : 'home-card-meta'}>{task.due < today ? 'Overdue · ' : 'Due '}{task.due}</span>}
          <button type="button" className="home-task-source" onClick={() => openNote(task.noteId)}>{task.noteTitle || 'Untitled'}</button>
        </li>)}
      </ul>
      {open.length > 20 && <p className="home-card-meta">{open.length - 20} more in Tasks.</p>}
      {taskError && <p role="alert" className="home-error">{taskError}</p>}
    </section>}
    {meetings.length > 0 && <section className="home-section" aria-labelledby="project-meetings">
      <h2 id="project-meetings">Recent meetings</h2>
      <ul className="home-list">
        {meetings.filter(m => m.noteId).map(m => <li key={m.id}><button type="button" onClick={() => openNote(m.noteId!)}>
          <span className="home-card-title">{m.title || 'Meeting'}</span>
          <span className="home-card-meta">{relativeTime(m.createdAt)} · {MEETING_STATUS[m.status]}</span>
        </button></li>)}
      </ul>
    </section>}
    <section className="home-section" aria-labelledby="project-notes">
      <h2 id="project-notes">Notes</h2>
      {notes === null && <p className="home-card-meta" role="status">Loading…</p>}
      {failed && <p role="alert" className="home-error">Could not load this project's notes.</p>}
      {notes && !notes.length && !failed && <p className="home-card-meta">No notes in this project yet. Start one above, or drag a note onto the project in the sidebar.</p>}
      {notes && notes.length > 0 && <ul className="home-cards">
        {notes.map(n => <li key={n.id}><button type="button" className="home-card" onClick={() => openNote(n.id)}>
          {n.icon && <span className="home-card-icon" aria-hidden="true">{n.icon}</span>}
          <span className="home-card-title">{n.title || 'Untitled'}</span>
          {n.updatedAt && <span className="home-card-meta">Edited {relativeTime(n.updatedAt)}{n.hasChildren ? ' · has sub-notes' : ''}</span>}
        </button></li>)}
      </ul>}
    </section>
  </div>;
}
