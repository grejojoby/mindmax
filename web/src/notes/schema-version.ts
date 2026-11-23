import type { JSONContent } from '@tiptap/core';

// Note schema versions. 1 is the original node set. 2 adds table nodes and the meeting
// block. The version a document needs is derived from its content, and the server and
// the device store both require the stated version to equal it. A client that only
// knows version 1 therefore refuses such a note instead of loading it into an editor
// that would silently drop the nodes it does not understand.
export const SCHEMA_V2_NODES: ReadonlySet<string> = new Set(['table', 'tableRow', 'tableHeader', 'tableCell', 'meetingBlock']);
export type SchemaVersion = 1 | 2;

export function schemaVersionFor(content: JSONContent): SchemaVersion {
  const stack: JSONContent[] = [content];
  let visited = 0;
  while (stack.length) {
    const node = stack.pop()!;
    if (++visited > 1_000_000) return 2; // fail towards the stricter version
    if (node.type && SCHEMA_V2_NODES.has(node.type)) return 2;
    if (node.content) for (const child of node.content) stack.push(child);
  }
  return 1;
}
