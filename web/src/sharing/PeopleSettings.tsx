import { useEffect, useRef, useState } from 'react';
import { peopleApi, type Person } from './api.ts';
import '../meetings/meetings.css';

/** Settings → People (administrator only): add accounts and hand over one-time passwords. */
export function PeopleSettings({ offline = false, api: given }: { offline?: boolean; api?: ReturnType<typeof peopleApi> }) {
  const api = useRef(given ?? peopleApi()).current;
  const [people, setPeople] = useState<Person[] | null>(null);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [secret, setSecret] = useState<{ who: string; password: string } | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const load = () => api.list().then(setPeople, e => setError(e instanceof Error ? e.message : 'Could not load people.'));
  useEffect(() => { if (!offline) void load(); }, [offline]);
  async function run(fn: () => Promise<void>) { setBusy(true); setError(''); try { await fn(); } catch (e) { setError(e instanceof Error ? e.message : 'Something went wrong.'); } finally { setBusy(false); } }

  return <div className="mt">
    <h2>People</h2>
    <p className="mt-hint">Add people who use this server. Each gets their own private notes; you can share notes with them read-only. Names and emails are visible to everyone with an account here.</p>
    {offline && <p role="status">Managing people needs a connection.</p>}
    <form onSubmit={e => { e.preventDefault(); void run(async () => { const r = await api.add(name.trim(), email.trim()); setSecret({ who: r.person.email, password: r.oneTimePassword }); setName(''); setEmail(''); await load(); }); }}>
      <label htmlFor="pp-name">Name</label>
      <input id="pp-name" required maxLength={100} value={name} onChange={e => setName(e.target.value)} />
      <label htmlFor="pp-email">Email (used to sign in; nothing is sent)</label>
      <input id="pp-email" required type="email" maxLength={254} value={email} onChange={e => setEmail(e.target.value)} />
      <div className="mt-actions"><button type="submit" className="primary" disabled={offline || busy}>Add person</button></div>
    </form>
    {secret && <div role="status" className="sh-link">
      <p>One-time password for <strong>{secret.who}</strong>. Give it to them privately; they choose their own password at first sign-in. It is shown only now.</p>
      <input readOnly value={secret.password} onFocus={e => e.target.select()} aria-label="One-time password" />
      <button type="button" className="secondary" onClick={() => setSecret(null)}>Done</button>
    </div>}
    {people && <ul className="sh-list">{people.map(p => <li key={p.id}>
      <span>{p.name} ({p.email}){p.admin ? ' · administrator' : ''}{p.disabledAt ? ' · removed' : p.mustChangePassword ? ' · has not signed in yet' : ''}</span>
      {!p.admin && <>
        <button type="button" className="secondary" disabled={offline || busy} onClick={() => { if (window.confirm(`Give ${p.name} a new one-time password? Their sessions end now.`)) void run(async () => { setSecret({ who: p.email, password: await api.reset(p.id) }); await load(); }); }}>{p.disabledAt ? 'Restore with new password' : 'Reset password'}</button>
        {!p.disabledAt && <button type="button" className="secondary" disabled={offline || busy} onClick={() => { if (window.confirm(`Remove ${p.name}'s access? Their sessions end and every share to or from them stops. Their notes are kept.`)) void run(async () => { await api.remove(p.id); await load(); }); }}>Remove access</button>}
      </>}
    </li>)}</ul>}
    {error && <p role="alert" className="mt-alert">{error}</p>}
  </div>;
}
