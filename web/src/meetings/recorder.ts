import { levelOf, rms, type Level } from './format.ts';

export type RecorderState = 'idle' | 'recording' | 'paused' | 'stopped' | 'interrupted';
export type RecorderEvents = {
  /** Called in order for every chunk; must resolve once the chunk is stored locally. */
  onChunk: (part: number, index: number, blob: Blob) => Promise<void>;
  onState: (state: RecorderState) => void;
  onLevel: (value: number, level: Level) => void;
  onError: (message: string) => void;
};
const SLICE_MS = 10_000;

export const recordingSupported = () => typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia;

export function pickMimeType(): string {
  for (const type of ['audio/webm;codecs=opus', 'audio/webm', 'audio/mp4', 'audio/ogg;codecs=opus']) {
    if (MediaRecorder.isTypeSupported(type)) return type;
  }
  return '';
}

// One MediaRecorder per "part". If the recorder stops unexpectedly (device unplugged),
// everything captured so far is kept and a new part starts on resume, so a part is
// always a single valid container stream.
export class MeetingRecorder {
  private stream: MediaStream | null = null;
  private recorder: MediaRecorder | null = null;
  private context: AudioContext | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private chain: Promise<void> = Promise.resolve();
  private part = -1;
  private index = 0;
  private elapsedBefore = 0;
  private startedAt = 0;
  private state: RecorderState = 'idle';
  private readonly events: RecorderEvents;
  private deviceId: string | undefined;
  constructor(events: RecorderEvents) { this.events = events; }

  get parts(): number { return this.part + 1; }
  elapsedSeconds(): number {
    return (this.elapsedBefore + (this.state === 'recording' ? performance.now() - this.startedAt : 0)) / 1000;
  }
  private set(state: RecorderState) { this.state = state; this.events.onState(state); }

  async start(deviceId?: string): Promise<void> {
    this.deviceId = deviceId;
    await this.begin();
  }
  private async begin(): Promise<void> {
    this.stream = await navigator.mediaDevices.getUserMedia({ audio: deviceIdConstraint(this.deviceId) });
    const mimeType = pickMimeType();
    const recorder = new MediaRecorder(this.stream, mimeType ? { mimeType } : undefined);
    this.recorder = recorder;
    this.part++;
    this.index = 0;
    const part = this.part;
    recorder.ondataavailable = event => {
      if (event.data.size === 0) return;
      const index = this.index++;
      this.chain = this.chain.then(() => this.events.onChunk(part, index, event.data)).catch(() => this.events.onError('This browser could not save the recording. Stop and download is not available; free some storage.'));
    };
    recorder.onerror = () => this.interrupt('The recording was interrupted. Everything captured so far is kept.');
    this.stream.getAudioTracks().forEach(track => { track.onended = () => { if (this.state === 'recording' || this.state === 'paused') this.interrupt('The microphone stopped. Everything captured so far is kept.'); }; });
    this.watchLevel(this.stream);
    recorder.start(SLICE_MS);
    this.startedAt = performance.now();
    this.set('recording');
  }
  private watchLevel(stream: MediaStream) {
    this.context?.close().catch(() => {});
    if (this.timer) clearInterval(this.timer);
    const context = new AudioContext();
    const analyser = context.createAnalyser();
    analyser.fftSize = 1024;
    context.createMediaStreamSource(stream).connect(analyser);
    const samples = new Float32Array(analyser.fftSize);
    this.context = context;
    this.timer = setInterval(() => {
      if (this.state !== 'recording') return;
      analyser.getFloatTimeDomainData(samples);
      const value = rms(samples);
      this.events.onLevel(value, levelOf(value));
    }, 250);
  }
  private interrupt(message: string) {
    if (this.state === 'stopped' || this.state === 'interrupted') return;
    this.elapsedBefore += this.state === 'recording' ? performance.now() - this.startedAt : 0;
    try { if (this.recorder && this.recorder.state !== 'inactive') this.recorder.stop(); } catch { /* already stopped */ }
    this.release();
    this.set('interrupted');
    this.events.onError(message);
  }
  pause() {
    if (this.state !== 'recording' || !this.recorder) return;
    this.recorder.pause();
    this.elapsedBefore += performance.now() - this.startedAt;
    this.set('paused');
  }
  resume() {
    if (this.state !== 'paused' || !this.recorder) return;
    this.recorder.resume();
    this.startedAt = performance.now();
    this.set('recording');
  }
  /** After an interruption: start a new part on the same meeting. */
  async continueAfterInterruption(): Promise<void> {
    if (this.state !== 'interrupted') return;
    await this.begin();
  }
  /** Flushes the last chunk and resolves when every chunk has been stored locally. */
  async stop(): Promise<void> {
    const recorder = this.recorder;
    if (this.state === 'recording') this.elapsedBefore += performance.now() - this.startedAt;
    if (recorder && recorder.state !== 'inactive') {
      await new Promise<void>(resolve => { recorder.onstop = () => resolve(); recorder.stop(); });
    }
    await this.chain;
    this.release();
    this.set('stopped');
  }
  private release() {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
    this.stream?.getTracks().forEach(t => { t.onended = null; t.stop(); });
    this.stream = null;
    this.context?.close().catch(() => {});
    this.context = null;
  }
  dispose() { if (this.state === 'recording' || this.state === 'paused') { try { this.recorder?.stop(); } catch { /* ignore */ } } this.release(); }
}
const deviceIdConstraint = (id?: string): MediaTrackConstraints | boolean => id ? { deviceId: { exact: id } } : true;
