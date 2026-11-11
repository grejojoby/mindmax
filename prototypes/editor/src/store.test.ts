import 'fake-indexeddb/auto'
import { describe, expect, it } from 'vitest'
import { blank, list, save, sync, resolveConflict, mergeServerNotes, type Note, type ServerNote } from './store'
const server = (n: Note, revision = 1): ServerNote => ({ id: n.id, title: n.title, content: n.content, revision, updatedAt: '2026-11-11T00:00:00Z' })
describe('local sync', () => {
  it('keeps the exact pending mutation after a lost response and reuses it after reload', async () => {
    const n = { ...blank(), title: 'First' }; await save(n); let first = ''
    await expect(sync(n, save, async (_url, init) => { first = String(init?.body); throw Error('connection lost') })).rejects.toThrow()
    const reloaded = (await list()).find(x => x.id === n.id)!; expect(reloaded.pending).toBeDefined()
    const result = await sync(reloaded, save, async (_url, init) => { expect(init?.body).toBe(first); return new Response(JSON.stringify(server(n)), { status: 200 }) })
    expect(result.dirty).toBe(false); expect(result.baseRevision).toBe(1); expect((await list()).find(x => x.id === n.id)?.pending).toBeUndefined()
  })
  it('preserves both versions on conflict and can keep the local version for a new sync', async () => {
    const n = { ...blank(), title: 'Device', baseRevision: 1 }; const remote = { ...server(n, 2), title: 'Server' }
    const conflicted = await sync(n, save, async () => new Response(JSON.stringify({ error: 'revision_conflict', current: remote }), { status: 409 }))
    expect((await list()).find(x => x.id === n.id)?.conflict?.title).toBe('Server')
    const kept = await resolveConflict(conflicted, 'device'); expect(kept.title).toBe('Device'); expect(kept.baseRevision).toBe(2); expect(kept.dirty).toBe(true)
  })
  it('saves a conflict copy separately without overwriting the original', async () => {
    const n = { ...blank(), title: 'Device', conflict: { ...server(blank(), 3), title: 'Server' } }; await save(n)
    const copy = await resolveConflict(n, 'copy'); expect(copy.id).not.toBe(n.id); expect(copy.baseRevision).toBe(0); expect((await list()).find(x => x.id === n.id)?.conflict?.title).toBe('Server')
  })
  it('refreshes clean server notes while preserving unsynced local titles and content', async () => {
    const clean = { ...blank(), title: 'Old', dirty: false, baseRevision: 1 }; const dirty = { ...blank(), title: 'My draft', baseRevision: 1 }; await save(clean); await save(dirty)
    const result = await mergeServerNotes([clean, dirty], [{ ...server(clean, 2), title: 'Updated' }, { ...server(dirty, 2), title: 'Remote' }]); expect(result.find(x => x.id === clean.id)?.title).toBe('Updated'); expect(result.find(x => x.id === clean.id)?.baseRevision).toBe(2); expect(result.find(x => x.id === dirty.id)?.title).toBe('My draft'); expect((await list()).find(x => x.id === dirty.id)?.title).toBe('My draft')
  })
  it('keeps edits made after a pending request dirty after its acknowledgement', async () => {
    const n = blank(); const pending = { title: 'Old', content: n.content, expectedRevision: 0, mutationId: crypto.randomUUID() }; const newer = { ...n, title: 'New', pending }
    const result = await sync(newer, save, async () => new Response(JSON.stringify(server(n)), { status: 200 })); expect(result.title).toBe('New'); expect(result.dirty).toBe(true)
  })
})

describe('response and storage failures', () => {
  it('retains the exact pending mutation for malformed conflicts and success responses', async () => {
    for (const response of [new Response(JSON.stringify({ error: 'mutation_id_reused' }), { status: 409 }), new Response(JSON.stringify({ error: 'revision_conflict', current: null }), { status: 409 }), new Response(JSON.stringify({ revision: 1 }), { status: 200 })]) {
      const n = { ...blank(), title: 'Preserve me' }
      await expect(sync(n, save, async () => response)).rejects.toThrow()
      const stored = (await list()).find(x => x.id === n.id)!
      expect(stored.title).toBe('Preserve me'); expect(stored.pending?.title).toBe('Preserve me'); expect(stored.baseRevision).toBe(0)
    }
  })
  it('does not send a request when persisting the pending operation fails', async () => {
    const n = { ...blank(), title: 'Unsaved' }; let sent = false
    await expect(sync(n, async () => { throw Error('disk full') }, async () => { sent = true; return new Response() })).rejects.toThrow('disk full')
    expect(sent).toBe(false); expect(n.title).toBe('Unsaved')
  })
})

describe('server document validation', () => {
  const malformed = [
    { type: 'doc', content: [{ type: 'notARealNode' }] },
    { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 42 }] }] },
    { type: 'doc', content: 42 },
  ]
  it('rejects malformed success and conflict documents without clearing pending changes', async () => {
    for (const content of malformed) {
      for (const status of [200, 409]) {
        const n = { ...blank(), title: 'My safe draft' }
        const invalid = { ...server(n), content }
        const body = status === 200 ? invalid : { error: 'revision_conflict', current: invalid }
        await expect(sync(n, save, async () => new Response(JSON.stringify(body), { status }))).rejects.toThrow()
        const stored = (await list()).find(x => x.id === n.id)!
        expect(stored.title).toBe('My safe draft')
        expect(stored.pending?.title).toBe('My safe draft')
      }
    }
  })
  it('validates the whole list before saving any remote note', async () => {
    const first = blank(), second = blank()
    for (const content of malformed) {
      let saved = 0
      await expect(mergeServerNotes([], [server(first), { ...server(second), content }], async () => { saved++ })).rejects.toThrow()
      expect(saved).toBe(0)
    }
  })
  it('accepts a valid linked document using the installed editor schema', async () => {
    const n = blank()
    const content = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Source', marks: [{ type: 'link', attrs: { href: 'https://example.com' } }] }] }] }
    const result = await sync(n, save, async () => new Response(JSON.stringify({ ...server(n), content }), { status: 200 }))
    expect(result.baseRevision).toBe(1)
  })
  it('requires exactly the next revision on a successful acknowledgement', async () => {
    const n = { ...blank(), baseRevision: 2 }
    await expect(sync(n, save, async () => new Response(JSON.stringify(server(n, 4)), { status: 200 }))).rejects.toThrow()
    expect((await list()).find(x => x.id === n.id)?.pending?.expectedRevision).toBe(2)
  })
})
