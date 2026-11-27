import type { Meeting, MeetingStatus, Waiting, Minutes, Segment } from './api.ts';

export const MAX_AUDIO_BYTES = 512 * 1024 * 1024;
export const MAX_AUDIO_SECONDS = 2 * 60 * 60;
export const AUDIO_ACCEPT = '.webm,.ogg,.oga,.opus,.m4a,.mp4,.wav,.mp3,.flac';

export function formatClock(seconds: number): string {
  const s = Math.max(0, Math.floor(Number.isFinite(seconds) ? seconds : 0));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60;
  const two = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${two(m)}:${two(r)}` : `${two(m)}:${two(r)}`;
}
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Number((bytes / 1024).toFixed(1))} KiB`;
  return `${Number((bytes / 1024 / 1024).toFixed(1))} MiB`;
}
export const STATUS_LABEL: Record<MeetingStatus, string> = {
  recording: 'Recording not finished', audio_saved: 'Recording saved', queued: 'Queued', preparing_transcript: 'Preparing transcript',
  transcript_ready: 'Transcript ready', preparing_minutes: 'Preparing minutes', ready: 'Ready', failed: 'Failed', audio_deleted: 'Audio deleted',
};

const day = (iso: string) => new Date(iso).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
/** What happens to this meeting's server-side audio (P4.8). Empty when there is nothing to say. */
export function audioRetentionText(m: Meeting, retentionDays: number | null | undefined): string {
  if (m.source === 'native' || !m.audioReady) return '';
  if (m.audioDeletedAt) return `Audio deleted on ${day(m.audioDeletedAt)}.${m.transcript ? ' The transcript and minutes stay.' : ''}`;
  if (m.keepAudio) return 'This meeting keeps its audio until you delete it.';
  if (m.audioExpiresAt) return `Audio is kept until ${day(m.audioExpiresAt)}, then deleted. The transcript and minutes stay.`;
  if (m.transcript && retentionDays === null) return 'Audio is kept until you delete it.';
  return '';
}
/** Choices for how long meeting audio is kept after its transcript; null keeps it until deleted. */
export const RETENTION_CHOICES: { days: number | null; label: string }[] = [
  { days: 0, label: 'Delete it once the transcript is ready' }, { days: 7, label: '7 days' }, { days: 30, label: '30 days (default)' },
  { days: 90, label: '90 days' }, { days: 365, label: '1 year' }, { days: null, label: 'Until I delete it' },
];
export const isBusy = (status: MeetingStatus) => status === 'queued' || status === 'preparing_transcript' || status === 'preparing_minutes';

export function waitingText(waiting: Waiting[]): string {
  const parts = waiting.map(w => ({
    api_key: 'a provider API key is not saved',
    sarvam_key: 'a Sarvam API key is not saved',
    anthropic_key: 'a Claude API key is not saved',
    audio_consent: 'sending audio to the provider is turned off',
    text_consent: 'sending transcript text to the provider is turned off',
    summary_model: 'no summary model is set',
  }[w]));
  return parts.length ? parts.join('; ').replace(/^./, c => c.toUpperCase()) + '.' : '';
}

// Level meter: a plain RMS (0..1) of time-domain samples, mapped to words so the
// meter never relies on colour alone.
export function rms(samples: ArrayLike<number>): number {
  if (samples.length === 0) return 0;
  let sum = 0;
  for (let i = 0; i < samples.length; i++) sum += samples[i] * samples[i];
  return Math.sqrt(sum / samples.length);
}
export type Level = 'none' | 'low' | 'good';
export function levelOf(value: number): Level { return value < 0.004 ? 'none' : value < 0.02 ? 'low' : 'good'; }
export const LEVEL_TEXT: Record<Level, string> = { none: 'no sound', low: 'low', good: 'good' };

// Reports silence once the level has stayed at "none" for the given time.
export class SilenceWatch {
  private since: number | null = null;
  private readonly afterMs: number;
  constructor(afterMs = 10_000) { this.afterMs = afterMs; }
  update(level: Level, now: number): boolean {
    if (level !== 'none') { this.since = null; return false; }
    this.since ??= now;
    return now - this.since >= this.afterMs;
  }
  reset() { this.since = null; }
}

