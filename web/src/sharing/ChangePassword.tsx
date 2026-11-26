import { useState } from 'react';
import { peopleApi } from './api.ts';

/** Shown after signing in with a one-time password: nothing else works until a new password is set. */
export function ChangePassword({ name, onDone, onSignOut }: { name: string; onDone: () => void; onSignOut: () => void }) {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const length = [...next].length;
  return <main id="workspace" className="change-password" tabIndex={-1}>
    <h1>Choose your password</h1>
    <p>Welcome, {name}. Replace the one-time password you were given with your own.</p>
    <form onSubmit={e => { e.preventDefault(); setBusy(true); setError(''); peopleApi().changePassword(current, next).then(onDone, err => { setError(err instanceof Error ? err.message : 'Could not change the password.'); setBusy(false); }); }}>
      <label htmlFor="cp-current">One-time password</label>
      <input id="cp-current" type="password" required autoComplete="current-password" value={current} onChange={e => setCurrent(e.target.value)} />
      <label htmlFor="cp-new">New password</label>
      <input id="cp-new" type="password" required autoComplete="new-password" minLength={15} maxLength={128} value={next} onChange={e => setNext(e.target.value)} aria-describedby="cp-hint" />
      <p id="cp-hint" className="hint">15–128 characters · {length} entered. Save it in a password manager; account recovery is through the administrator.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <button type="submit" disabled={busy || length < 15}>{busy ? 'Saving…' : 'Save password'}</button>
      <button type="button" onClick={onSignOut}>Sign out</button>
    </form>
  </main>;
}
