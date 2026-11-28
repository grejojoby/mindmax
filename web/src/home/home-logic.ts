// Home (docs/design/ui-refresh-storyboard.md, frame 3). Pure helpers, unit-tested.
import type { Task } from '../tasks/api.ts';
import type { MeetingStatus } from '../meetings/api.ts';

export function greeting(hour: number, name: string): string {
  const part = hour < 5 ? 'Good evening' : hour < 12 ? 'Good morning' : hour < 17 ? 'Good afternoon' : 'Good evening';
  const first = name.trim().split(/\s+/)[0];
  return first ? `${part}, ${first}` : part;
}

/** Open tasks due today or earlier: overdue first (oldest first), then today's, keeping list order within a day. */
export function dueTasks(tasks: Task[], today: string, limit = 8): { task: Task; overdue: boolean }[] {
  return tasks
    .map((task, index) => ({ task, index }))
    .filter(({ task }) => !task.checked && !!task.due && task.due <= today)
    .sort((a, b) => (a.task.due! < b.task.due! ? -1 : a.task.due! > b.task.due! ? 1 : a.index - b.index))
    .slice(0, limit)
    .map(({ task }) => ({ task, overdue: task.due! < today }));
}

export const MEETING_STATUS: Record<MeetingStatus, string> = {
  recording: 'Not recorded yet', audio_saved: 'Audio saved', queued: 'Waiting', preparing_transcript: 'Transcribing…',
  preparing_minutes: 'Writing minutes…', transcript_ready: 'Transcript ready', ready: 'Minutes ready', failed: 'Needs attention', audio_deleted: 'Audio deleted',
};

export type StartOn = 'home' | 'last';
export const startKey = (userId: string, workspaceId: string) => `mindmax.startOn.${userId}.${workspaceId}`;
export const lastNoteKey = (userId: string, workspaceId: string) => `mindmax.lastNote.${userId}.${workspaceId}`;
export function readStartOn(storage: Pick<Storage, 'getItem'> | undefined, key: string): StartOn {
  try { return storage?.getItem(key) === 'last' ? 'last' : 'home'; } catch { return 'home'; }
}
