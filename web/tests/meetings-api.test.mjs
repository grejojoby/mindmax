import test from 'node:test';
import assert from 'node:assert/strict';
import { meetingsApi, ApiError, validMeeting } from '../src/meetings/api.ts';

const id = '11111111-1111-4111-8111-111111111111';
const meeting = { id, title: 'Weekly', source: 'recording', status: 'audio_saved', waiting: ['audio_consent'], createdAt: '2026-11-23T09:00:00Z', updatedAt: '2026-11-23T09:00:00Z', audioBytes: 10, audioReady: true, noteId: '22222222-2222-4222-8222-222222222222', minutesNoteId: null, durationSeconds: null, job: null, transcript: null, minutes: null };
const settings = { baseUrl: 'https://api.fastrouter.ai/api/v1', providerHost: 'api.fastrouter.ai', keyConfigured: true, transcriptionModel: 'openai/gpt-4o-transcribe', summaryModel: '', language: 'auto', consentAudio: false, consentText: false, encryptionAvailable: true, audioToolAvailable: true };
const reply = (body, status = 200) => async () => Response.json(body, { status });

test('settings responses never need a key and reject malformed bodies', async () => {
  assert.deepEqual(await meetingsApi(reply(settings)).settings(), { ...settings, embeddingModel: '', consentEmbeddings: false, consentAsk: false, consentAgents: false, budgetAudioMinutes: null, budgetTextRequests: null, budgetEmbeddingChars: null, audioRetentionDays: 30, speechProvider: 'fastrouter', speechHost: 'api.fastrouter.ai', sarvamKeyConfigured: false, sarvamModel: 'saaras:v4', sarvamMode: 'transcribe', textProvider: 'router', textHost: 'api.fastrouter.ai', anthropicKeyConfigured: false, anthropicModel: 'claude-sonnet-5-5', usage: [] });
  assert.equal((await meetingsApi(reply({ ...settings, audioRetentionDays: null })).settings()).audioRetentionDays, null, 'null keeps audio until deleted');
  await assert.rejects(meetingsApi(reply({ ...settings, consentAudio: 'yes' })).settings(), /read the server response/);
  assert.ok(!('apiKey' in settings));
});
test('saving settings sends the key only when given and uses JSON PUT', async () => {
  let seen;
  const api = meetingsApi(async (url, init) => { seen = { url, init }; return Response.json(settings); });
  await api.saveSettings({ baseUrl: settings.baseUrl, transcriptionModel: 'm', summaryModel: '', language: 'auto', consentAudio: false, consentText: false });
  assert.equal(seen.url, '/api/v1/meetings/settings');
  assert.equal(seen.init.method, 'PUT');
  assert.equal(seen.init.credentials, 'same-origin');
  assert.ok(!('apiKey' in JSON.parse(seen.init.body)));
  await api.saveSettings({ baseUrl: settings.baseUrl, transcriptionModel: 'm', summaryModel: '', language: 'auto', consentAudio: true, consentText: false, apiKey: 'sk-new-key' });
  assert.equal(JSON.parse(seen.init.body).apiKey, 'sk-new-key');
});
test('server errors keep status, code, message and what is waiting', async () => {
  const api = meetingsApi(reply({ error: 'AI settings do not yet allow this.', code: 'settings_required', waiting: ['audio_consent', 'bogus'] }, 409));
  await assert.rejects(api.process(id), (e) => e instanceof ApiError && e.status === 409 && e.code === 'settings_required' && e.waiting.length === 1 && e.waiting[0] === 'audio_consent');
  await assert.rejects(meetingsApi(async () => { throw new TypeError('offline'); }).get(id));
  await assert.rejects(meetingsApi(reply('<html>', 502)).get(id), /Something went wrong/);
});
test('meeting validation rejects forged shapes and minutes without evidence', () => {
  assert.ok(validMeeting(meeting));
  assert.ok(validMeeting({ ...meeting, status: 'audio_deleted', keepAudio: false, audioDeletedAt: '2026-11-26T09:00:00Z', audioExpiresAt: null }));
  assert.equal(validMeeting({ ...meeting, audioDeletedAt: 'soon' }), false);
  const minutes = { provider: 'fastrouter:m', language: 'en', createdAt: '2026-11-23T09:00:00Z', summary: [{ text: 'x', evidence: ['s0001'] }], actionItems: [{ task: 't', owner: null, deadline: null, evidence: ['s0001'] }], conclusions: [{ kind: 'open', text: 'x', evidence: ['s0001'] }] };
  const transcript = { provider: 'fastrouter:m', locale: 'auto', timing: 'estimated', createdAt: '2026-11-23T09:00:00Z', durationSeconds: 5, segments: [{ id: 's0001', start: 0, end: 5, text: 'Hi.' }] };
  assert.ok(validMeeting({ ...meeting, transcript, minutes }));
  assert.ok(validMeeting({ ...meeting, transcript: { ...transcript, timing: 'exact' }, minutes }), 'Mac results carry exact times');
  for (const change of [{ id: 'x' }, { status: 'done' }, { waiting: ['x'] }, { source: 'phone' }, { transcript: { ...transcript, timing: 'approximate' } },
    { transcript, minutes: { ...minutes, summary: [{ text: 'x', evidence: [] }] } }, { transcript, minutes: { ...minutes, conclusions: [{ kind: 'maybe', text: 'x', evidence: ['s0001'] }] } }]) {
    assert.equal(validMeeting({ ...meeting, ...change }), false, JSON.stringify(change));
  }
});
test('chunk upload addresses the right URL with octet-stream and checksum', async () => {
  let seen;
  await meetingsApi(async (url, init) => { seen = { url, init }; return Response.json({}); }).putChunk(id, 0, 3, new Blob(['abc']), 'ab'.repeat(32));
  assert.equal(seen.url, `/api/v1/meetings/${id}/chunks/0/3`);
  assert.equal(seen.init.method, 'PUT');
  assert.equal(seen.init.headers['Content-Type'], 'application/octet-stream');
  assert.equal(seen.init.headers['X-Chunk-SHA256'], 'ab'.repeat(32));
});
test('creating a meeting names its note and time zone, and results go to /results', async () => {
  const seen = [];
  const api = meetingsApi(async (url, init) => { seen.push({ url, body: init.body && JSON.parse(init.body) }); return Response.json({ meeting }); });
  await api.create(id, 'Weekly', 'native', meeting.noteId, 'Asia/Kolkata');
  assert.deepEqual(seen[0].body, { id, title: 'Weekly', source: 'native', noteId: meeting.noteId, timezone: 'Asia/Kolkata' });
  await api.results(id, { transcript: { segments: [] }, minutes: null });
  assert.equal(seen[1].url, `/api/v1/meetings/${id}/results`);
  assert.equal('list' in api, false, 'there is no list of meetings');
});
test('meeting records accept native source and minutes note links only as UUIDs', () => {
  assert.ok(validMeeting({ ...meeting, source: 'native', minutesNoteId: '33333333-3333-4333-8333-333333333333' }));
  assert.equal(validMeeting({ ...meeting, minutesNoteId: '../notes/1' }), false);
  assert.equal(validMeeting({ ...meeting, noteId: undefined }), false);
});

