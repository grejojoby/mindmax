import test from 'node:test';
import assert from 'node:assert/strict';
import { copyTemplate, fillText, noteFromTemplate, dayFromTemplate, fallbackTitle, STARTERS, starterNote, missingStarters } from '../src/templates/templates.ts';

const walk = (n, f) => { f(n); (n.content ?? []).forEach(c => walk(c, f)); };
const sample = {
  type: 'doc', content: [
    { type: 'paragraph', attrs: { id: 'old1' }, content: [{ type: 'text', text: 'Hi {{title}} on {{date}} {{ date }} {{owner}} {{Date}}' }] },
    { type: 'paragraph', attrs: { id: 'old2' }, content: [{ type: 'text', text: 'link', marks: [{ type: 'link', attrs: { href: 'https://x.test/{{date}}' } }] }] },
    { type: 'taskList', attrs: { id: 'old3' }, content: [{ type: 'taskItem', attrs: { id: 'old4', checked: true, owner: 'Priya', due: '2026-12-10' }, content: [{ type: 'paragraph', attrs: { id: 'old5' } }] }] },
    { type: 'meetingBlock', attrs: { meetingId: 'real-meeting' } },
  ],
};

test('fresh ids, unchecked tasks keeping owner and due, emptied meeting, template unchanged', () => {
  const before = JSON.stringify(sample);
  let n = 0;
  const out = copyTemplate(sample, { date: 'D', title: 'T', newId: () => `new${++n}` });
  assert.equal(JSON.stringify(sample), before);
  const ids = [];
  walk(out, x => { if (x.attrs?.id) ids.push(x.attrs.id); });
  assert.deepEqual(ids, ['new1', 'new2', 'new3', 'new4', 'new5']);
  const task = out.content[2].content[0];
  assert.equal(task.attrs.checked, false);
  assert.equal(task.attrs.owner, 'Priya');
  assert.equal(task.attrs.due, '2026-12-10');
  assert.equal(out.content[3].attrs.meetingId, null);
});

test('placeholders match exactly and only in text nodes', () => {
  assert.equal(fillText('{{date}}|{{title}}|{{ date }}|{{owner}}|{{Date}}', { date: 'D', title: 'T' }), 'D|T|{{ date }}|{{owner}}|{{Date}}');
  const out = copyTemplate(sample, { date: 'D', title: 'T' });
  assert.equal(out.content[0].content[0].text, 'Hi T on D {{ date }} {{owner}} {{Date}}');
  assert.equal(out.content[1].content[0].marks[0].attrs.href, 'https://x.test/{{date}}');
});

test('a new note takes the typed title or the dated fallback; a day uses its own title', () => {
  const d = new Date(2026, 11, 7);
  const a = noteFromTemplate({ title: 'ADR', content: sample }, ' Locks ', d);
  assert.equal(a.title, 'Locks');
  assert.match(a.content.content[0].content[0].text, /^Hi Locks on 7 December 2026/);
  assert.equal(fallbackTitle('ADR', d), 'ADR · 7 Dec 2026');
  assert.equal(noteFromTemplate({ title: 'ADR', content: sample }, '', d).title, 'ADR · 7 Dec 2026');
  assert.equal(dayFromTemplate(sample, '2026-12-04').content[0].content[0].text.startsWith('Hi 4 December 2026 on 4 December 2026'), true);
});

test('starters: six, no checklist items, ids on every block, missing ones only', () => {
  assert.deepEqual(STARTERS.map(s => s.title), ['PRD', 'ADR', '1:1', 'Retro', 'Meeting prep', 'Bug report']);
  for (const s of STARTERS) {
    const note = starterNote(s);
    walk(note.content, x => {
      assert.notEqual(x.type, 'taskItem');
      assert.notEqual(x.type, 'taskList');
      if (['paragraph', 'heading', 'bulletList', 'orderedList', 'listItem'].includes(x.type)) assert.ok(x.attrs?.id, `${s.title} ${x.type}`);
    });
  }
  assert.match(JSON.stringify(starterNote(STARTERS[1]).content), /Status: Proposed · Date: \{\{date\}\}/);
  assert.deepEqual(missingStarters(['PRD', ' ADR ']).map(s => s.title), ['1:1', 'Retro', 'Meeting prep', 'Bug report']);
});