// Citations: the server's segment times are estimates, so labels say so.
export function citationLabel(segment: Segment): string { return `View transcript at ${formatClock(segment.start)}`; }
export function citationDescription(segment: Segment): string { return `${citationLabel(segment)} (estimated time)`; }
export function resolveEvidence(ids: string[], segments: Segment[]): Segment[] {
  const byId = new Map(segments.map(s => [s.id, s]));
  return ids.flatMap(id => byId.get(id) ?? []);
}

export function describeMicError(error: unknown): { message: string; canRetry: boolean } {
  const name = error && typeof error === 'object' && 'name' in error ? String((error as { name: unknown }).name) : '';
  if (name === 'NotAllowedError' || name === 'SecurityError') return { message: "Microphone access is blocked. Allow it in your browser's site settings, then try again.", canRetry: true };
  if (name === 'NotFoundError' || name === 'OverconstrainedError') return { message: 'No microphone was found. Connect one, then try again.', canRetry: true };
  if (name === 'NotReadableError' || name === 'AbortError') return { message: 'The microphone is in use by another app. Close it there, then try again.', canRetry: true };
  return { message: 'The microphone could not be started. Try again, or upload audio instead.', canRetry: true };
}

export function validateAudioFile(file: Pick<File, 'name' | 'size'>): string {
  if (!/\.(?:webm|ogg|oga|opus|m4a|mp4|wav|mp3|flac)$/i.test(file.name)) return 'This file type is not supported. Choose WebM, Ogg, MP4/M4A, WAV, MP3 or FLAC.';
  if (file.size === 0) return 'This file is empty.';
  if (file.size > MAX_AUDIO_BYTES) return `This file is too large. Choose audio up to ${formatBytes(MAX_AUDIO_BYTES)}.`;
  return '';
}

export const OUTPUT_LANGUAGES = [{ value: 'en', label: 'English' }, { value: 'hi', label: 'Hindi' }, { value: 'hinglish', label: 'Hinglish' }] as const;
export const CONCLUSION_LABEL = { decision: 'Decision', conditional: 'Conditional', rejected: 'Rejected', proposal: 'Proposal (not accepted)', open: 'Still open' } as const;
export function groupConclusions(minutes: Minutes) {
  return (['decision', 'conditional', 'rejected', 'proposal', 'open'] as const).map(kind => ({ kind, label: CONCLUSION_LABEL[kind], items: minutes.conclusions.filter(c => c.kind === kind) })).filter(g => g.items.length > 0);
}
export function provenance(meeting: Meeting): string {
  const t = meeting.transcript;
  if (!t) return '';
  const date = new Date(t.createdAt).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
  return `Transcript by ${t.provider}, language ${t.locale === 'auto' ? 'Auto' : t.locale}${t.timing === 'estimated' ? ', times estimated' : ''} · ${date}`;
}

const pad = (n: number) => String(n).padStart(2, '0');
/** "Meeting 2026-11-23 15:25" in the given date's local time, the contract's default title. */
export function defaultMeetingTitle(now: Date = new Date()): string {
  return `Meeting ${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())} ${pad(now.getHours())}:${pad(now.getMinutes())}`;
}

// ---- Transcript corrections (P4.4) ----
/** Speaker labels in order of first appearance, without empties. */
export function speakersOf(lines: { speaker: string }[]): string[] {
  const seen: string[] = [];
  for (const l of lines) if (l.speaker.trim() && !seen.includes(l.speaker)) seen.push(l.speaker);
  return seen;
}
/** Renames every line of one speaker. Renaming to a name already in use merges the two speakers. */
export function renameSpeaker<T extends { speaker: string }>(lines: T[], from: string, to: string): T[] {
  const name = to.replace(/\s+/g, ' ').trim().slice(0, 40);
  return lines.map(l => (l.speaker === from ? { ...l, speaker: name } : l));
}