import { withDefaults, budgetValue } from '../src/meetings/api.ts';

test('settings from an older server get P3.1 defaults; budgets parse to numbers or no limit', () => {
  const s = withDefaults({ baseUrl: 'https://x', providerHost: 'x', keyConfigured: false, transcriptionModel: 'm', summaryModel: '', language: 'auto', consentAudio: false, consentText: false, encryptionAvailable: true, audioToolAvailable: true });
  assert.equal(s.consentEmbeddings, false);
  assert.equal(s.budgetAudioMinutes, null);
  assert.deepEqual(s.usage, []);
  assert.equal(budgetValue(''), null);
  assert.equal(budgetValue(' 120 '), 120);
  assert.equal(budgetValue('0'), 0);
  assert.equal(budgetValue('-1'), undefined);
  assert.equal(budgetValue('1.5'), undefined);
});
test('retention calls use JSON requests the session middleware accepts', async () => {
  const seen = [];
  const fetcher = async (url, init) => { seen.push({ url, method: init.method, type: init.headers['Content-Type'], body: init.body }); return Response.json(url.includes('?minutes=') ? { deleted: true, minutesTrashed: true } : { meeting }); };
  const client = meetingsApi(fetcher);
  assert.deepEqual(await client.deleteMeeting(id, 'trash'), { minutesTrashed: true });
  await client.deleteAudio(id);
  await client.keepAudio(id, true);
  assert.deepEqual(seen.map(s => [s.method, s.url, s.type]), [
    ['DELETE', `/api/v1/meetings/${id}?minutes=trash`, 'application/json'],
    ['POST', `/api/v1/meetings/${id}/delete-audio`, 'application/json'],
    ['PUT', `/api/v1/meetings/${id}/keep-audio`, 'application/json'],
  ]);
  assert.equal(seen[2].body, '{"keepAudio":true}');
});
test('speech provider settings default to FastRouter and speaker labels are accepted on segments', async () => {
  const s = await meetingsApi(reply(settings)).settings();
  assert.equal(s.speechProvider, 'fastrouter');
  assert.equal(s.speechHost, 'api.fastrouter.ai');
  assert.deepEqual([s.sarvamKeyConfigured, s.sarvamModel, s.sarvamMode], [false, 'saaras:v4', 'transcribe']);
  const sv = await meetingsApi(reply({ ...settings, speechProvider: 'sarvam', speechHost: 'api.sarvam.ai', sarvamKeyConfigured: true, sarvamModel: 'saaras:v4', sarvamMode: 'codemix' })).settings();
  assert.deepEqual([sv.speechProvider, sv.speechHost, sv.sarvamMode], ['sarvam', 'api.sarvam.ai', 'codemix']);
  const transcript = { provider: 'sarvam:saaras:v4:codemix', locale: 'hi-IN', timing: 'exact', createdAt: '2026-11-26T09:00:00Z', durationSeconds: 5, segments: [{ id: 's0001', start: 0, end: 5, text: 'Hi.', speaker: 'Speaker 1' }] };
  assert.ok(validMeeting({ ...meeting, transcript }));
  assert.equal(validMeeting({ ...meeting, transcript: { ...transcript, segments: [{ ...transcript.segments[0], speaker: 3 }] } }), false);
  assert.ok(validMeeting({ ...meeting, waiting: ['sarvam_key'] }));
});
test('transcript corrections send the revision and every line; restore sends restoreOriginal', async () => {
  const seen = [];
  const client = meetingsApi(async (url, init) => { seen.push({ url, method: init.method, body: JSON.parse(init.body) }); return Response.json({ meeting: { ...meeting, transcriptRevision: 1, transcriptEdited: true, minutesStale: true } }); });
  const m = await client.correctTranscript(id, 0, [{ id: 's0001', text: 'Hi.', speaker: 'Asha' }]);
  assert.deepEqual([m.transcriptRevision, m.transcriptEdited, m.minutesStale], [1, true, true]);
  await client.restoreTranscript(id, 1);
  assert.deepEqual(seen.map(s => [s.method, s.url]), [['PUT', `/api/v1/meetings/${id}/transcript`], ['PUT', `/api/v1/meetings/${id}/transcript`]]);
  assert.deepEqual(seen[0].body, { expectedRevision: 0, segments: [{ id: 's0001', text: 'Hi.', speaker: 'Asha' }] });
  assert.deepEqual(seen[1].body, { expectedRevision: 1, restoreOriginal: true });
  const old = await meetingsApi(reply({ meeting })).get(id);
  assert.deepEqual([old.transcriptRevision, old.transcriptEdited, old.minutesStale], [0, false, false], 'an older server reads as unedited');
});
test('minutes with review notes, conditions and reversals validate; malformed extras do not', () => {
  const transcript = { provider: 'fastrouter:m', locale: 'auto', timing: 'estimated', createdAt: '2026-11-23T09:00:00Z', durationSeconds: 5, segments: [{ id: 's0001', start: 0, end: 5, text: 'Hi.' }] };
  const minutes = { provider: 'fastrouter:m', language: 'en', createdAt: '2026-11-23T09:00:00Z', summary: [],
    actionItems: [{ task: 't', owner: null, deadline: 'next Friday', review: 'deadline is relative', evidence: ['s0001'] }],
    conclusions: [{ kind: 'conditional', text: 'Launch', condition: 'security review', replaces: null, evidence: ['s0001'] }, { kind: 'rejected', text: 'Agency', evidence: ['s0001'] }] };
  assert.ok(validMeeting({ ...meeting, transcript, minutes }));
  assert.equal(validMeeting({ ...meeting, transcript, minutes: { ...minutes, actionItems: [{ ...minutes.actionItems[0], review: 5 }] } }), false);
  assert.equal(validMeeting({ ...meeting, transcript, minutes: { ...minutes, conclusions: [{ kind: 'maybe', text: 'x', evidence: ['s0001'] }] } }), false);
});

