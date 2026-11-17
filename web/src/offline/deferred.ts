export type DeferredChange = { noteId: string; kind: 'upsert' | 'trash'; revision: number; cursor: string };
const uuid = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);
export const validFeedCursor = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{32}\.(?:0|[1-9][0-9]{0,18})$/.test(v) && BigInt(v.split('.')[1]) <= 9223372036854775807n;
export function validateDeferred(value: unknown): DeferredChange[] {
  if (!Array.isArray(value) || value.length > 200) throw new Error('Stored pending updates are invalid.');
  const ids = new Set<string>(); let scope = '';
  for (const item of value) {
    if (!item || typeof item !== 'object' || Array.isArray(item) || Object.keys(item).sort().join(',') !== 'cursor,kind,noteId,revision' ||
        !uuid(item.noteId) || !['upsert', 'trash'].includes(item.kind) || !Number.isSafeInteger(item.revision) || item.revision < 1 || !validFeedCursor(item.cursor) || ids.has(item.noteId)) throw new Error('Stored pending updates are invalid.');
    const prefix = item.cursor.split('.')[0];
    if (scope && scope !== prefix) throw new Error('Stored pending updates belong to different scopes.');
    scope = prefix; ids.add(item.noteId);
  }
  return value as DeferredChange[];
}
export function mergeDeferred(markers: DeferredChange[], incoming: DeferredChange): DeferredChange[] {
  validateDeferred(markers); validateDeferred([incoming]);
  const previous = markers.find(item => item.noteId === incoming.noteId);
  if (markers.length && markers[0].cursor.split('.')[0] !== incoming.cursor.split('.')[0]) throw new Error('Pending update scope changed.');
  if (previous && BigInt(previous.cursor.split('.')[1]) >= BigInt(incoming.cursor.split('.')[1])) return markers;
  const result = [...markers.filter(item => item.noteId !== incoming.noteId), incoming];
  return validateDeferred(result);
}
