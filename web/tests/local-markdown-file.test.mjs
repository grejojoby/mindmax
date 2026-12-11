import assert from 'node:assert/strict';
import test from 'node:test';
import { pickMarkdownFile } from '../src/files/local-markdown-file.ts';

const text = value => new TextEncoder().encode(value);

test('a Chromium staged write is aborted if the file changes before close', async () => {
  let disk = 'original';
  let closed = false, aborted = false, race = false;
  const handle = {
    async getFile() { return new File([disk], 'fixture.md'); },
    async createWritable() {
      let pending;
      return {
        async write(bytes) {
          pending = new TextDecoder().decode(bytes);
          if (race) disk = 'outside change';
        },
        async close() { disk = pending; closed = true; },
        async abort() { aborted = true; },
      };
    },
  };
  globalThis.showOpenFilePicker = async () => [handle];
  try {
    const file = await pickMarkdownFile();
    const before = await file.read();
    race = true;
    assert.equal(await file.write(before, text('draft')), false);
    assert.equal(disk, 'outside change');
    assert.equal(aborted, true);
    assert.equal(closed, false);
    assert.equal(await file.write(before, text('stale draft')), false);
    race = false;
    assert.equal(await file.write(await file.read(), text('saved draft')), true);
    assert.equal(disk, 'saved draft');
  } finally {
    delete globalThis.showOpenFilePicker;
  }
});
