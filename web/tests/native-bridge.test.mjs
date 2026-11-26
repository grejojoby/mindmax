import test from 'node:test';
import assert from 'node:assert/strict';
import { NativeBridge, NativeError, findHandler, parseEvent, onNativeEvent, validCapabilities, nativeMessage } from '../src/meetings/native-bridge.ts';
import { processNativeMeeting, startNativeMeeting } from '../src/meetings/native-flow.ts';
import { defaultMeetingTitle } from '../src/meetings/format.ts';

const caps = { recorder: true, onDevice: { transcription: true, minutes: true }, fastRouterOnDevice: true };
// A stand-in for window.webkit.messageHandlers.mindmaxNative.
function fake(replies) {
  const calls = [];
  const handler = { postMessage: async message => { calls.push(message); const r = replies[message.cmd]; if (r instanceof Error) throw r; return typeof r === 'function' ? r(message) : r; } };
  return { host: { webkit: { messageHandlers: { mindmaxNative: handler } } }, calls };
}

test('browsers have no bridge, so detection finds nothing and never throws', async () => {
  assert.equal(findHandler({}), null);
  assert.equal(findHandler({ webkit: {} }), null);
  assert.equal(findHandler({ webkit: { messageHandlers: { mindmaxNative: {} } } }), null);
  assert.equal(await NativeBridge.detect({}), null);
});
test('detection asks for capabilities and ignores malformed or recorder-less answers', async () => {
  const ok = fake({ capabilities: caps });
  const found = await NativeBridge.detect(ok.host);
  assert.deepEqual(found.capabilities, caps);
  assert.deepEqual(ok.calls, [{ cmd: 'capabilities' }]);
  assert.equal(await NativeBridge.detect(fake({ capabilities: { recorder: true } }).host), null);
  assert.equal(await NativeBridge.detect(fake({ capabilities: { ...caps, recorder: false } }).host), null);
  assert.equal(await NativeBridge.detect(fake({ capabilities: new Error('boom') }).host), null);
  assert.equal(validCapabilities(null), false);
});
test('recording commands use the contract names and arguments', async () => {
  const f = fake({ 'record.start': { ok: true }, 'record.pause': { ok: true }, 'record.resume': { ok: true }, 'record.stop': { durationSeconds: 61.5, chunks: 2 } });
  const bridge = new NativeBridge(f.host.webkit.messageHandlers.mindmaxNative);
  await bridge.start('m1', 'Weekly');
  await bridge.pause(); await bridge.resume();
  assert.deepEqual(await bridge.stop(), { durationSeconds: 61.5, chunks: 2 });
  assert.deepEqual(f.calls, [{ cmd: 'record.start', meetingId: 'm1', title: 'Weekly' }, { cmd: 'record.pause' }, { cmd: 'record.resume' }, { cmd: 'record.stop' }]);
});
test('native errors become readable messages and the permission case explains the fix', async () => {
  const bridge = new NativeBridge(fake({ 'record.start': { error: 'permission-denied' }, 'record.stop': { nonsense: 1 } }).host.webkit.messageHandlers.mindmaxNative);
  await assert.rejects(bridge.start('m', 't'), e => e instanceof NativeError && e.code === 'permission-denied' && /System Settings/.test(e.message));
  await assert.rejects(bridge.stop(), NativeError);
  assert.match(nativeMessage('weird<>code'), /stays on this Mac/);
});
test('native events are validated before the page reacts to them', () => {
  assert.deepEqual(parseEvent({ type: 'elapsed', seconds: 12 }), { type: 'elapsed', seconds: 12 });
  assert.deepEqual(parseEvent({ type: 'state', state: 'paused' }), { type: 'state', state: 'paused' });
  assert.deepEqual(parseEvent({ type: 'progress', stage: 'minutes', fraction: 0.5 }), { type: 'progress', stage: 'minutes', fraction: 0.5 });
  assert.deepEqual(parseEvent({ type: 'progress', stage: 'transcribing', fraction: 7 }), { type: 'progress', stage: 'transcribing', fraction: undefined });
  for (const bad of [null, 'x', { type: 'elapsed', seconds: -1 }, { type: 'elapsed', seconds: NaN }, { type: 'state', state: 'exploded' }, { type: 'progress', stage: 'other' }, { type: 'nope' }]) assert.equal(parseEvent(bad), null);
  const target = new EventTarget(); const seen = [];
  const off = onNativeEvent(e => seen.push(e), target);
  target.dispatchEvent(new CustomEvent('mindmax-native', { detail: { type: 'elapsed', seconds: 3 } }));
  target.dispatchEvent(new CustomEvent('mindmax-native', { detail: { type: 'junk' } }));
  off();
  target.dispatchEvent(new CustomEvent('mindmax-native', { detail: { type: 'elapsed', seconds: 4 } }));
  assert.deepEqual(seen, [{ type: 'elapsed', seconds: 3 }]);
});
test('starting registers a native meeting on the server first, then records', async () => {
  const order = [];
  const bridge = new NativeBridge({ postMessage: async m => { order.push(m.cmd); return { ok: true }; } });
  await startNativeMeeting(bridge, { create: async (...a) => { order.push(['create', ...a]); } }, { id: 'm1', title: 'Weekly', noteId: 'n1' });
  assert.deepEqual(order, [['create', 'm1', 'Weekly', 'native', 'n1'], 'record.start']);
  const failing = new NativeBridge({ postMessage: async () => ({ error: 'permission-denied' }) });
  await assert.rejects(startNativeMeeting(failing, { create: async () => {} }, { id: 'm1', title: 't', noteId: 'n' }), NativeError);
});
test('processing asks the Mac, then delivers exactly what it returned to /results', async () => {
  const transcript = { provider: 'apple-speechtranscriber-ondevice', locale: 'en-IN', timing: 'exact', segments: [{ id: 's0001', start: 0, end: 1, text: 'Hi.' }] };
  const minutes = { provider: 'apple-systemlanguagemodel', outputLanguage: 'Hindi', summary: [], actionItems: [], conclusions: [] };
  const f = fake({ process: { transcript, minutes } });
  const bridge = new NativeBridge(f.host.webkit.messageHandlers.mindmaxNative);
  let delivered;
  const meeting = await processNativeMeeting(bridge, { results: async (id, payload) => { delivered = { id, payload }; return { id, status: 'ready' }; } }, { meetingId: 'm1', engine: 'apple', spokenLocale: 'hi-IN', outputLanguage: 'hi' });
  assert.deepEqual(f.calls, [{ cmd: 'process', meetingId: 'm1', engine: 'apple', spokenLocale: 'hi-IN', outputLanguage: 'Hindi' }]);
  assert.deepEqual(delivered, { id: 'm1', payload: { transcript, minutes } });
  assert.equal(meeting.status, 'ready');
});
test('a failed or malformed native process delivers nothing', async () => {
  let delivered = 0;
  const api = { results: async () => { delivered++; }, reserve: async () => {} };
  for (const reply of [{ error: 'cancelled' }, { nope: true }, null]) {
    const bridge = new NativeBridge({ postMessage: async () => reply });
    await assert.rejects(processNativeMeeting(bridge, api, { meetingId: 'm', engine: 'fastrouter', spokenLocale: 'auto', outputLanguage: 'en' }));
    await assert.rejects(processNativeMeeting(bridge, api, { meetingId: 'm', engine: 'apple', spokenLocale: 'auto', outputLanguage: 'en' }));
  }
  assert.equal(delivered, 0);
  const transcriptOnly = new NativeBridge({ postMessage: async () => ({ transcript: { segments: [] } }) });
  let payload;
  await processNativeMeeting(transcriptOnly, { results: async (_id, p) => { payload = p; } }, { meetingId: 'm', engine: 'apple', spokenLocale: 'auto', outputLanguage: 'en' });
  assert.deepEqual(payload, { transcript: { segments: [] }, minutes: null }, 'explicit null is passed through');
});
test('FastRouter is confirmed on the Mac, reserved on the server, then sent; a refusal at either step sends nothing', async () => {
  const transcript = { segments: [] };
  const f = fake({ 'process.prepare': { audioSeconds: 125, textRequests: 1 }, process: { transcript, minutes: null } });
  const { bridge } = await NativeBridge.detect({ webkit: { messageHandlers: { mindmaxNative: { postMessage: async m => m.cmd === 'capabilities' ? caps : f.host.webkit.messageHandlers.mindmaxNative.postMessage(m) } } } });
  const steps = [];
  const api = { reserve: async (id, usage) => { steps.push(['reserve', id, usage]); }, results: async () => ({ status: 'ready' }) };
  await processNativeMeeting(bridge, api, { meetingId: 'm1', engine: 'fastrouter', spokenLocale: 'auto', outputLanguage: 'en' });
  assert.deepEqual(f.calls.map(c => c.cmd), ['process.prepare', 'process']);
  assert.deepEqual(steps, [['reserve', 'm1', { audioSeconds: 125, textRequests: 1 }]]);

  const over = fake({ 'process.prepare': { audioSeconds: 10, textRequests: 1 }, process: { transcript, minutes: null } });
  await assert.rejects(processNativeMeeting(new NativeBridge(over.host.webkit.messageHandlers.mindmaxNative), { reserve: async () => { throw new Error('budget_exceeded'); }, results: async () => assert.fail('nothing to deliver') }, { meetingId: 'm1', engine: 'fastrouter', spokenLocale: 'auto', outputLanguage: 'en' }), /budget_exceeded/);
  assert.deepEqual(over.calls.map(c => c.cmd), ['process.prepare'], 'nothing is sent when the reservation is refused');

  for (const reply of [{ error: 'cancelled' }, { error: 'unknown-command' }, { audioSeconds: -1, textRequests: 1 }, { audioSeconds: 1.5, textRequests: 1 }]) {
    const g = fake({ 'process.prepare': reply, process: { transcript } });
    let reserved = 0;
    await assert.rejects(processNativeMeeting(new NativeBridge(g.host.webkit.messageHandlers.mindmaxNative), { reserve: async () => { reserved++; }, results: async () => {} }, { meetingId: 'm1', engine: 'fastrouter', spokenLocale: 'auto', outputLanguage: 'en' }));
    assert.equal(reserved, 0);
    assert.deepEqual(g.calls.map(c => c.cmd), ['process.prepare']);
  }
  assert.match(nativeMessage('unknown-command'), /Update the Mac app/);
});
test('record.status restores the UI after a reload, and an older app reads as idle', async () => {
  const live = new NativeBridge({ postMessage: async () => ({ state: 'paused', meetingId: 'm1', seconds: 42 }) });
  assert.deepEqual(await live.status(), { state: 'paused', meetingId: 'm1', seconds: 42 });
  for (const reply of [{ error: 'unknown-command' }, { state: 'weird' }, null]) {
    assert.deepEqual(await new NativeBridge({ postMessage: async () => reply }).status(), { state: 'idle', meetingId: null, seconds: 0 });
  }
});
test('native error codes from the contract have plain messages', () => {
  for (const code of ['consent-off', 'not-prepared', 'cancelled', 'already-recording', 'not-recording', 'no-audio', 'busy', 'permission-denied']) assert.doesNotMatch(nativeMessage(code), /could not finish this step/);
});
test('default meeting title is "Meeting <local date time>"', () => {
  assert.equal(defaultMeetingTitle(new Date(2026, 10, 23, 9, 5)), 'Meeting 2026-11-23 09:05');
});
