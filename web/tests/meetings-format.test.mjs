import test from 'node:test';
import assert from 'node:assert/strict';
import { formatClock, formatBytes, waitingText, rms, levelOf, SilenceWatch, citationLabel, citationDescription, resolveEvidence, describeMicError, validateAudioFile, groupConclusions, provenance, STATUS_LABEL } from '../src/meetings/format.ts';

test('clock and size formatting', () => {
  assert.equal(formatClock(0), '00:00');
  assert.equal(formatClock(492.9), '08:12');
  assert.equal(formatClock(3725), '1:02:05');
  assert.equal(formatClock(-4), '00:00');
  assert.equal(formatClock(NaN), '00:00');
  assert.equal(formatBytes(1536), '1.5 KiB');
  assert.equal(formatBytes(5 * 1024 * 1024), '5 MiB');
});
test('citations say the time is estimated and resolve only real segments', () => {
  const segs = [{ id: 's0001', start: 486, end: 490, text: 'a' }, { id: 's0002', start: 500, end: 510, text: 'b' }];
  assert.equal(citationLabel(segs[0]), 'View transcript at 08:06');
  assert.match(citationDescription(segs[0]), /estimated time/);
  assert.deepEqual(resolveEvidence(['s0002', 's0099', 's0001'], segs).map(s => s.id), ['s0002', 's0001']);
});
test('waiting reasons are plain text, one per missing item', () => {
  assert.equal(waitingText([]), '');
  assert.equal(waitingText(['api_key', 'audio_consent']), 'A provider API key is not saved; sending audio to the provider is turned off.');
});
test('level meter maps RMS to words and silence is noticed after ten seconds', () => {
  assert.equal(rms([]), 0);
  assert.ok(Math.abs(rms([0.5, -0.5]) - 0.5) < 1e-9);
  assert.equal(levelOf(0), 'none'); assert.equal(levelOf(0.01), 'low'); assert.equal(levelOf(0.2), 'good');
  const w = new SilenceWatch(10_000);
  assert.equal(w.update('none', 0), false);
  assert.equal(w.update('none', 9_999), false);
  assert.equal(w.update('none', 10_000), true);
  assert.equal(w.update('low', 10_500), false);
  assert.equal(w.update('none', 11_000), false, 'timer restarts after sound');
});
test('microphone errors map to guidance without browser jargon', () => {
  assert.match(describeMicError({ name: 'NotAllowedError' }).message, /blocked.*site settings/);
  assert.match(describeMicError({ name: 'NotFoundError' }).message, /No microphone/);
  assert.match(describeMicError({ name: 'NotReadableError' }).message, /in use/);
  assert.match(describeMicError(new Error('x')).message, /could not be started/);
});
test('audio file preflight is convenience only and checks type, empty and size', () => {
  assert.equal(validateAudioFile({ name: 'a.M4A', size: 5 }), '');
  assert.match(validateAudioFile({ name: 'a.txt', size: 5 }), /not supported/);
  assert.match(validateAudioFile({ name: 'a.wav', size: 0 }), /empty/);
  assert.match(validateAudioFile({ name: 'a.wav', size: 513 * 1024 * 1024 }), /too large/);
});
test('conclusions are grouped decision, proposal, open and empty groups are dropped', () => {
  const minutes = { conclusions: [{ kind: 'open', text: 'o', evidence: ['s0001'] }, { kind: 'decision', text: 'd', evidence: ['s0001'] }] };
  assert.deepEqual(groupConclusions(minutes).map(g => g.label), ['Decision', 'Still open']);
});
test('provenance names the provider and the estimated timing', () => {
  assert.match(provenance({ transcript: { provider: 'fastrouter:m', locale: 'auto', timing: 'estimated', createdAt: '2026-11-23T09:00:00Z' } }), /fastrouter:m, language Auto, times estimated/);
  assert.doesNotMatch(provenance({ transcript: { provider: 'apple-x', locale: 'en-IN', timing: 'exact', createdAt: '2026-11-23T09:00:00Z' } }), /estimated/);
  assert.equal(provenance({ transcript: null }), '');
  assert.equal(STATUS_LABEL.audio_saved, 'Recording saved');
});
test('audio retention text says when audio goes, that it is kept, or that it was deleted', async () => {
  const { audioRetentionText, RETENTION_CHOICES } = await import('../src/meetings/format.ts');
  const base = { source: 'upload', audioReady: true, keepAudio: false, audioDeletedAt: null, audioExpiresAt: null, transcript: null };
  assert.equal(audioRetentionText(base, 30), '', 'nothing to say before a transcript');
  assert.match(audioRetentionText({ ...base, transcript: {}, audioExpiresAt: '2026-12-26T09:00:00Z' }, 30), /^Audio is kept until .*2026, then deleted\. The transcript and minutes stay\.$/);
  assert.equal(audioRetentionText({ ...base, transcript: {} }, null), 'Audio is kept until you delete it.');
  assert.equal(audioRetentionText({ ...base, keepAudio: true }, 30), 'This meeting keeps its audio until you delete it.');
  assert.match(audioRetentionText({ ...base, transcript: {}, audioDeletedAt: '2026-11-26T09:00:00Z' }, 30), /^Audio deleted on .*\. The transcript and minutes stay\.$/);
  assert.equal(audioRetentionText({ ...base, source: 'native' }, 30), '', 'Mac audio is not on the server');
  assert.deepEqual(RETENTION_CHOICES.map(c => c.days), [0, 7, 30, 90, 365, null]);
});
test('speaker renames change every line, same names merge, empties are not speakers', async () => {
  const { speakersOf, renameSpeaker } = await import('../src/meetings/format.ts');
  const lines = [{ speaker: 'Speaker 1' }, { speaker: 'Speaker 2' }, { speaker: 'Speaker 1' }, { speaker: '' }];
  assert.deepEqual(speakersOf(lines), ['Speaker 1', 'Speaker 2']);
  const renamed = renameSpeaker(lines, 'Speaker 1', '  Asha   K ');
  assert.deepEqual(renamed.map(l => l.speaker), ['Asha K', 'Speaker 2', 'Asha K', '']);
  const merged = renameSpeaker(renamed, 'Speaker 2', 'Asha K');
  assert.deepEqual(speakersOf(merged), ['Asha K']);
  assert.equal(renameSpeaker(lines, 'Speaker 1', 'x'.repeat(60))[0].speaker.length, 40);
});
test('conclusions group in order decision, conditional, rejected, proposal, open', async () => {
  const { groupConclusions } = await import('../src/meetings/format.ts');
  const c = (kind) => ({ kind, text: kind, evidence: ['s0001'] });
  const groups = groupConclusions({ conclusions: [c('open'), c('rejected'), c('decision'), c('conditional')] });
  assert.deepEqual(groups.map(g => g.label), ['Decision', 'Conditional', 'Rejected', 'Still open']);
});
