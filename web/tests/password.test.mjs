import assert from 'node:assert/strict';
import test from 'node:test';
import { setupPasswordFeedback } from '../src/password.ts';

test('updates feedback across corrections and clears it at the minimum', () => {
  assert.match(setupPasswordFeedback('x'.repeat(12)).error, /Add 3 more characters/);
  assert.match(setupPasswordFeedback('x'.repeat(14)).error, /Add 1 more character to/);
  assert.deepEqual(setupPasswordFeedback('x'.repeat(15)), { length: 15, error: '' });
  assert.match(setupPasswordFeedback('x'.repeat(14)).error, /Add 1 more character to/);
});

test('allows the maximum and explains how to correct an overlong password', () => {
  assert.equal(setupPasswordFeedback('x'.repeat(128)).error, '');
  assert.match(setupPasswordFeedback('x'.repeat(129)).error, /Remove 1 character to/);
  assert.match(setupPasswordFeedback('x'.repeat(130)).error, /Remove 2 characters to/);
});

test('counts Unicode code points consistently with server validation', () => {
  assert.deepEqual(setupPasswordFeedback('\u{1F512}'.repeat(15)), { length: 15, error: '' });
  assert.equal(setupPasswordFeedback('世'.repeat(14)).length, 14);
  assert.notEqual(setupPasswordFeedback('世'.repeat(14)).error, '');
  assert.equal(setupPasswordFeedback('a '.repeat(7) + 'b').error, '');
  assert.match(setupPasswordFeedback('').error, /Add 15 more characters/);
});
