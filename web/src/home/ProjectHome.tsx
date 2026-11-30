import { useEffect, useState } from 'react';
import type { NavigationItem } from '../notes/navigation-api.ts';
import { relativeTime } from '../notes/time.ts';
import './home.css';

/** A project's own home (review, 30 November 2026): its notes as cards, newest first, with ways to add to it. */
export function ProjectHome({ project, loadNotes, openNote, createNote, createMeeting, search, back, canCreate, refresh }: {
  project: { id: string; name: string; noteCount: number };
  /** The project's top-level notes (sub-notes stay with their parent). */
  loadNotes: () => Promise<NavigationItem[]>;
  openNote: (id: string) => void;
  createNote: () => void;
  createMeeting?: () => void;
  search?: () => void;
  back: () => void;
  canCreate: boolean;
  refresh: number;
}) {
  const [notes, setNotes] = useState<NavigationItem[] | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    setFailed(false);
    loadNotes().then(list => { if (live) setNotes([...list].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))); }, () => { if (live) { setNotes([]); setFailed(true); } });
    return () => { live = false; };
  }, [loadNotes, project.id, refresh]);
  return <div className="home project-home">
    <button type="button" className="project-home-back" onClick={back}>← Home</button>
    <h1 className="home-greeting">{project.name}</h1>
    <p className="home-intro">{project.noteCount === 1 ? '1 note' : `${project.noteCount} notes`}</p>
    <div className="home-actions">
      <button type="button" onClick={createNote} disabled={!canCreate}>＋ New note</button>
      {createMeeting && <button type="button" onClick={createMeeting} disabled={!canCreate}>● New meeting</button>}
      {search && <button type="button" onClick={search}>Search in project</button>}
    </div>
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
