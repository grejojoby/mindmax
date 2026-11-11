import assert from 'node:assert/strict';
import test from 'node:test';
import { evaluateScenarios, measureUpdates } from './comparison.mjs';

test('independent edits converge after replay, reordered delivery and reload', () => {
  const result = evaluateScenarios().independent;
  assert.equal(result.converged, true);
  assert.deepEqual(result.reloaded, result.merged);
  assert.match(result.merged[0], /नमस्ते/);
  assert.match(result.merged[0], /device A/);
  assert.match(result.merged[1], /device B/);
});

test('concurrent replacements converge but do not choose the intended deadline', () => {
  const result = evaluateScenarios().deadline;
  assert.equal(result.converged, true);
  assert.match(result.merged, /Monday/);
  assert.match(result.merged, /Tuesday/);
  assert.notEqual(result.merged, 'Send on Monday.');
  assert.notEqual(result.merged, 'Send on Tuesday.');
});

test('deleting a block can hide an offline edit to that block', () => {
  const result = evaluateScenarios().deletedBlock;
  assert.equal(result.converged, true);
  assert.equal(result.visibleBlock, false);
  assert.match(result.offlineEditBeforeMerge, /unacknowledged edit/);
});

test('concurrent scalar titles expose only one title after merge', () => {
  const result = evaluateScenarios().title;
  assert.equal(result.converged, true);
  assert.ok(['Research A', 'Research B'].includes(result.visibleTitle));
  assert.equal(result.originalTitles.length, 2);
});

test('small incremental edits use fewer payload bytes than full document snapshots', () => {
  const result = measureUpdates({edits: 40});
  assert.equal(result.edits, 40);
  assert.equal(result.restartMatches, true);
  assert.ok(result.finalStateBytes > 0);
  assert.ok(result.updateBytes < result.snapshotRequestBytes);
  assert.ok(result.stateVectorBytes > 0);
  assert.throws(() => measureUpdates({edits: 0}), /edits/);
});
