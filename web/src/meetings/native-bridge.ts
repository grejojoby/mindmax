// The macOS app hosts this web app and exposes a WKScriptMessageHandlerWithReply named
// `mindmaxNative` (docs/meeting-ai-contract.md, "Native bridge"). Browsers never have
// it, so everything here feature-detects and the web recorder is the fallback.

export type NativeCapabilities = { recorder: boolean; onDevice: { transcription: boolean; minutes: boolean }; fastRouterOnDevice: boolean; sarvam?: boolean; systemAudio?: boolean };
/** What the Mac records: the microphone, or the microphone and this Mac's audio output (calls, L1). */
export type NativeSource = 'microphone' | 'system';
export type NativeEvent =
  | { type: 'elapsed'; seconds: number }
  | { type: 'state'; state: 'recording' | 'paused' | 'stopped' }
  | { type: 'progress'; stage: 'transcribing' | 'minutes'; fraction?: number };
/** 'apple-transcript': on-device transcript only; the server's provider writes the minutes afterwards. */
export type NativeEngine = 'apple' | 'apple-transcript' | 'fastrouter' | 'sarvam' | 'server';
export type NativeResult = { transcript: unknown; minutes: unknown };
export type NativeStatus = { state: 'idle' | 'recording' | 'paused'; meetingId: string | null; seconds: number };
/** What the Mac keeps of a meeting it recorded (P4.8 parity). */
export type LocalAudio = { exists: boolean; bytes: number; keepAudio: boolean; audioDeleted: boolean };
export function parseLocalAudio(v: unknown): LocalAudio | null {
  if (!isObject(v) || typeof v.exists !== 'boolean') return null;
  if (!v.exists) return { exists: false, bytes: 0, keepAudio: false, audioDeleted: false };
  return typeof v.bytes === 'number' && v.bytes >= 0 && typeof v.keepAudio === 'boolean' && typeof v.audioDeleted === 'boolean'
    ? { exists: true, bytes: v.bytes, keepAudio: v.keepAudio, audioDeleted: v.audioDeleted } : null;
}

export interface Handler { postMessage(message: unknown): Promise<unknown> }
type Host = { webkit?: { messageHandlers?: { mindmaxNative?: Handler } } };

export class NativeError extends Error {
  code: string;
  constructor(code: string) { super(nativeMessage(code)); this.code = code; }
}
export function nativeMessage(code: string): string {
  if (code === 'permission-denied') return "Microphone access is blocked for Mindmax. Allow it in System Settings → Privacy & Security → Microphone, then try again.";
  if (code === 'cancelled') return 'Cancelled. Nothing was sent.';
  if (code === 'screen-recording-denied') return "Recording this Mac's audio needs Screen & System Audio Recording permission. Allow Mindmax in System Settings → Privacy & Security, then try again, or record the microphone only.";
  if (code === 'consent-off') return 'Sending to that provider is turned off in the Mac app (or it has no key). Turn it on in the Mac app\'s settings, or choose Apple on this Mac.';
  if (code === 'already-recording') return 'The Mac app is already recording another meeting.';
  if (code === 'not-recording') return 'The Mac app is not recording.';
  if (code === 'no-audio') return 'The Mac app has no recording for this meeting.';
  if (code === 'busy') return 'The Mac app is busy. Try again in a moment.';
  if (code === 'not-prepared' || code === 'unknown-command') return 'This version of the Mac app cannot check AI budgets before sending to FastRouter. Update the Mac app, or choose Apple on this Mac.';
  return `The Mac app could not finish this step (${code.replace(/[^\w .:-]/g, '').slice(0, 80) || 'unknown'}). Your recording stays on this Mac.`;
}

export const findHandler = (host: unknown = globalThis): Handler | null => {
  const handler = (host as Host).webkit?.messageHandlers?.mindmaxNative;
  return handler && typeof handler.postMessage === 'function' ? handler : null;
};

const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);

export function validCapabilities(v: unknown): v is NativeCapabilities {
  return isObject(v) && typeof v.recorder === 'boolean' && typeof v.fastRouterOnDevice === 'boolean'
    && isObject(v.onDevice) && typeof v.onDevice.transcription === 'boolean' && typeof v.onDevice.minutes === 'boolean'
    && (v.sarvam === undefined || typeof v.sarvam === 'boolean') && (v.systemAudio === undefined || typeof v.systemAudio === 'boolean');
}
export function parseEvent(detail: unknown): NativeEvent | null {
  if (!isObject(detail)) return null;
  if (detail.type === 'elapsed' && typeof detail.seconds === 'number' && Number.isFinite(detail.seconds) && detail.seconds >= 0) return { type: 'elapsed', seconds: detail.seconds };
  if (detail.type === 'state' && ['recording', 'paused', 'stopped'].includes(detail.state as string)) return { type: 'state', state: detail.state as 'recording' | 'paused' | 'stopped' };
  if (detail.type === 'progress' && (detail.stage === 'transcribing' || detail.stage === 'minutes')) {
    const f = detail.fraction;
    return { type: 'progress', stage: detail.stage, fraction: typeof f === 'number' && f >= 0 && f <= 1 ? f : undefined };
  }
  return null;
}

export class NativeBridge {
  private readonly handler: Handler;
  constructor(handler: Handler) { this.handler = handler; }

  /** Returns a bridge when the page runs inside the Mac app and it answers `capabilities`. */
  static async detect(host: unknown = globalThis): Promise<{ bridge: NativeBridge; capabilities: NativeCapabilities } | null> {
    const handler = findHandler(host);
    if (!handler) return null;
    const bridge = new NativeBridge(handler);
    try {
      const capabilities = await bridge.call('capabilities');
      return validCapabilities(capabilities) && capabilities.recorder ? { bridge, capabilities } : null;
    } catch { return null; }
  }

