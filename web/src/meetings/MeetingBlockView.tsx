import { NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react';
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { ApiError, meetingsApi, textModel, type Meeting, type OutputLanguage, type Settings } from './api.ts';
import { LEVEL_TEXT, OUTPUT_LANGUAGES, STATUS_LABEL, AUDIO_ACCEPT, audioRetentionText, defaultMeetingTitle, formatBytes, formatClock, isBusy, validateAudioFile, waitingText } from './format.ts';
import { meetingHost } from './host.ts';
import { indexedDbChunks } from './local-chunks.ts';
import { NativeBridge, NativeError, onNativeEvent, nativeMessage, type LocalAudio, type NativeCapabilities, type NativeEngine, type NativeEvent, type NativeSource } from './native-bridge.ts';
import { MenuButton, type MenuItem } from '../ui/Menu';
import { engineAvailable, firstEngine, missingEngines, processNativeMeeting, startNativeMeeting } from './native-flow.ts';
import { RecordingSession, registerSession, sessions, trackUpload, uploadFor, watchSessions } from './session.ts';
import { ChunkUploader, memoryChunks, resumeFromLocal, splitFile } from './uploader.ts';
import { MeetingBlockNode } from '../notes/meeting-node.ts';
import { TranscriptEditor } from './TranscriptEditor.tsx';
import './meetings.css';

const api = meetingsApi();
const store = indexedDbChunks();
let nativePromise: Promise<{ bridge: NativeBridge; capabilities: NativeCapabilities } | null> | null = null;
const detectNative = () => (nativePromise ??= NativeBridge.detect());

type NativePhase = 'idle' | 'recording' | 'paused' | 'stopping' | 'processing';

function useSession(id: string | null) {
  const get = () => (id ? sessions.get(id) ?? null : null);
  const session = useSyncExternalStore(watchSessions, get);
  const snapshot = useSyncExternalStore(
    useCallback((fn: () => void) => (session ? session.subscribe(fn) : () => {}), [session]),
    () => session?.snapshot ?? null,
  );
  return { session, snapshot };
}

export function MeetingBlockView(props: NodeViewProps) {
  const meetingId: string | null = props.node.attrs.meetingId ?? null;
  const editable = props.editor.isEditable;
  const [meeting, setMeeting] = useState<Meeting | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [native, setNative] = useState<{ bridge: NativeBridge; capabilities: NativeCapabilities } | null>(null);
  const [title, setTitle] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [language, setLanguage] = useState<OutputLanguage>('en');
  const upload = useSyncExternalStore(watchSessions, () => uploadFor(meetingId));
  const wasUploading = useRef(false);
  const [localPending, setLocalPending] = useState(false);
  const [engine, setEngine] = useState<NativeEngine>('apple');
  // L1: what the Mac records, the microphone or the microphone and this Mac's sound (for calls).
  const [nativeSource, setNativeSource] = useState<NativeSource>('microphone');
  const [spoken, setSpoken] = useState('auto');
  const [nativePhase, setNativePhase] = useState<NativePhase>('idle');
  const [nativeElapsed, setNativeElapsed] = useState(0);
  const [nativeProgress, setNativeProgress] = useState('');
  const [deleted, setDeleted] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  // Audio this Mac keeps for a meeting it recorded (P4.8 parity); null when not in the Mac app or not supported.
  const [localAudio, setLocalAudio] = useState<LocalAudio | null>(null);
  const [trashMinutes, setTrashMinutes] = useState(true);
  const [editingTranscript, setEditingTranscript] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const errorRef = useRef<HTMLParagraphElement>(null);
  const { session, snapshot } = useSession(meetingId);
  const noteId = meetingHost.savedNoteId();

  // The first engine this Mac can run: Apple (transcript and minutes), FastRouter, Sarvam, then Apple transcript only.
  useEffect(() => { void detectNative().then(n => { setNative(n); if (n) setEngine(firstEngine(n.capabilities, serverReadyRef.current)); }); }, []);
  useEffect(() => { const c = new AbortController(); api.settings(c.signal).then(setSettings, () => {}); return () => c.abort(); }, []);
  useEffect(() => { if (error) errorRef.current?.focus(); }, [error]);

  const load = useCallback(async (signal?: AbortSignal) => {
    if (!meetingId) return null;
    try { const m = await api.get(meetingId, signal); setMeeting(m); return m; }
    catch (e) {
      if (signal?.aborted) return null;
      if (e instanceof ApiError && e.status === 404) { setDeleted(true); return null; }
      setError(e instanceof Error ? e.message : 'Could not load this meeting.'); return null;
    }
  }, [meetingId]);
  useEffect(() => { setMeeting(null); const c = new AbortController(); void load(c.signal); return () => c.abort(); }, [load, session]);
  // Poll while a job runs.
  useEffect(() => {
    if (!meeting || !isBusy(meeting.status)) return;
    const c = new AbortController();
    const timer = setTimeout(() => void load(c.signal), 3000);
    return () => { clearTimeout(timer); c.abort(); };
  }, [meeting, load]);
  // Audio saved in this browser for a meeting the server never got to finalize.
  useEffect(() => {
    if (!meetingId || session || !meeting || meeting.audioReady || meeting.source === 'native') { setLocalPending(false); return; }
    let live = true;
    void store.list(meetingId).then(list => { if (live) setLocalPending(list.length > 0); }, () => {});
    return () => { live = false; };
  }, [meetingId, session, meeting]);
  // Reload when an upload (possibly started by an earlier copy of this block) ends.
  useEffect(() => { if (upload) wasUploading.current = true; else if (wasUploading.current) { wasUploading.current = false; void load(); } }, [upload, load]);
  useEffect(() => { if (meeting?.minutes) setLanguage(meeting.minutes.language); }, [meeting?.minutes]);

  const appleOk = !!native && native.capabilities.onDevice.transcription && native.capabilities.onDevice.minutes;
  // This server's provider (the key in AI settings) can process a Mac recording once its audio is uploaded.
  const serverReady = !!settings?.keyConfigured;
  const serverReadyRef = useRef(serverReady); serverReadyRef.current = serverReady;
  useEffect(() => { if (native && serverReady && engine !== 'server' && !engineAvailable(native.capabilities, engine)) setEngine('server'); }, [native, serverReady]);
  // The Mac follows the workspace's audio retention for its own recordings.
  useEffect(() => { if (native && settings) void native.bridge.setRetention(settings.audioRetentionDays ?? null); }, [native, settings?.audioRetentionDays]);
  useEffect(() => {
    if (!native || !meetingId || meeting?.source !== 'native' || nativePhase !== 'idle') { setLocalAudio(null); return; }
    let live = true;
    void native.bridge.localAudio(meetingId).then(a => { if (live) setLocalAudio(a); });
    return () => { live = false; };
  }, [native, meetingId, meeting?.source, meeting?.status, nativePhase]);
  const host = settings?.providerHost || 'the provider';
  const blocked = !editable ? 'Open this note to use the meeting.' : !noteId ? 'Save this note first, then add a meeting to it.' : !meetingHost.online() ? 'Meetings need a connection to the server.' : '';

  async function attach(id: string) { props.updateAttributes({ meetingId: id }); }
  async function guard(task: () => Promise<void>) {
    setBusy(true); setError('');
    try { await task(); } catch (e) { setError(e instanceof NativeError ? nativeMessage(e.code) : e instanceof Error ? e.message : 'Something went wrong.'); }
    finally { setBusy(false); }
  }

  const startWeb = () => guard(async () => {
    const id = crypto.randomUUID();
    const s = new RecordingSession(id, api, store);
    await s.begin(title.trim() || defaultMeetingTitle(), noteId!);
    registerSession(s);
    await attach(id);
  });

  const uploadFile = (file: File) => guard(async () => {
    const problem = validateAudioFile(file);
    if (problem) throw new Error(problem);
    const id = crypto.randomUUID();
    const blobs = splitFile(file);
    await api.create(id, title.trim() || file.name.replace(/\.[^.]+$/, '').slice(0, 280) || defaultMeetingTitle(), 'upload', noteId!);
    await attach(id);
    trackUpload(id, { name: file.name, state: { saved: 0, total: blobs.length, stalled: '' } });
    try {
      const up = new ChunkUploader({ meetingId: id, api, store: memoryChunks(), onState: state => trackUpload(id, { name: file.name, state }) });
      for (let i = 0; i < blobs.length; i++) await up.add(0, i, blobs[i]);
      await up.drain();
      await api.finalize(id, [{ part: 0, chunks: blobs.length }]);
    } finally { trackUpload(id, null); }
  });

  const finishLocal = () => guard(async () => {
    const id = meetingId!;
    const up = new ChunkUploader({ meetingId: id, api, store, onState: state => trackUpload(id, { name: meeting?.title ?? '', state }) });
    trackUpload(id, { name: meeting?.title ?? '', state: up.state });
    try {
      const parts = await resumeFromLocal(meetingId!, api, store, up);
      await api.finalize(meetingId!, parts);
      await store.clear(id);
    } finally { trackUpload(id, null); }
  });

  async function run(action: () => Promise<Meeting>) {
    await guard(async () => {
      try { setMeeting(await action()); }
      catch (e) {
        if (e instanceof ApiError && e.code === 'settings_required') throw new Error(waitingText(e.waiting) || e.message);
        void load(); throw e;
      }
    });
  }

  // ---- Mac app ----
  // After a page reload, ask the Mac whether it is still recording this meeting.
  useEffect(() => {
    if (!native || !meetingId) return;
    let live = true;
    void native.bridge.status().then(st => { if (live && st.meetingId === meetingId && st.state !== 'idle') { setNativePhase(st.state); setNativeElapsed(st.seconds); } });
    return () => { live = false; };
  }, [native, meetingId]);
  useEffect(() => {
    if (!native) return;
    return onNativeEvent((event: NativeEvent) => {
      if (event.type === 'elapsed') setNativeElapsed(event.seconds);
      else if (event.type === 'state') setNativePhase(p => (event.state === 'stopped' ? (p === 'recording' || p === 'paused' ? 'stopping' : p) : event.state));
      else setNativeProgress(`${event.stage === 'transcribing' ? 'Transcribing' : 'Writing minutes'} (the Mac app is working)${event.fraction !== undefined ? ` · ${Math.round(event.fraction * 100)}%` : ''}`);
    });
  }, [native]);

  const startNative = () => guard(async () => {
    const id = crypto.randomUUID();
    const t = title.trim() || defaultMeetingTitle();
    await startNativeMeeting(native!.bridge, api, { id, title: t, noteId: noteId!, source: nativeSource });
    setNativeElapsed(0); setNativePhase('recording');
    await attach(id);
  });
  const stopNative = () => guard(async () => {
    setNativePhase('stopping');
    try { await native!.bridge.stop(); setNativePhase('idle'); } catch (e) { setNativePhase('recording'); throw e; }
  });
  const processNative = () => guard(async () => {
    setNativePhase('processing'); setNativeProgress('');
    try {
      setMeeting(await processNativeMeeting(native!.bridge, api, { meetingId: meetingId!, engine, spokenLocale: spoken, outputLanguage: language }));
    } finally { setNativePhase('idle'); setNativeProgress(''); }
  });

  // ---- views ----
  const privacy = native
    ? 'Recording stays on this Mac. Choose how it is processed afterwards.'
    : settings?.speechProvider === 'sarvam' && settings.sarvamKeyConfigured ? <>Audio stays on this server until you choose Prepare transcript. Preparing sends the audio to <strong>{settings.speechHost}</strong> using <strong>{settings.sarvamModel}</strong>.</>
    : settings?.speechProvider !== 'sarvam' && settings?.keyConfigured ? <>Audio stays on this server until you choose Prepare transcript. Preparing sends the audio to <strong>{host}</strong> using <strong>{settings.transcriptionModel}</strong>.</>
    : 'No provider is set up. You can still record; the audio is kept on this server.';
  const settingsLink = <button type="button" className="secondary" onClick={() => meetingHost.openSettings()}>Open AI settings</button>;
  const failure = <p ref={errorRef} tabIndex={-1} role="alert" className="mt-alert">{error}</p>;

  let body: React.ReactNode;
  let headStatus = '';
  const headMenu: MenuItem[] = [];
  if (!meetingId) {
    body = <>
      {editable && <>
        {/* One row: title, source (Mac), Record, Upload (compact block, review 30 Nov 2026). */}
        <div className="mt-row">
          <span className="mt-field mt-field-wide"><label className="mt-sr" htmlFor={`mt-title-${props.getPos?.() ?? 'x'}`}>Meeting title</label>
          <input id={`mt-title-${props.getPos?.() ?? 'x'}`} type="text" maxLength={280} value={title} placeholder="Meeting title" onChange={e => setTitle(e.target.value)} autoComplete="off" /></span>
          {native?.capabilities.systemAudio && <span className="mt-field"><label className="mt-sr" htmlFor="mt-source">Record</label>
            <select id="mt-source" value={nativeSource} onChange={e => setNativeSource(e.target.value as NativeSource)}>
              <option value="microphone">Microphone</option>
              <option value="system">Microphone + Mac sound (calls)</option>
            </select></span>}
          <span className="mt-row-action">
            {native ? <button type="button" className="primary mt-rec" disabled={busy || !!blocked} onClick={() => void startNative()}><span className="mt-recdot still-red" aria-hidden="true" />Record</button>
              : typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia && <button type="button" className="primary mt-rec" disabled={busy || !!blocked} onClick={() => void startWeb()}><span className="mt-recdot still-red" aria-hidden="true" />{busy ? 'Starting…' : 'Record'}</button>}
            <button type="button" className="secondary" disabled={busy || !!blocked} onClick={() => picker.current?.click()}>Upload</button>
            <input ref={picker} type="file" accept={AUDIO_ACCEPT} hidden onChange={e => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void uploadFile(f); }} />
          </span>
        </div>
        <p className="mt-hint">{nativeSource === 'system' && native ? 'Tell everyone on the call that you are recording. macOS asks for Screen & System Audio Recording permission the first time. ' : ''}Up to 2 hours. {privacy}</p>
        {blocked && <p role="status" className="mt-hint">{blocked}</p>}
        {error && failure}
      </>}
      {!editable && <p className="mt-hint">{privacy}</p>}
    </>;
  } else if (deleted) {
    body = <>
      <p role="status">This meeting was deleted.</p>
      {error && failure}
      {editable && <div className="mt-actions"><button type="button" className="secondary" onClick={() => props.deleteNode()}>Remove from note</button></div>}
    </>;
  } else if (session && snapshot) {
    const paused = snapshot.recorder === 'paused', interrupted = snapshot.recorder === 'interrupted';
    body = <>
      {/* Compact recording bar (review, 30 Nov 2026): red dot, small timer, status, Pause and Stop on one line. */}
      <div className="mt-recbar">
        <span className={'mt-recdot' + (snapshot.phase !== 'live' || paused || interrupted ? ' still' : '')} aria-hidden="true" />
        {snapshot.phase === 'live' && <span className="mt-timer" role="timer" aria-label={`Elapsed time ${formatClock(snapshot.elapsed)}`}>{formatClock(snapshot.elapsed)}</span>}
        <span className="mt-recstate">{snapshot.phase === 'finishing' ? 'Saving the recording…' : interrupted ? 'Interrupted' : paused ? 'Paused' : 'Recording'}</span>
        {snapshot.phase === 'live' && <span className="mt-recactions">
          {interrupted ? <button type="button" className="secondary" onClick={() => void session.continueAfterInterruption()}>Continue</button>
            : <button type="button" className="secondary" onClick={() => (paused ? session.resume() : session.pause())}>{paused ? 'Resume' : 'Pause'}</button>}
          <button type="button" className="mt-stop" onClick={() => void session.stop()}><span className="mt-stopicon" aria-hidden="true" />{interrupted ? 'Stop and save' : 'Stop'}</button>
        </span>}
      </div>
      {snapshot.phase === 'live' && <>
        <meter id="mt-level" className="mt-level" min={0} max={0.2} low={0.004} optimum={0.1} value={Math.min(snapshot.levelValue, 0.2)} aria-label={`Input level: ${LEVEL_TEXT[snapshot.level]}`} />
        {snapshot.silent && snapshot.recorder === 'recording' && <p role="status" className="mt-alert">No sound detected. Check the microphone.</p>}
      </>}
      <p className="mt-hint">{snapshot.upload.total > 0 ? `Saved on this server: ${snapshot.upload.saved} of ${snapshot.upload.total} parts. ` : ''}Each part is also kept in this browser until the recording is complete. Keep this page open.</p>
      {snapshot.error && <p ref={errorRef} tabIndex={-1} role="alert" className="mt-alert">{snapshot.error}</p>}
      {snapshot.phase === 'finishing' && snapshot.error && <div className="mt-actions"><button type="button" className="primary" onClick={() => void session.retry()}>Retry saving</button></div>}
    </>;
  } else if (!meeting) {
    body = error ? <>{failure}<div className="mt-actions"><button type="button" className="secondary" onClick={() => void load()}>Retry</button></div></> : <p role="status">Loading meeting…</p>;
  } else {
    const t = meeting.transcript, m = meeting.minutes;
    headStatus = (meeting.source === 'native' && meeting.status === 'recording' ? 'On this Mac' : STATUS_LABEL[meeting.status])
      + (meeting.durationSeconds ? ` · ${formatClock(meeting.durationSeconds)}` : '') + (meeting.audioReady ? ` · ${formatBytes(meeting.audioBytes)}` : '');
    const failed = meeting.status === 'failed' ? meeting.job : null;
    const needsTranscript = meeting.audioReady && !t && !meeting.audioDeletedAt;
    const retention = audioRetentionText(meeting, settings?.audioRetentionDays);
    const audioHere = meeting.source !== 'native' && meeting.audioReady && !meeting.audioDeletedAt;
    const waitingT = needsTranscript && meeting.waiting.length > 0;
    const waitingM = !!t && !m && meeting.waiting.length > 0;
    // Rarely used actions live in the header's ⋯ menu (compact block, review 30 Nov 2026).
    if (audioHere && editable && !isBusy(meeting.status)) headMenu.push(
      { label: meeting.keepAudio ? '✓ Keep audio on this server' : 'Keep audio on this server', disabled: busy, onSelect: () => void run(() => api.keepAudio(meeting.id, !meeting.keepAudio)) },
      { label: 'Delete audio now…', disabled: busy, onSelect: () => { if (window.confirm("Delete this meeting's audio now? The transcript and minutes stay. This cannot be undone.")) void run(() => api.deleteAudio(meeting.id)); } });
    if (native && meetingId && localAudio?.exists && localAudio.bytes > 0 && !localAudio.audioDeleted && editable) headMenu.push(
      { label: localAudio.keepAudio ? '✓ Keep audio on this Mac' : 'Keep audio on this Mac', disabled: busy, onSelect: () => void guard(async () => setLocalAudio(await native.bridge.keepLocalAudio(meetingId, !localAudio.keepAudio))) },
      { label: 'Delete audio on this Mac…', disabled: busy, onSelect: () => { if (window.confirm("Delete this meeting's audio from this Mac now? The transcript and minutes stay. This cannot be undone.")) void guard(async () => setLocalAudio(await native.bridge.deleteLocalAudio(meetingId))); } });
    if (editable && !isBusy(meeting.status) && !upload && !confirmDelete) headMenu.push(
      { label: 'Delete meeting…', danger: true, separatorBefore: headMenu.length > 0, disabled: busy, onSelect: () => { setTrashMinutes(true); setConfirmDelete(true); } });
    body = <>
      {t?.editedAt && <p className="mt-hint">Transcript corrected {new Date(t.editedAt).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })}</p>}
      {retention && <p className="mt-hint">{retention}</p>}
      {meeting.status === 'audio_deleted' && <p className="mt-hint">The audio was deleted before a transcript was made.</p>}
      {upload && <p role="status">Uploading {upload.name}: {upload.state.saved} of {upload.state.total} parts. Keep this page open.{upload.state.stalled && ` ${upload.state.stalled}`}</p>}
      {isBusy(meeting.status) && <p role="status">{meeting.status === 'queued' ? 'Queued. Waiting for the server to start.' : meeting.status === 'preparing_transcript' ? 'Preparing the transcript. This can take several minutes for a long recording.' : 'Writing the minutes.'}</p>}
      {localPending && !upload && <div className="mt-panel"><p><strong>This recording was not finished.</strong> Its audio is saved in this browser.</p><div className="mt-actions"><button type="button" className="primary" disabled={busy} onClick={() => void finishLocal()}>Finish uploading</button></div></div>}
      {!meeting.audioReady && meeting.source !== 'native' && !localPending && !upload && <p role="alert" className="mt-alert">This recording was not finished and its audio is not on this browser, so it has no transcript.</p>}
      {failed && <div role="alert" className="mt-alert"><p><strong>{failed.kind === 'transcribe' ? 'The transcript could not be prepared.' : 'The minutes could not be written.'}</strong> {failed.errorMessage}</p>
        <div className="mt-actions">
          {(failed.errorCode === 'consent_required' || failed.errorCode === 'not_configured') && settingsLink}
          <button type="button" className="secondary" disabled={busy} onClick={() => void run(() => failed.kind === 'transcribe' ? api.process(meeting.id) : api.minutes(meeting.id, (failed.language as OutputLanguage) || 'en'))}>Try again</button></div></div>}
      {needsTranscript && !isBusy(meeting.status) && <div className="mt-panel">
        {settings?.speechProvider === 'sarvam'
          ? <p>Send {formatBytes(meeting.audioBytes)} of audio to <strong>{settings.speechHost}</strong> for transcription with <strong>{settings.sarvamModel}</strong>. Sarvam separates speakers (Speaker 1, Speaker 2…) and returns times; it does not know who they are.</p>
          : <p>Send {formatBytes(meeting.audioBytes)} of audio to <strong>{host}</strong> for transcription with <strong>{settings?.transcriptionModel ?? 'the configured model'}</strong>. The provider returns text only: no speaker names and no exact times.</p>}
        {waitingT && <p role="status">{waitingText(meeting.waiting)} Your audio stays saved on this server and nothing has been sent.</p>}
        <div className="mt-actions"><button type="button" className="primary" disabled={busy || waitingT || !editable} onClick={() => void run(() => api.process(meeting.id))}>Send audio and prepare transcript</button>{waitingT && settingsLink}</div>
      </div>}
      {t && editingTranscript && <TranscriptEditor meeting={meeting} api={api} onSaved={next => { setMeeting(next); setEditingTranscript(false); }} onClose={() => setEditingTranscript(false)} />}
      {t && !editingTranscript && editable && !isBusy(meeting.status) && <div className="mt-actions"><button type="button" className="secondary" disabled={busy} onClick={() => setEditingTranscript(true)}>Edit transcript</button></div>}
      {m && meeting.minutesStale && <p role="status" className="mt-alert">The transcript was corrected after these minutes were written. Regenerate the minutes to update them and the minutes note.</p>}
      {/* Mac recordings too: once their transcript is here, the server's provider can write the minutes from its text. */}
      {t && !isBusy(meeting.status) && <div className="mt-panel">
        <div className="mt-row">
        <span className="mt-field"><label htmlFor="mt-lang">Minutes in</label>
        <select id="mt-lang" value={language} onChange={e => setLanguage(e.target.value as OutputLanguage)} disabled={busy}>{OUTPUT_LANGUAGES.map(l => <option key={l.value} value={l.value}>{l.label}</option>)}</select></span>
        <span className="mt-row-action"><button type="button" className="primary" disabled={busy || waitingM || !editable || (!!m && language === m.language && !meeting.minutesStale)}
          onClick={() => { if (!m || window.confirm('Write the minutes again? A note you edited is kept and the new minutes go in a new note.')) void run(() => api.minutes(meeting.id, language)); }}>{m ? 'Regenerate minutes' : 'Write minutes'}</button>{waitingM && settingsLink}</span>
        </div>
        <p className="mt-hint">{m ? 'Regenerating' : 'Writing'} the minutes sends the transcript text to {settings?.textHost || host} ({(settings && textModel(settings)) || 'the summary model'}). Audio is not sent again.</p>
        {waitingM && <p role="status" className="mt-hint">{waitingText(meeting.waiting)} Nothing has been sent.</p>}
      </div>}
      {meeting.minutesNoteId && <div className="mt-actions"><button type="button" className="primary" onClick={() => meetingHost.openNote(meeting.minutesNoteId!)}>Open minutes note</button></div>}
      {meeting.source === 'native' && !m && !t && native && editable && <div className="mt-panel">
        {nativePhase === 'recording' || nativePhase === 'paused' || nativePhase === 'stopping' ? <>
          <div className="mt-recbar">
            <span className={'mt-recdot' + (nativePhase !== 'recording' ? ' still' : '')} aria-hidden="true" />
            <span className="mt-timer" role="timer" aria-label={`Elapsed time ${formatClock(nativeElapsed)}`}>{formatClock(nativeElapsed)}</span>
            <span className="mt-recstate">{nativePhase === 'paused' ? 'Paused' : nativePhase === 'stopping' ? 'Stopping…' : 'Recording on this Mac'}</span>
            <span className="mt-recactions">
              <button type="button" className="secondary" disabled={busy} onClick={() => void guard(async () => { if (nativePhase === 'paused') { await native.bridge.resume(); setNativePhase('recording'); } else { await native.bridge.pause(); setNativePhase('paused'); } })}>{nativePhase === 'paused' ? 'Resume' : 'Pause'}</button>
              <button type="button" className="mt-stop" disabled={busy} onClick={() => void stopNative()}><span className="mt-stopicon" aria-hidden="true" />Stop</button>
            </span>
          </div>
        </> : <>
          <div className="mt-row">
          <span className="mt-field mt-field-wide"><label htmlFor="mt-engine">Process with</label>
          <select id="mt-engine" value={engine} onChange={e => setEngine(e.target.value as NativeEngine)} disabled={nativePhase === 'processing'}>
            {serverReady && <option value="server">{`${settings?.textHost || settings?.providerHost || 'This server'}, with the key in AI settings (uploads the audio)`}</option>}
            {appleOk && <option value="apple">Apple, on this Mac</option>}
            {native.capabilities.fastRouterOnDevice && <option value="fastrouter">FastRouter (the Mac app asks before sending)</option>}
            {native.capabilities.sarvam && <option value="sarvam">Sarvam, with speaker labels (the Mac app asks before sending)</option>}
            {native.capabilities.onDevice.transcription && <option value="apple-transcript">Apple transcript only, on this Mac (minutes afterwards)</option>}
            {!serverReady && !engineAvailable(native.capabilities, 'apple-transcript') && !appleOk && !native.capabilities.fastRouterOnDevice && !native.capabilities.sarvam && <option value="">No processing engine is ready</option>}
          </select></span>
          <span className="mt-field"><label htmlFor="mt-spoken">Spoken</label>
          <select id="mt-spoken" value={spoken} onChange={e => setSpoken(e.target.value)} disabled={nativePhase === 'processing'}><option value="auto">Auto</option><option value="en-IN">English (India)</option><option value="en-US">English (US)</option><option value="hi-IN">Hindi</option></select></span>
          <span className="mt-field"><label htmlFor="mt-nlang">Minutes in</label>
          <select id="mt-nlang" value={language} onChange={e => setLanguage(e.target.value as OutputLanguage)} disabled={nativePhase === 'processing'}>{OUTPUT_LANGUAGES.map(l => <option key={l.value} value={l.value}>{l.label}</option>)}</select></span>
          <button type="button" className="primary mt-row-action" disabled={busy || nativePhase === 'processing' || !engineAvailable(native.capabilities, engine, serverReady)} onClick={() => void processNative()}>{nativePhase === 'processing' ? 'Processing…' : engine === 'apple-transcript' ? 'Transcribe' : 'Transcribe and summarize'}</button>
          </div>
          <p className="mt-hint">{engine === 'server' ? `The recording is uploaded to this server, which sends it to ${settings?.providerHost || 'the provider'} for the transcript and then the minutes, as for a browser recording. The permissions in AI settings apply.`
            : engine === 'apple' ? 'The audio stays on this Mac. Only the finished transcript and minutes are saved to this server.'
            : engine === 'apple-transcript' ? 'The audio stays on this Mac. The transcript is saved to this server; then write the minutes with the provider in AI settings.'
            : `The Mac app asks before sending to ${engine === 'sarvam' ? 'Sarvam' : 'FastRouter'}. Only the finished transcript and minutes are saved to this server.`}</p>
          {nativeProgress && <p role="status">{nativeProgress}</p>}
          {!native.capabilities.onDevice.minutes && engine !== 'server' && <p className="mt-hint">{missingEngines(native.capabilities)}</p>}
        </>}
      </div>}
      {meeting.source === 'native' && !m && !native && <p className="mt-hint">This meeting was recorded in the Mac app and has no results yet. Finish it there.</p>}
      {native && meetingId && localAudio?.exists && (localAudio.bytes > 0 || localAudio.audioDeleted) && <p className="mt-hint">{localAudio.audioDeleted || localAudio.bytes === 0 ? 'The audio on this Mac has been deleted.'
        : `${formatBytes(localAudio.bytes)} of audio on this Mac · ${localAudio.keepAudio || settings?.audioRetentionDays == null ? 'kept until you delete it' : `deleted ${settings.audioRetentionDays} days after the transcript`}`}</p>}
      {editable && !isBusy(meeting.status) && !upload && (confirmDelete ? <div className="mt-panel" role="group" aria-label="Delete meeting">
        <p>Delete this meeting from the server? Its audio, transcript and minutes data are removed and cannot be restored.{meeting.source === 'native' ? (native ? ' Its audio on this Mac is deleted too.' : ' Audio kept in the Mac app is not affected; delete the meeting from the Mac app to remove it there.') : ''}</p>
        {meeting.minutesNoteId && <label className="mt-check"><input type="checkbox" checked={trashMinutes} onChange={e => setTrashMinutes(e.target.checked)} /><span>Also move the minutes note to Trash</span></label>}
        <div className="mt-actions">
          <button type="button" className="primary" disabled={busy} onClick={() => void guard(async () => { await api.deleteMeeting(meeting.id, meeting.minutesNoteId && trashMinutes ? 'trash' : 'keep'); if (native && meeting.source === 'native') await native.bridge.deleteLocal(meeting.id).catch(() => {}); setConfirmDelete(false); setDeleted(true); })}>Delete meeting</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => setConfirmDelete(false)}>Cancel</button>
        </div></div>
        : null)}
      {error && failure}
    </>;
  }

  const label = meeting ? meeting.title : 'Meeting';
  return <NodeViewWrapper className="meeting-block mt" contentEditable={false} data-meeting-block="">
    <section aria-label={`Meeting: ${label}`} className="mt-panel">
      <div className="mt-head">
        <span className="mt-head-dot" aria-hidden="true">●</span>
        <h3 className="mt-block-title">{meeting?.title || 'Meeting'}</h3>
        {headStatus && <span className="mt-chip">{headStatus}</span>}
        {headMenu.length > 0 && <MenuButton label="Meeting actions" items={headMenu} className="mt-menu" />}
      </div>
      {body}
    </section>
  </NodeViewWrapper>;
}

/** The editor node with its React view. */
export const MeetingBlock = MeetingBlockNode.extend({
  addNodeView() { return ReactNodeViewRenderer(MeetingBlockView, { contentDOMElementTag: 'div' }); },
});
