import assert from 'node:assert/strict';
import test from 'node:test';
import { plainText } from '../src/notes/plain-text.ts';

test('plain text preserves nested list item and hard break boundaries', () => {
  const text = value => ({ type: 'text', text: value });
  const paragraph = (...content) => ({ type: 'paragraph', content });
  const item = (...content) => ({ type: 'listItem', content });
  const doc = { type: 'doc', content: [paragraph(text('Intro'), { type: 'hardBreak' }, text('next')), { type: 'bulletList', content: [item(paragraph(text('First')), { type: 'bulletList', content: [item(paragraph(text('Nested')))] }), item(paragraph(text('Second')))] }] };
  assert.equal(plainText(doc), 'Intro\nnext\nFirst\nNested\nSecond');
});
