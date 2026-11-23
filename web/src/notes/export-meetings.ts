import type { MeetingLookup } from './plain-text.ts';
import { meetingIds } from './plain-text.ts';
import type { Note } from './api';
import { meetingsApi } from '../meetings/api.ts';

/** Looks up titles and minutes notes for the meeting blocks in a note. Failures leave a block untitled. */
export async function lookupMeetings(note: Note, fetcher: typeof fetch = fetch): Promise<MeetingLookup> {
  const api = meetingsApi(fetcher);
  const out = new Map<string, { title: string; minutesNoteId: string | null }>();
  await Promise.all([...meetingIds(note.content)].slice(0, 20).map(async id => {
    try { const m = await api.get(id); out.set(id, { title: m.title, minutesNoteId: m.minutesNoteId }); } catch { /* export without it */ }
  }));
  return out;
}
