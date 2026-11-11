import * as Y from 'yjs';
import { performance } from 'node:perf_hooks';

function fixture(first = 'नमस्ते। Draft Friday tak bhejna hai.') {
  const seed = new Y.Doc();
  const note = seed.getMap('note');
  const blocks = new Y.Map();
  blocks.set('first', new Y.Text(first));
  blocks.set('second', new Y.Text('Security review is pending.'));
  note.set('title', 'Research');
  note.set('blocks', blocks);
  const update = Y.encodeStateAsUpdate(seed);
  const peers = [new Y.Doc(), new Y.Doc()];
  for (const peer of peers) Y.applyUpdate(peer, update);
  seed.destroy();
  return peers;
}

const blocks = doc => doc.getMap('note').get('blocks');
const first = doc => blocks(doc).get('first');

function capture(doc, edit) {
  const updates = [];
  const listener = update => updates.push(update);
  doc.on('update', listener);
  edit();
  doc.off('update', listener);
  return updates;
}

function state(doc) {
  return {
    title: doc.getMap('note').get('title'),
    blocks: Object.fromEntries([...blocks(doc).entries()].sort().map(([id, text]) => [id, text.toString()])),
  };
}

function deliver(a, b, updatesA, updatesB) {
  // Reverse delivery and duplicate every update to exercise protocol semantics.
  for (const update of [...updatesB].reverse()) { Y.applyUpdate(a, update); Y.applyUpdate(a, update); }
  for (const update of [...updatesA].reverse()) { Y.applyUpdate(b, update); Y.applyUpdate(b, update); }
  return JSON.stringify(state(a)) === JSON.stringify(state(b));
}

export function evaluateScenarios() {
  let [a, b] = fixture();
  let updatesA = capture(a, () => {
    first(a).insert(0, 'device A · ');
    first(a).insert(first(a).length, ' काम जारी है।');
  });
  let updatesB = capture(b, () => blocks(b).get('second').insert(0, 'device B · '));
  const independentConverged = deliver(a, b, updatesA, updatesB);
  const restored = new Y.Doc();
  Y.applyUpdate(restored, Y.encodeStateAsUpdate(a));
  const independent = {
    converged: independentConverged,
    merged: Object.values(state(a).blocks),
    reloaded: Object.values(state(restored).blocks),
  };
  a.destroy(); b.destroy(); restored.destroy();

  [a, b] = fixture('Send on Friday.');
  const replaceDeadline = (doc, replacement) => doc.transact(() => {
    const text = first(doc);
    const offset = text.toString().indexOf('Friday');
    text.delete(offset, 'Friday'.length);
    text.insert(offset, replacement);
  });
  updatesA = capture(a, () => replaceDeadline(a, 'Monday'));
  updatesB = capture(b, () => replaceDeadline(b, 'Tuesday'));
  const deadline = {
    converged: deliver(a, b, updatesA, updatesB),
    merged: first(a).toString(),
  };
  a.destroy(); b.destroy();

  [a, b] = fixture();
  updatesA = capture(a, () => blocks(a).delete('first'));
  updatesB = capture(b, () => first(b).insert(first(b).length, ' unacknowledged edit'));
  const offlineEditBeforeMerge = first(b).toString();
  const deletedBlock = {
    converged: deliver(a, b, updatesA, updatesB),
    visibleBlock: blocks(a).has('first'),
    offlineEditBeforeMerge,
  };
  a.destroy(); b.destroy();

  [a, b] = fixture();
  updatesA = capture(a, () => a.getMap('note').set('title', 'Research A'));
  updatesB = capture(b, () => b.getMap('note').set('title', 'Research B'));
  const title = {
    converged: deliver(a, b, updatesA, updatesB),
    visibleTitle: a.getMap('note').get('title'),
    originalTitles: ['Research A', 'Research B'],
  };
  a.destroy(); b.destroy();
  return { independent, deadline, deletedBlock, title };
}

export function measureUpdates({ edits = 500 } = {}) {
  if (!Number.isInteger(edits) || edits < 1 || edits > 10000) throw new Error('edits must be between 1 and 10000');
  const doc = new Y.Doc();
  const text = doc.getText('body');
  text.insert(0, 'Notes stay private. हिंदी और English साथ में। '.repeat(600));
  const initialStateBytes = Y.encodeStateAsUpdate(doc).byteLength;
  let updateBytes = 0;
  const listener = update => { updateBytes += update.byteLength; };
  doc.on('update', listener);
  let snapshotRequestBytes = 0;
  const started = performance.now();
  for (let index = 0; index < edits; index++) {
    text.insert(text.length, index % 2 ? 'a' : 'क');
    const payload = {
      title: 'Research',
      content: {type: 'doc', content: [{type: 'paragraph', content: [{type: 'text', text: text.toString()}]}]},
      expectedRevision: index,
      mutationId: `00000000-0000-4000-8000-${String(index + 1).padStart(12, '0')}`,
    };
    snapshotRequestBytes += Buffer.byteLength(JSON.stringify(payload));
  }
  const combinedLoopMs = performance.now() - started;
  doc.off('update', listener);
  const encoded = Y.encodeStateAsUpdate(doc);
  const restored = new Y.Doc();
  Y.applyUpdate(restored, encoded);
  const result = {
    edits,
    initialStateBytes,
    finalStateBytes: encoded.byteLength,
    stateVectorBytes: Y.encodeStateVector(doc).byteLength,
    updateBytes,
    snapshotRequestBytes,
    combinedLoopMs: Number(combinedLoopMs.toFixed(2)),
    restartMatches: restored.getText('body').toString() === text.toString(),
  };
  restored.destroy(); doc.destroy();
  return result;
}
