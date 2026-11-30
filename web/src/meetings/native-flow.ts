import type { Meeting, MeetingsApi } from './api.ts';
import { NativeBridge, type NativeCapabilities, type NativeEngine, type NativeSource } from './native-bridge.ts';

const LANGUAGE_NAMES = { en: 'English', hi: 'Hindi', hinglish: 'Hinglish' } as const;

/** Registers the meeting on the server, then asks the Mac app to start recording. */
export async function startNativeMeeting(bridge: NativeBridge, api: Pick<MeetingsApi, 'create'>, args: { id: string; title: string; noteId: string; source?: NativeSource }): Promise<void> {
  await api.create(args.id, args.title, 'native', args.noteId);
  await bridge.start(args.id, args.title, args.source ?? 'microphone');
}

/**
 * The Mac processes the recording (on device or with FastRouter, with its own consent
 * prompt) and returns a transcript and minutes. The page delivers them to the server,
 * which validates them again. Nothing is delivered if the Mac reports an error.
 * FastRouter sends are confirmed on the Mac, then reserved against the server's AI
 * budgets, and only then sent: a refused reservation sends nothing.
 */
export async function processNativeMeeting(bridge: NativeBridge, api: Pick<MeetingsApi, 'results' | 'reserve' | 'putChunk' | 'finalize' | 'process'>, args: {
  meetingId: string; engine: NativeEngine; spokenLocale: string; outputLanguage: keyof typeof LANGUAGE_NAMES;
}): Promise<Meeting> {
  // FastRouter and Sarvam send data off the Mac: confirmed there, reserved here, then sent. Sarvam may reserve no
  // text request when the minutes are written on the Mac.
  if (args.engine === 'server') return uploadToServer(bridge, api, args.meetingId);
  if (args.engine === 'fastrouter' || args.engine === 'sarvam') {
    const usage = await bridge.prepare(args.meetingId, args.engine);
    if (usage.audioSeconds > 0 || usage.textRequests > 0) await api.reserve(args.meetingId, usage);
  }
  const result = await bridge.process({ meetingId: args.meetingId, engine: args.engine, spokenLocale: args.spokenLocale, outputLanguage: LANGUAGE_NAMES[args.outputLanguage] });
  return api.results(args.meetingId, { transcript: result.transcript, minutes: result.minutes });
}

/** Whether this Mac can run an engine. Apple needs on-device speech and, for minutes, Apple Intelligence. */
export function engineAvailable(c: NativeCapabilities, engine: NativeEngine, serverReady = false): boolean {
  switch (engine) {
    case 'server': return serverReady;
    case 'apple': return c.onDevice.transcription && c.onDevice.minutes;
    case 'apple-transcript': return c.onDevice.transcription;
    case 'fastrouter': return c.fastRouterOnDevice;
    case 'sarvam': return !!c.sarvam;
  }
}
/** The engine to preselect: full Apple first, then the keyed providers, then Apple transcript only. */
export function firstEngine(c: NativeCapabilities, serverReady = false): NativeEngine {
  return (['server', 'apple', 'fastrouter', 'sarvam', 'apple-transcript'] as const).find(e => engineAvailable(c, e, serverReady)) ?? 'apple';
}
/** Why the full engines are missing, in words a person can act on. */
export function missingEngines(c: NativeCapabilities): string {
  const parts: string[] = [];
  if (!c.onDevice.minutes) parts.push(c.onDevice.transcription
    ? "Apple minutes need Apple Intelligence, which isn't ready on this Mac yet (System Settings → Apple Intelligence & Siri)."
    : "On-device speech isn't available on this Mac.");
  if (!c.fastRouterOnDevice && !c.sarvam) parts.push("To send from the Mac itself, add a FastRouter or Sarvam key in Mindmax → Settings…; or choose this server, which uses the key in AI settings.");
  return parts.join(' ');
}

const PIECE = 4 << 20; // within the server's 8 MiB chunk limit and the bridge's 4 MiB read limit
const hex = (b: ArrayBuffer) => [...new Uint8Array(b)].map(x => x.toString(16).padStart(2, '0')).join('');
/**
 * The 'server' engine: the Mac encodes the recording as one .m4a, the page uploads it as this meeting's audio
 * and asks the server to process it, so the provider and key in AI settings make the transcript and the minutes.
 * Pieces are idempotent on retry (same index, same bytes).
 */
export async function uploadToServer(bridge: NativeBridge, api: Pick<MeetingsApi, 'putChunk' | 'finalize' | 'process'>, meetingId: string,
  progress: (fraction: number) => void = () => {}): Promise<Meeting> {
  const { bytes } = await bridge.exportAudio(meetingId);
  const pieces = Math.ceil(bytes / PIECE);
  for (let i = 0; i < pieces; i++) {
    const data = await bridge.readAudio(meetingId, i * PIECE, Math.min(PIECE, bytes - i * PIECE));
    const sum = hex(await crypto.subtle.digest('SHA-256', data as BufferSource));
    await api.putChunk(meetingId, 0, i, new Blob([data as BlobPart], { type: 'audio/mp4' }), sum);
    progress((i + 1) / pieces);
  }
  await api.finalize(meetingId, [{ part: 0, chunks: pieces }]);
  return api.process(meetingId);
}
