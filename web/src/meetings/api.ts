// Client for /api/v1/meetings. The provider key is never sent to or read by the browser
// after it is saved: Settings has no key field, only keyConfigured.

export type Waiting = 'api_key' | 'audio_consent' | 'text_consent' | 'summary_model' | 'sarvam_key' | 'anthropic_key';
/** speaker: an anonymous label such as "Speaker 1" when the speech provider separates speakers (P4.3). */
export type Segment = { id: string; start: number; end: number; text: string; speaker?: string };
export type Transcript = { provider: string; locale: string; timing: 'estimated' | 'exact'; createdAt: string; durationSeconds: number; segments: Segment[]; editedAt?: string };
export type SummaryPoint = { text: string; evidence: string[] };
/** review: why the owner, deadline or commitment needs checking (P4.6). deadline is YYYY-MM-DD or the words used. */
export type ActionItem = { task: string; owner: string | null; deadline: string | null; evidence: string[]; review?: string | null };
export type ConclusionKind = 'decision' | 'conditional' | 'rejected' | 'proposal' | 'open';
/** condition: what a conditional agreement depends on; replaces: the earlier outcome this one changes (P4.7). */
export type Conclusion = { kind: ConclusionKind; text: string; evidence: string[]; condition?: string | null; replaces?: string | null };
export type Minutes = { provider: string; language: OutputLanguage; createdAt: string; summary: SummaryPoint[]; actionItems: ActionItem[]; conclusions: Conclusion[] };
export type OutputLanguage = 'en' | 'hi' | 'hinglish';
export type MeetingStatus = 'recording' | 'audio_saved' | 'queued' | 'preparing_transcript' | 'preparing_minutes' | 'transcript_ready' | 'ready' | 'failed' | 'audio_deleted';
export type Job = { kind: 'transcribe' | 'minutes'; state: string; language: string; errorCode?: string; errorMessage?: string };
export type Meeting = {
  id: string; title: string; source: 'recording' | 'upload' | 'native'; status: MeetingStatus; waiting: Waiting[];
  createdAt: string; updatedAt: string; audioBytes: number; audioReady: boolean; noteId: string | null; minutesNoteId: string | null; durationSeconds: number | null;
  job: Job | null; transcript: Transcript | null; minutes: Minutes | null;
  // P4.8: source-audio retention. audioExpiresAt is null when the audio is kept, deleted, or not yet transcribed.
  keepAudio: boolean; audioDeletedAt: string | null; audioExpiresAt: string | null;
  // P4.4: corrections. minutesStale: the minutes came from an earlier transcript revision.
  transcriptRevision: number; transcriptEdited: boolean; minutesStale: boolean;
};
/** One corrected line: the segment's ID with its new text and speaker label ('' for none). */
export type CorrectedLine = { id: string; text: string; speaker: string };
export type Settings = {
  baseUrl: string; providerHost: string; keyConfigured: boolean; transcriptionModel: string; summaryModel: string; language: string;
  /** Announced shutdown date (YYYY-MM-DD) of the configured transcription model; absent when none. */
  transcriptionModelRetires?: string;
  consentAudio: boolean; consentText: boolean; encryptionAvailable: boolean; audioToolAvailable: boolean;
  // P3.1: embeddings consent, monthly budgets (null: no limit) and this month's usage.
  embeddingModel: string; consentEmbeddings: boolean; consentAsk: boolean;
  /** P5: agents may send requests and the notes they read to the summary model. */
  consentAgents: boolean;
  budgetAudioMinutes: number | null; budgetTextRequests: number | null; budgetEmbeddingChars: number | null;
  // P4.8: days meeting audio is kept after its transcript; null keeps it until deleted.
  audioRetentionDays: number | null;
  // P4.3: who transcribes audio. Sarvam separates speakers; its key is separate and write-only.
  speechProvider: 'fastrouter' | 'sarvam'; speechHost: string; sarvamKeyConfigured: boolean; sarvamModel: string; sarvamMode: SarvamMode;
  // P5.5: who answers text requests (minutes, Ask AI, agents). The Claude API key is separate and write-only.
  textProvider: 'router' | 'anthropic'; textHost: string; anthropicKeyConfigured: boolean; anthropicModel: string;
  usage: Usage[];
};
/** The model that writes minutes and answers Ask AI and agents. */
export const textModel = (s: Settings) => s.textProvider === 'anthropic' ? s.anthropicModel : s.summaryModel;
/** Whether the chosen text provider has its key and model. */
export const textReady = (s: Settings) => s.textProvider === 'anthropic' ? s.anthropicKeyConfigured && !!s.anthropicModel : s.keyConfigured && !!s.summaryModel;
export type SarvamMode = 'transcribe' | 'codemix' | 'translit' | 'verbatim';
export type Usage = { capability: 'audio' | 'text' | 'embedding'; units: number; requests: number; budget: number | null };
export type SettingsInput = Omit<Settings, 'providerHost' | 'keyConfigured' | 'encryptionAvailable' | 'audioToolAvailable' | 'usage' | 'transcriptionModelRetires' | 'speechHost' | 'sarvamKeyConfigured' | 'textHost' | 'anthropicKeyConfigured'>
  & { apiKey?: string; clearApiKey?: boolean; sarvamApiKey?: string; clearSarvamApiKey?: boolean; anthropicApiKey?: string; clearAnthropicApiKey?: boolean };
