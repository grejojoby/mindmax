import assert from 'node:assert/strict';
import test from 'node:test';
import { matchSlash, filterCommands, menuPosition } from '../src/notes/slash-commands.ts';

test('opens at the start or after whitespace and preserves the slash range', () => {
  assert.deepEqual(matchSlash('/head'), { offset: 0, query: 'head' });
  assert.deepEqual(matchSlash('Hello /h2'), { offset: 6, query: 'h2' });
  assert.deepEqual(matchSlash(' /'), { offset: 1, query: '' });
  assert.deepEqual(matchSlash('/code block'), { offset: 0, query: 'code block' });
});

test('ordinary slashes, paths, line breaks, and URLs do not open commands', () => {
  for (const text of ['https://example.com/', 'a/b', '//', '/usr/local', 'Hi /two\nlines', 'Hi / done']) {
    assert.equal(matchSlash(text), null, text);
  }
});

test('matches command names and aliases without case sensitivity', () => {
  assert.equal(filterCommands('H2')[0].id, 'h2');
  assert.equal(filterCommands('todo')[0].id, 'task');
  assert.equal(filterCommands('numbered')[0].id, 'ordered');
  assert.equal(filterCommands('not-a-command').length, 0);
  assert.deepEqual(filterCommands('').map(command => command.id), ['text', 'h1', 'h2', 'h3', 'bullet', 'ordered', 'task', 'quote', 'codeBlock', 'divider', 'noteLink', 'toggle', 'callout', 'note', 'tip', 'warning', 'risk', 'decision', 'table', 'template', 'meeting', 'bold', 'italic', 'strike', 'code', 'link']);
});

test('clamps the menu above the caret and inside a narrow viewport', () => {
  assert.deepEqual(menuPosition({ left: 900, top: 700, bottom: 720 }, 320, 740, 280, 320), { left: 28, top: 374 });
  assert.deepEqual(menuPosition({ left: -20, top: 10, bottom: 30 }, 320, 740, 280, 320), { left: 12, top: 36 });
});

test('plain paste turns clipboard text into text or paragraphs, never HTML', async () => {
  const { plainTextContent } = await import('../src/notes/plain-paste.ts');
  assert.deepEqual(plainTextContent('<b>Bold</b> words'), [{ type: 'text', text: '<b>Bold</b> words' }]);
  assert.deepEqual(plainTextContent('one\r\ntwo\n\nfour'), [
    { type: 'paragraph', content: [{ type: 'text', text: 'one' }] }, { type: 'paragraph', content: [{ type: 'text', text: 'two' }] },
    { type: 'paragraph', content: [] }, { type: 'paragraph', content: [{ type: 'text', text: 'four' }] }]);
  assert.deepEqual(plainTextContent(''), []);
});