  async call(cmd: string, args: Record<string, unknown> = {}): Promise<unknown> {
    const reply = await this.handler.postMessage({ cmd, ...args });
    if (isObject(reply) && typeof reply.error === 'string') throw new NativeError(reply.error);
    return reply;
  }
  /** Asked on page load so a reload can restore the recording UI. Older apps without it read as idle. */
  async status(): Promise<NativeStatus> {
    try {
      const r = await this.call('record.status');
      if (isObject(r) && ['idle', 'recording', 'paused'].includes(r.state as string)) {
        return { state: r.state as NativeStatus['state'], meetingId: typeof r.meetingId === 'string' ? r.meetingId : null, seconds: typeof r.seconds === 'number' && r.seconds >= 0 ? r.seconds : 0 };
      }
    } catch { /* not supported */ }
    return { state: 'idle', meetingId: null, seconds: 0 };
  }
  async start(meetingId: string, title: string, source: NativeSource = 'microphone'): Promise<void> {
    await this.call('record.start', source === 'system' ? { meetingId, title, source } : { meetingId, title });
  }
  async pause(): Promise<void> { await this.call('record.pause'); }
  async resume(): Promise<void> { await this.call('record.resume'); }
  async stop(): Promise<{ durationSeconds: number; chunks: number }> {
    const r = await this.call('record.stop');
    if (!isObject(r) || typeof r.durationSeconds !== 'number' || typeof r.chunks !== 'number') throw new NativeError('bad-reply');
    return { durationSeconds: r.durationSeconds, chunks: r.chunks };
  }
  /**
   * FastRouter only: the Mac checks its consent and asks the user, then reports what it will send so the page can
   * reserve it against the server's budgets before `process`.
   */
  async prepare(meetingId: string, engine: 'fastrouter' | 'sarvam' = 'fastrouter'): Promise<{ audioSeconds: number; textRequests: number }> {
    const r = await this.call('process.prepare', engine === 'sarvam' ? { meetingId, engine } : { meetingId });
    const whole = (n: unknown): n is number => typeof n === 'number' && Number.isInteger(n) && n >= 0;
    if (!isObject(r) || !whole(r.audioSeconds) || !whole(r.textRequests)) throw new NativeError('bad-reply');
    return { audioSeconds: r.audioSeconds, textRequests: r.textRequests };
  }
  /** What the Mac keeps for a meeting it recorded; null from an older app without local-audio commands. */
  async localAudio(meetingId: string): Promise<LocalAudio | null> {
    try { return parseLocalAudio(await this.call('local.audio', { meetingId })); } catch { return null; }
  }
  async keepLocalAudio(meetingId: string, keep: boolean): Promise<LocalAudio | null> { return parseLocalAudio(await this.call('local.keep', { meetingId, keep })); }
  async deleteLocalAudio(meetingId: string): Promise<LocalAudio | null> { return parseLocalAudio(await this.call('local.deleteAudio', { meetingId })); }
  /** Removes everything the Mac holds for the meeting (after it was deleted on the server). */
  async deleteLocal(meetingId: string): Promise<void> { await this.call('local.delete', { meetingId }); }
  /** Tells the Mac the workspace's audio retention (days after the transcript, or null to keep). Older apps ignore it. */
  async setRetention(days: number | null): Promise<void> { try { await this.call('local.retention', { days }); } catch { /* older app */ } }
  /** Encodes the recording as one .m4a on the Mac for upload to this server (the 'server' engine). */
  async exportAudio(meetingId: string): Promise<{ bytes: number; durationSeconds: number }> {
    const r = await this.call('audio.export', { meetingId });
    if (!isObject(r) || typeof r.bytes !== 'number' || !Number.isSafeInteger(r.bytes) || r.bytes <= 0 || typeof r.durationSeconds !== 'number') throw new NativeError('bad-reply');
    return { bytes: r.bytes, durationSeconds: r.durationSeconds };
  }
  /** One piece of the exported file. */
  async readAudio(meetingId: string, offset: number, length: number): Promise<Uint8Array> {
    const r = await this.call('audio.read', { meetingId, offset, length });
    if (!isObject(r) || typeof r.data !== 'string' || typeof r.length !== 'number') throw new NativeError('bad-reply');
    const bin = atob(r.data);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    if (out.length !== r.length) throw new NativeError('bad-reply');
    return out;
  }
  /** Runs transcription and minutes on the Mac. The result is handed to the page to deliver. */
  async process(args: { meetingId: string; engine: NativeEngine; spokenLocale: string; outputLanguage: 'English' | 'Hindi' | 'Hinglish' }): Promise<NativeResult> {
    const r = await this.call('process', args);
    if (!isObject(r) || !isObject(r.transcript)) throw new NativeError('bad-reply');
    return { transcript: r.transcript, minutes: r.minutes === undefined ? null : r.minutes };
  }
}

/** Subscribes to `mindmax-native` window events. Returns an unsubscribe function. */
export function onNativeEvent(listener: (event: NativeEvent) => void, target: Pick<EventTarget, 'addEventListener' | 'removeEventListener'> = window): () => void {
  const handle = (e: Event) => { const event = parseEvent((e as CustomEvent).detail); if (event) listener(event); };
  target.addEventListener('mindmax-native', handle);
  return () => target.removeEventListener('mindmax-native', handle);
}