const nullableNumber = (v: unknown): number | null => typeof v === 'number' && Number.isFinite(v) ? v : null;
/** An empty budget means no limit; anything else must be a whole number. */
export function budgetValue(v: string): number | null | undefined {
  const t = v.trim();
  if (t === '') return null;
  return /^\d{1,13}$/.test(t) ? Number(t) : undefined;
}
/** Fills the P3.1 fields an older server does not send. */
export function withDefaults(s: Settings): Settings {
  const v = s as Partial<Settings> & Settings;
  return { ...s, embeddingModel: typeof v.embeddingModel === 'string' ? v.embeddingModel : '', consentEmbeddings: v.consentEmbeddings === true, consentAsk: v.consentAsk === true, consentAgents: v.consentAgents === true,
    budgetAudioMinutes: nullableNumber(v.budgetAudioMinutes), budgetTextRequests: nullableNumber(v.budgetTextRequests), budgetEmbeddingChars: nullableNumber(v.budgetEmbeddingChars),
    audioRetentionDays: v.audioRetentionDays === undefined ? 30 : nullableNumber(v.audioRetentionDays),
    speechProvider: v.speechProvider === 'sarvam' ? 'sarvam' : 'fastrouter', speechHost: typeof v.speechHost === 'string' && v.speechHost ? v.speechHost : s.providerHost,
    sarvamKeyConfigured: v.sarvamKeyConfigured === true, sarvamModel: typeof v.sarvamModel === 'string' && v.sarvamModel ? v.sarvamModel : 'saaras:v4',
    sarvamMode: (['transcribe', 'codemix', 'translit', 'verbatim'] as const).includes(v.sarvamMode) ? v.sarvamMode : 'transcribe',
    textProvider: v.textProvider === 'anthropic' ? 'anthropic' : 'router', textHost: typeof v.textHost === 'string' && v.textHost ? v.textHost : s.providerHost,
    anthropicKeyConfigured: v.anthropicKeyConfigured === true, anthropicModel: typeof v.anthropicModel === 'string' && v.anthropicModel ? v.anthropicModel : 'claude-sonnet-5-5',
    usage: Array.isArray(v.usage) ? v.usage.filter(u => object(u) && typeof u.units === 'number') : [] };
}
export type Part = { part: number; chunks: number };
export type NativeResults = { transcript: unknown; minutes?: unknown };

export class ApiError extends Error {
  status: number; code: string; waiting: Waiting[]; missing: { part: number; index: number }[];
  constructor(message: string, status: number, code = '', waiting: Waiting[] = [], missing: { part: number; index: number }[] = []) {
    super(message); this.status = status; this.code = code; this.waiting = waiting; this.missing = missing;
  }
}

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): v is string => typeof v === 'string';
const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const uuid = (v: unknown): v is string => str(v) && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);
const strings = (v: unknown): v is string[] => Array.isArray(v) && v.every(str);
const when = (v: unknown): v is string => str(v) && Number.isFinite(Date.parse(v));
const STATUSES = ['recording', 'audio_saved', 'queued', 'preparing_transcript', 'preparing_minutes', 'transcript_ready', 'ready', 'failed', 'audio_deleted'];
const WAITING = ['api_key', 'audio_consent', 'text_consent', 'summary_model', 'sarvam_key', 'anthropic_key'];
const LANGUAGES = ['en', 'hi', 'hinglish'];

