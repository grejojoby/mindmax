import { useEffect, useState } from 'react';
import { dayKey, shiftWeek, weekOf } from './journal.ts';
import './journal.css';

/** The week strip above a day's note (frame 5): Mon–Sun, a dot on days that have a note, ← → for weeks. */
export function WeekStrip({ day, hasNote, openDay, refresh }: {
  day: string;
  refresh: string;
  hasNote: (keys: string[]) => Promise<Set<string>>;
  openDay: (key: string) => void;
}) {
  const [anchor, setAnchor] = useState(day);
  const [withNotes, setWithNotes] = useState<Set<string>>(new Set());
  useEffect(() => setAnchor(day), [day]);
  const week = weekOf(anchor);
  const today = dayKey(new Date());
  useEffect(() => {
    let live = true;
    hasNote(week.map(d => d.key)).then(s => { if (live) setWithNotes(s); }, () => { if (live) setWithNotes(new Set()); });
    return () => { live = false; };
  }, [anchor, hasNote, refresh]);
  return <nav className="week-strip" aria-label="Journal week">
    <button type="button" className="week-step" aria-label="Previous week" onClick={() => setAnchor(shiftWeek(anchor, -1))}>←</button>
    {week.map(d => <button type="button" key={d.key} className={'week-day' + (d.key === day ? ' is-current' : '') + (d.key === today ? ' is-today' : '')}
      aria-current={d.key === day ? 'date' : undefined} aria-label={`${d.label} ${d.date}${withNotes.has(d.key) ? ', has a note' : ''}${d.key === today ? ', today' : ''}`}
      onClick={() => { if (d.key !== day) openDay(d.key); }}>
      <span className="week-label">{d.label}</span><span className="week-date">{d.date}</span><span className="week-dot" aria-hidden="true">{withNotes.has(d.key) ? '•' : ''}</span>
    </button>)}
    <button type="button" className="week-step" aria-label="Next week" onClick={() => setAnchor(shiftWeek(anchor, 1))}>→</button>
  </nav>;
}
