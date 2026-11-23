import type { MeetingsApi } from './api.ts';
import { SilenceWatch, describeMicError, type Level } from './format.ts';
import { MeetingRecorder, type RecorderState } from './recorder.ts';
import { ChunkUploader, partsFrom, type LocalChunks, type UploadState } from './uploader.ts';

export type SessionPhase = 'live' | 'finishing' | 'saved';
export type SessionSnapshot = {
  phase: SessionPhase; recorder: RecorderState; elapsed: number; level: Level; levelValue: number; silent: boolean; upload: UploadState; error: string;
};

// A browser recording that lives outside React, so it keeps going while the person
// switches notes. A block in the note finds it again by meeting ID.
export class RecordingSession {
  readonly meetingId: string;
  private snap: SessionSnapshot = { phase: 'live', recorder: 'idle', elapsed: 0, level: 'none', levelValue: 0, silent: false, upload: { saved: 0, total: 0, stalled: '' }, error: '' };
  private readonly listeners = new Set<() => void>();
  private readonly recorder: MeetingRecorder;
  private readonly uploader: ChunkUploader;
  private readonly silence = new SilenceWatch();
  private readonly api: MeetingsApi;
  private readonly store: LocalChunks;
  private created: Promise<unknown> = Promise.resolve();
  private ticker: ReturnType<typeof setInterval> | null = null;

  constructor(meetingId: string, api: MeetingsApi, store: LocalChunks) {
    this.meetingId = meetingId; this.api = api; this.store = store;
    this.uploader = new ChunkUploader({ meetingId, api, store, onState: upload => this.set({ upload }) });
    this.recorder = new MeetingRecorder({
      onChunk: async (part, index, blob) => { await this.created; await this.uploader.add(part, index, blob); },
      onState: recorder => this.set({ recorder }),
      onLevel: (levelValue, level) => this.set({ level, levelValue, silent: this.silence.update(level, Date.now()) }),
      onError: error => this.set({ error }),
    });
  }
  get snapshot(): SessionSnapshot { return this.snap; }
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  private set(patch: Partial<SessionSnapshot>) { this.snap = { ...this.snap, ...patch }; this.listeners.forEach(fn => fn()); }

  /** Asks for the microphone, starts recording, then registers the meeting on the server. */
  async begin(title: string, noteId: string, deviceId?: string): Promise<void> {
    try { await this.recorder.start(deviceId); } catch (e) { this.recorder.dispose(); throw new Error(describeMicError(e).message); }
    this.created = this.api.create(this.meetingId, title, 'recording', noteId);
    try { await this.created; } catch (e) { this.recorder.dispose(); throw e; }
    this.ticker = setInterval(() => this.set({ elapsed: this.recorder.elapsedSeconds() }), 1000);
  }
  pause() { this.recorder.pause(); }
  resume() { this.recorder.resume(); }
  async continueAfterInterruption() {
    try { this.set({ error: '' }); await this.recorder.continueAfterInterruption(); } catch (e) { this.set({ error: describeMicError(e).message }); }
  }
  async stop(): Promise<void> {
    this.set({ phase: 'finishing', error: '' });
    try { await this.recorder.stop(); } catch (e) { this.set({ error: e instanceof Error ? e.message : 'Could not stop the recording.' }); return; }
    if (this.ticker) clearInterval(this.ticker);
    await this.settle();
  }
  retry() { this.set({ error: '' }); this.uploader.resume(); return this.settle(); }
  private async settle() {
    try { await this.uploader.drain(); } catch { this.set({ error: this.uploader.state.stalled }); return; }
    try {
      const parts = partsFrom(await this.store.list(this.meetingId));
      if (parts.length === 0) throw new Error('Nothing was recorded.');
      await this.api.finalize(this.meetingId, parts);
      await this.store.clear(this.meetingId);
      this.set({ phase: 'saved' });
      sessions.delete(this.meetingId); notify();
    } catch (e) { this.set({ error: e instanceof Error ? e.message : 'Could not finish saving.' }); }
  }
  dispose() { if (this.ticker) clearInterval(this.ticker); this.recorder.dispose(); }
}

export const sessions = new Map<string, RecordingSession>();
const watchers = new Set<() => void>();
function notify() { watchers.forEach(fn => fn()); }
export function registerSession(session: RecordingSession) { sessions.set(session.meetingId, session); notify(); }
export const recordingActive = () => sessions.size > 0;
export function watchSessions(fn: () => void) { watchers.add(fn); return () => { watchers.delete(fn); }; }

// Uploads of files (and of recordings finished from this browser) also outlive the
// block that started them, because saving the meeting ID into the note re-creates it.
export type UploadInfo = { name: string; state: UploadState };
const uploads = new Map<string, UploadInfo>();
export function trackUpload(id: string, info: UploadInfo | null) { if (info) uploads.set(id, info); else uploads.delete(id); notify(); }
export const uploadFor = (id: string | null): UploadInfo | null => (id ? uploads.get(id) ?? null : null);