function validTranscript(v: unknown): v is Transcript {
  return object(v) && str(v.provider) && str(v.locale) && (v.timing === 'estimated' || v.timing === 'exact') && when(v.createdAt) && num(v.durationSeconds) && Array.isArray(v.segments)
    && v.segments.every(s => object(s) && str(s.id) && /^s\d{4,}$/.test(s.id) && num(s.start) && num(s.end) && str(s.text) && (s.speaker === undefined || str(s.speaker)));
}
const optionalText = (v: unknown) => v === undefined || v === null || typeof v === 'string';
function validMinutes(v: unknown): v is Minutes {
  const ev = (x: unknown) => object(x) && strings(x.evidence) && (x.evidence as string[]).length > 0;
  return object(v) && str(v.provider) && LANGUAGES.includes(v.language as string) && when(v.createdAt)
    && Array.isArray(v.summary) && v.summary.every(x => ev(x) && str((x as Record<string, unknown>).text))
    && Array.isArray(v.actionItems) && v.actionItems.every(x => ev(x) && str((x as Record<string, unknown>).task) && (((x as Record<string, unknown>).owner ?? null) === null || str((x as Record<string, unknown>).owner)) && (((x as Record<string, unknown>).deadline ?? null) === null || str((x as Record<string, unknown>).deadline)))
    && Array.isArray(v.conclusions) && v.conclusions.every(x => ev(x) && str((x as Record<string, unknown>).text) && ['decision', 'conditional', 'rejected', 'proposal', 'open'].includes((x as Record<string, unknown>).kind as string)
      && optionalText((x as Record<string, unknown>).condition) && optionalText((x as Record<string, unknown>).replaces))
    && v.actionItems.every(x => optionalText((x as Record<string, unknown>).review));
}
export function validMeeting(v: unknown): v is Meeting {
  if (!object(v)) return false;
  const job = v.job;
  return uuid(v.id) && str(v.title) && ['recording', 'upload', 'native'].includes(v.source as string) && STATUSES.includes(v.status as string)
    && Array.isArray(v.waiting) && v.waiting.every(w => WAITING.includes(w as string)) && when(v.createdAt) && when(v.updatedAt)
    && num(v.audioBytes) && typeof v.audioReady === 'boolean' && (v.noteId === null || uuid(v.noteId)) && (v.minutesNoteId === null || uuid(v.minutesNoteId)) && (v.durationSeconds === null || num(v.durationSeconds))
    && (job === null || (object(job) && (job.kind === 'transcribe' || job.kind === 'minutes') && str(job.state)))
    && (v.transcript === null || validTranscript(v.transcript)) && (v.minutes === null || validMinutes(v.minutes))
    && (v.keepAudio === undefined || typeof v.keepAudio === 'boolean') && (v.audioDeletedAt == null || when(v.audioDeletedAt)) && (v.audioExpiresAt == null || when(v.audioExpiresAt));
}
export function validSettings(v: unknown): v is Settings {
  return object(v) && str(v.baseUrl) && str(v.providerHost) && typeof v.keyConfigured === 'boolean' && str(v.transcriptionModel) && str(v.summaryModel)
    && str(v.language) && typeof v.consentAudio === 'boolean' && typeof v.consentText === 'boolean'
    && typeof v.encryptionAvailable === 'boolean' && typeof v.audioToolAvailable === 'boolean';
}
// Normalise optional nulls from the server so the UI can rely on them.
function normalise(m: Meeting): Meeting {
  m.keepAudio = m.keepAudio === true; m.audioDeletedAt ??= null; m.audioExpiresAt ??= null;
  m.transcriptRevision = typeof m.transcriptRevision === 'number' ? m.transcriptRevision : 0;
  m.transcriptEdited = m.transcriptEdited === true; m.minutesStale = m.minutesStale === true;
  if (m.minutes) m.minutes.actionItems = m.minutes.actionItems.map(a => ({ ...a, owner: a.owner ?? null, deadline: a.deadline ?? null }));
  return m;
}

async function call(path: string, init: RequestInit, fetcher: typeof fetch, signal?: AbortSignal, timeoutMs = 30_000): Promise<unknown> {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), timeoutMs);
  try {
    const response = await fetcher(path, { ...init, credentials: 'same-origin', cache: 'no-store', signal: signal ? AbortSignal.any([signal, timeout.signal]) : timeout.signal });
    const body: unknown = await response.json().catch(() => null);
    if (!response.ok) {
      const b = object(body) ? body : {};
      throw new ApiError(str(b.error) ? b.error : 'Something went wrong. Please try again.', response.status, str(b.code) ? b.code : '',
        Array.isArray(b.waiting) ? (b.waiting as string[]).filter(w => WAITING.includes(w)) as Waiting[] : [],
        Array.isArray(b.missing) ? (b.missing as { part: number; index: number }[]) : []);
    }
    return body;
  } finally { clearTimeout(timer); }
}
const json = (method: string, body?: unknown): RequestInit => ({ method, headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) });
const bad = () => new ApiError('Could not read the server response. Please try again.', 0, 'bad_response');
function meetingOf(body: unknown): Meeting {
  if (!object(body) || !validMeeting(body.meeting)) throw bad();
  return normalise(body.meeting);
}
const base = '/api/v1/meetings';

