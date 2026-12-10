import { request, validNote, type Note } from './api.ts';

type Selection = Pick<Note, 'id' | 'revision'>;
export type FolderActivity = { generation: number; note?: Note; removed?: boolean };

export async function readFolderActivity(selected: Selection | null, headers: HeadersInit, get = request): Promise<FolderActivity> {
  const query = selected ? '?' + new URLSearchParams({noteId: selected.id, revision: String(selected.revision)}) : '';
  const activity = await get('/api/v1/notes-folder/activity' + query, { headers });
  if (!Number.isSafeInteger(activity.generation) || (activity.generation as number) < 0 ||
      (activity.removed !== undefined && (typeof activity.removed !== 'boolean' || !selected)) ||
      (activity.note !== undefined && (!selected || activity.removed || !validNote(activity.note) ||
        activity.note.id !== selected.id || activity.note.revision <= selected.revision || activity.note.changedOnDisk !== true))) {
    throw new Error('Invalid notes folder activity.');
  }
  return activity as FolderActivity;
}

// Requests can finish after a note is opened, an edit is typed, or a save is
// acknowledged. Only the still-selected revision can use the response.
export function folderAction(selected: Selection | null, current: Selection | null, activity: FolderActivity, hasDraft: boolean) {
  if (!selected || !current || selected.id !== current.id || selected.revision !== current.revision) return 'ignore';
  if (activity.removed) return hasDraft ? 'keep-removed-draft' : 'close-removed';
  if (activity.note) return hasDraft ? 'conflict' : 'refresh';
  return 'ignore';
}