import { textModel, textReady } from '../src/meetings/api.ts';
import { waitingText } from '../src/meetings/format.ts';
test('the Claude API is the text provider when chosen (P5.5)', () => {
  const base = withDefaults({ baseUrl: 'https://x', providerHost: 'api.fastrouter.ai', keyConfigured: true, transcriptionModel: 'm', summaryModel: 'openai/gpt-5.1', language: 'auto', consentAudio: false, consentText: false, encryptionAvailable: true, audioToolAvailable: true });
  assert.equal(base.textProvider, 'router');
  assert.equal(base.textHost, 'api.fastrouter.ai');
  assert.equal(textModel(base), 'openai/gpt-5.1');
  assert.equal(textReady(base), true);
  const claude = withDefaults({ ...base, textProvider: 'anthropic', textHost: 'api.anthropic.com', anthropicKeyConfigured: false, anthropicModel: 'claude-haiku-5-5' });
  assert.equal(textModel(claude), 'claude-haiku-5-5');
  assert.equal(textReady(claude), false, 'the router key does not stand in for the Claude key');
  assert.equal(textReady({ ...claude, anthropicKeyConfigured: true }), true);
  assert.equal(withDefaults({ ...base, textProvider: 'other' }).textProvider, 'router');
  assert.ok(validMeeting({ ...meeting, waiting: ['anthropic_key'] }));
  assert.equal(waitingText(['anthropic_key']), 'A Claude API key is not saved.');
});