export const meetingsApi = (fetcher: typeof fetch = fetch) => ({
  async settings(signal?: AbortSignal): Promise<Settings> {
    const body = await call(`${base}/settings`, { headers: { Accept: 'application/json' } }, fetcher, signal);
    if (!validSettings(body)) throw bad();
    return withDefaults(body);
  },
  async saveSettings(input: SettingsInput): Promise<Settings> {
    const body = await call(`${base}/settings`, json('PUT', input), fetcher);
    if (!validSettings(body)) throw bad();
    return withDefaults(body);
  },
  async create(id: string, title: string, source: Meeting['source'], noteId: string, timezone = Intl.DateTimeFormat().resolvedOptions().timeZone): Promise<Meeting> {
    return meetingOf(await call(base, json('POST', { id, title, source, noteId, timezone }), fetcher));
  },
  /** Deliver a transcript and minutes produced on the Mac. The server re-validates all of it. */
  async results(id: string, payload: NativeResults): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/results`, json('POST', payload), fetcher));
  },
  /** Counts what the Mac is about to send to its own provider against this workspace's AI budgets, all or nothing. */
  async reserve(id: string, usage: { audioSeconds: number; textRequests: number }): Promise<void> {
    await call(`${base}/${id}/reserve`, json('POST', usage), fetcher);
  },
  /** The latest meetings whose note is not in Trash, newest first (Home). */
  async recent(limit = 3, signal?: AbortSignal): Promise<Meeting[]> {
    const body = await call(`${base}?limit=${limit}`, { headers: { Accept: 'application/json' } }, fetcher, signal);
    if (!object(body) || !Array.isArray(body.meetings) || !body.meetings.every(validMeeting)) throw bad();
    return body.meetings as Meeting[];
  },
  async get(id: string, signal?: AbortSignal): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}`, { headers: { Accept: 'application/json' } }, fetcher, signal));
  },
  async chunks(id: string): Promise<{ chunks: { part: number; index: number; size: number; sha256: string }[]; finalized: boolean }> {
    const body = await call(`${base}/${id}/chunks`, { headers: { Accept: 'application/json' } }, fetcher);
    if (!object(body) || !Array.isArray(body.chunks) || typeof body.finalized !== 'boolean') throw bad();
    return body as never;
  },
  async putChunk(id: string, part: number, index: number, data: Blob, sha256: string, signal?: AbortSignal): Promise<void> {
    await call(`${base}/${id}/chunks/${part}/${index}`, { method: 'PUT', headers: { Accept: 'application/json', 'Content-Type': 'application/octet-stream', 'X-Chunk-SHA256': sha256 }, body: data }, fetcher, signal, 120_000);
  },
  async finalize(id: string, parts: Part[]): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/finalize`, json('POST', { parts }), fetcher));
  },
  async process(id: string): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/process`, json('POST', {}), fetcher));
  },
  async minutes(id: string, language: OutputLanguage): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/minutes`, json('POST', { language }), fetcher));
  },
  /** Saves corrected text and speaker labels for every line, against the revision the edit started from. */
  async correctTranscript(id: string, expectedRevision: number, segments: CorrectedLine[]): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/transcript`, json('PUT', { expectedRevision, segments }), fetcher));
  },
  async restoreTranscript(id: string, expectedRevision: number): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/transcript`, json('PUT', { expectedRevision, restoreOriginal: true }), fetcher));
  },
  async keepAudio(id: string, keepAudio: boolean): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/keep-audio`, json('PUT', { keepAudio }), fetcher));
  },
  /** Deletes this meeting's source audio now; the transcript and minutes stay. */
  async deleteAudio(id: string): Promise<Meeting> {
    return meetingOf(await call(`${base}/${id}/delete-audio`, json('POST'), fetcher));
  },
  /** Deletes the meeting from the server; with 'trash' its minutes note also moves to the trash. */
  async deleteMeeting(id: string, minutes: 'trash' | 'keep'): Promise<{ minutesTrashed: boolean }> {
    const body = await call(`${base}/${id}?minutes=${minutes}`, json('DELETE'), fetcher);
    return { minutesTrashed: object(body) && body.minutesTrashed === true };
  },
});
export type MeetingsApi = ReturnType<typeof meetingsApi>;
