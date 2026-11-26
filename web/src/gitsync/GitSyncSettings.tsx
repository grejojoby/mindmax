import { useEffect, useRef, useState } from 'react';
import { GitSyncError, gitSyncApi, reportText, type GitState, type GitSyncApi } from './api.ts';
import '../meetings/meetings.css';

const INTERVALS: [number, string][] = [[0, 'Only when I click Sync now'], [15, 'Every 15 minutes'], [60, 'Every hour'], [360, 'Every 6 hours'], [1440, 'Every day']];
const when = (iso: string | null) => iso ? new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : 'Never';
const message = (e: unknown) => e instanceof GitSyncError || e instanceof Error ? e.message : 'Something went wrong. Please try again.';

/** Settings → Git sync (docs/design/gitsync-storyboard.md): one-way export of every note to a repository. */
export function GitSyncSettings({ api: given, offline = false }: { api?: GitSyncApi; offline?: boolean }) {
  const api = useRef(given ?? gitSyncApi()).current;
  const [state, setState] = useState<GitState | null>(null);
  const [form, setForm] = useState({ repoUrl: '', branch: 'mindmax', directory: 'mindmax', username: '', token: '', intervalMinutes: 60, paused: false, acknowledged: false });
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [status, setStatus] = useState('');

  const adopt = (s: GitState) => {
    setState(s);
    if (s.config) setForm(f => ({ ...f, repoUrl: s.config!.repoUrl, branch: s.config!.branch, directory: s.config!.directory, username: s.config!.username, token: '', intervalMinutes: s.config!.intervalMinutes, paused: s.config!.paused, acknowledged: true }));
  };
  useEffect(() => { if (!offline) api.get().then(adopt, e => setError(message(e))); }, [api, offline]);

  async function act(name: string, fn: () => Promise<void>) {
    setBusy(name); setError(''); setStatus('');
    try { await fn(); } catch (e) { setError(message(e)); } finally { setBusy(''); }
  }
  const save = () => act('save', async () => { adopt(await api.save(form)); setEditing(false); setStatus('Repository settings saved.'); });
  const c = state?.config;
  const showForm = !state?.connected || editing;

  return <div className="mt">
    <h2>Git sync</h2>
    <p className="mt-hint">Copy every note, as Markdown with its files, to a Git repository you own. Mindmax writes only to one folder on one branch, commits only when something changed and never force-pushes. Edits made in the repository are not brought back.</p>
    {offline && <p role="status">Git sync needs a connection.</p>}
    {state && !state.canStoreToken && <p role="alert" className="mt-alert">This server has no encryption secret, so a repository token cannot be saved. Set MINDMAX_SECRET_KEY and restart Mindmax.</p>}

    {state?.connected && c && !editing && <>
      <p><strong>{c.repoUrl}</strong> · branch <code>{c.branch}</code> · folder <code>{c.directory}/</code>{c.paused ? ' · paused' : ''}</p>
      <p className="mt-hint">{INTERVALS.find(([m]) => m === c.intervalMinutes)?.[1] ?? `Every ${c.intervalMinutes} minutes`}. Last success: {when(c.lastSuccessAt)}.</p>
      {c.lastError ? <p role="alert" className="mt-alert">Last sync failed: {c.lastError}</p> : c.lastReport && <p role="status">{reportText(c.lastReport)}</p>}
      {(c.lastReport?.problems ?? []).length > 0 && <ul>{c.lastReport!.problems!.map(p => <li key={p}>{p}</li>)}</ul>}
      <div className="mt-actions">
        <button type="button" className="primary" disabled={offline || !!busy} onClick={() => void act('run', async () => { const r = await api.run(); setStatus(reportText(r)); adopt(await api.get()); })}>{busy === 'run' ? 'Syncing…' : 'Sync now'}</button>
        <button type="button" className="secondary" disabled={offline || !!busy} onClick={() => void act('test', async () => { await api.test(); setStatus('The repository answered.'); })}>{busy === 'test' ? 'Testing…' : 'Test connection'}</button>
        <button type="button" className="secondary" disabled={offline || !!busy} onClick={() => void act('pause', async () => { adopt(await api.save({ ...form, paused: !c.paused, token: '' })); })}>{c.paused ? 'Resume' : 'Pause'}</button>
        <button type="button" className="secondary" disabled={offline || !!busy} onClick={() => setEditing(true)}>Edit</button>
        <button type="button" className="secondary" disabled={offline || !!busy} onClick={() => { if (window.confirm('Disconnect this repository? Mindmax forgets the address and token. What was already pushed stays in the repository.')) void act('disconnect', async () => { adopt(await api.disconnect()); setStatus('Disconnected.'); }); }}>Disconnect</button>
      </div>
    </>}

    {showForm && state && <form onSubmit={e => { e.preventDefault(); void save(); }}>
      <label htmlFor="gs-url">Repository address (HTTPS)</label>
      <input id="gs-url" type="url" required value={form.repoUrl} placeholder="https://github.com/you/notes.git" autoComplete="off" spellCheck={false} onChange={e => setForm({ ...form, repoUrl: e.target.value })} />
      <label htmlFor="gs-user">User name</label>
      <input id="gs-user" type="text" value={form.username} placeholder="Optional (x-access-token)" autoComplete="off" spellCheck={false} onChange={e => setForm({ ...form, username: e.target.value })} />
      <label htmlFor="gs-token">Access token</label>
      <input id="gs-token" type="password" value={form.token} autoComplete="off" spellCheck={false} disabled={!state.canStoreToken} aria-describedby="gs-token-hint" onChange={e => setForm({ ...form, token: e.target.value })} />
      <p id="gs-token-hint" className="mt-hint">{c?.hasToken ? 'A token is saved. Leave this empty to keep it.' : 'A token that can push to this repository only. Stored encrypted; never shown again, never written to the repository.'}</p>
      <label htmlFor="gs-branch">Branch</label>
      <input id="gs-branch" type="text" value={form.branch} autoComplete="off" spellCheck={false} onChange={e => setForm({ ...form, branch: e.target.value })} />
      <label htmlFor="gs-dir">Folder</label>
      <input id="gs-dir" type="text" value={form.directory} autoComplete="off" spellCheck={false} onChange={e => setForm({ ...form, directory: e.target.value })} />
      <label htmlFor="gs-int">Sync</label>
      <select id="gs-int" value={form.intervalMinutes} onChange={e => setForm({ ...form, intervalMinutes: Number(e.target.value) })}>
        {INTERVALS.map(([m, l]) => <option key={m} value={m}>{l}</option>)}
      </select>
      <label className="mt-check"><input type="checkbox" checked={form.acknowledged} onChange={e => setForm({ ...form, acknowledged: e.target.checked })} />
        <span>I understand that every note and file is copied to this repository and leaves this server. Use a private repository.</span></label>
      <p className="mt-hint">Notes in the trash are removed from the folder (Git history keeps earlier copies). Files keep the attachment limit of 25 MiB each.</p>
      <div className="mt-actions">
        <button type="submit" className="primary" disabled={offline || !!busy || !form.acknowledged}>{busy === 'save' ? 'Saving…' : state.connected ? 'Save' : 'Connect'}</button>
        {editing && <button type="button" className="secondary" onClick={() => { setEditing(false); if (state) adopt(state); }}>Cancel</button>}
      </div>
    </form>}

    {error && <p role="alert" className="mt-alert">{error}</p>}
    <p role="status">{status}</p>
  </div>;
}
