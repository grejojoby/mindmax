// What a meeting block needs from the note that contains it. Notes fills this in;
// keeping it here stops the meetings code importing the editor.
export type MeetingHost = {
  /** The containing note's ID, once it exists on the server; otherwise null. */
  savedNoteId(): string | null;
  online(): boolean;
  openNote(id: string): void;
  openSettings(): void;
};
export const meetingHost: MeetingHost = { savedNoteId: () => null, online: () => true, openNote: () => {}, openSettings: () => {} };
