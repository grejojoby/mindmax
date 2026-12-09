import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { writeNote } from '../src/files/note-writer.ts';

// The Go package checks the same files (internal/notefile TestFixtures).
const dir = new URL('../../internal/notefile/testdata/', import.meta.url);
const links = JSON.parse(readFileSync(new URL('links.json', dir), 'utf8'));
const opts = {
  links: { pathForNote: id => links.idToPath[id], titleForNote: id => links.idToTitle[id] },
  meetingFiles: id => '_attachments/Meeting ' + id.slice(0, 4),
};

const cases = readdirSync(dir).filter(f => f.endsWith('.md') && !f.endsWith('.canonical.md')).map(f => f.slice(0, -3));

test('fixture cases exist', () => assert.ok(cases.length >= 22));

for (const name of cases) {
  test(`writeNote matches the Go writer: ${name}`, () => {
    const json = JSON.parse(readFileSync(new URL(`${name}.json`, dir), 'utf8'));
    const canonical = existsSync(new URL(`${name}.canonical.md`, dir)) ? `${name}.canonical.md` : `${name}.md`;
    assert.equal(writeNote(json.meta ?? {}, json.doc, opts), readFileSync(new URL(canonical, dir), 'utf8'));
  });
}
