import { useCallback, useEffect, useRef, useState } from 'react';
import { checkReadiness } from './readiness';
import { logout, requestSession, SessionError, type Session } from './session';

type Fields = { name: string; email: string; password: string; workspaceName: string; setupKey: string };
const empty: Fields = { name: '', email: '', password: '', workspaceName: '', setupKey: '' };

export function App() {
  const [session, setSession] = useState<Session | null>(null);
  const [loading, setLoading] = useState(true);
  const [setup, setSetup] = useState(false);
  const [fields, setFields] = useState<Fields>(empty);
  const [showPassword, setShowPassword] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [configuredElsewhere, setConfiguredElsewhere] = useState(false);
  const [ready, setReady] = useState<boolean | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const focusAfterTransition = useRef(false);
  const activeCheck = useRef<AbortController | null>(null);

  const refresh = useCallback(async () => {
    activeCheck.current?.abort();
    const controller = new AbortController();
    activeCheck.current = controller;
    setLoading(true);
    setError('');
    setReady(null);
    void checkReadiness(controller.signal).then(value => {
      if (!controller.signal.aborted) setReady(value);
    });
    try {
      const state = await requestSession('/api/v1/session', undefined, fetch, controller.signal);
      if (!controller.signal.aborted) {
        setSession(state);
        setSetup(false);
        setConfiguredElsewhere(false);
      }
    } catch {
      if (!controller.signal.aborted) {
        setSession(null);
        setError('Could not check your account. Please check your connection and try again.');
      }
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    return () => activeCheck.current?.abort();
  }, [refresh]);
  useEffect(() => {
    if (focusAfterTransition.current && !loading) {
      heading.current?.focus();
      focusAfterTransition.current = false;
    }
  }, [setup, session, loading]);

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError('');
    if (setup && (Array.from(fields.password).length < 15 || Array.from(fields.password).length > 128)) {
      setError('Password must be between 15 and 128 characters.');
      return;
    }
    setPending(true);
    try {
      const state = await requestSession(setup ? '/api/v1/setup' : '/api/v1/login', setup ? fields : { email: fields.email, password: fields.password });
      focusAfterTransition.current = true;
      setSession(state);
      setFields(empty);
      setSetup(false);
      setShowPassword(false);
    } catch (err) {
      if (setup && err instanceof SessionError && err.status === 409) {
        setConfiguredElsewhere(true);
        setError('This server has already been set up. Check the account status to sign in.');
      } else {
        setError(err instanceof SessionError ? err.message : 'Could not connect. Please try again.');
      }
    } finally { setPending(false); }
  }

  async function signOut() {
    setPending(true);
    setError('');
    try {
      await logout();
      focusAfterTransition.current = true;
      await refresh();
    } catch { setError('Could not sign out. Please try again.'); }
    finally { setPending(false); }
  }
  const update = (key: keyof Fields) => (event: React.ChangeEvent<HTMLInputElement>) => setFields(previous => ({ ...previous, [key]: event.target.value }));
  const signedIn = session?.user && session.workspace;

  return <div className="app-shell">
    <a className="skip-link" href="#workspace">Skip to content</a>
    <aside className="sidebar" aria-label="Workspace sidebar">
      <div className="brand"><span className="brand-mark" aria-hidden="true">m</span>Mindmax</div>
      <nav aria-label="Main navigation"><p className="current-location" aria-current="page">Getting started</p></nav>
      <div className="sidebar-note"><p>Your space, taking shape.</p><p>Notes and meetings will follow account setup.</p></div>
    </aside>
    <div className="workspace-frame">
      <header className="topbar"><span>Getting started</span><span className="phase-label">{ready === null ? 'Checking server…' : ready ? 'Server connected' : 'Server unavailable'}</span></header>
      <main id="workspace" tabIndex={-1}>
        {loading ? <p role="status">Checking your account…</p> : !session ? <>
          <h1 ref={heading} tabIndex={-1}>Could not connect.</h1>
          <p className="introduction" role="alert">{error}</p>
          <button onClick={() => { focusAfterTransition.current = true; void refresh(); }}>Try again</button>
        </> : signedIn ? <>
          <p className="eyebrow">Getting started</p>
          <h1 ref={heading} tabIndex={-1}>Welcome, {session.user!.name}.</h1>
          <p className="introduction">Your account and workspace are ready.</p>
          <section className="account-list" aria-label="Account readiness">
            <p>✓ &nbsp; Account created · {session.user!.email}</p>
            <p>✓ &nbsp; Workspace ready · {session.workspace!.name}</p>
          </section>
          <p className="upcoming">Notes, imports, meetings and AI features are coming later.</p>
          {error && <p className="error" role="alert">{error}</p>}
          <button className="secondary-button" disabled={pending} onClick={() => void signOut()}>{pending ? 'Signing out…' : 'Sign out'}</button>
        </> : session.setupRequired && !setup ? <>
          <p className="eyebrow">Getting started</p>
          <h1 ref={heading} tabIndex={-1}>A quieter place for your work.</h1>
          <p className="introduction">Create your account and workspace to get started with Mindmax.</p>
          <button onClick={() => { focusAfterTransition.current = true; setSetup(true); }}>Create your account</button>
          <p className="upcoming">Notes, imports, meetings and AI features are coming later.</p>
        </> : <>
          <p className="eyebrow">Getting started{setup ? ' / Account setup' : ''}</p>
          <h1 ref={heading} tabIndex={-1}>{setup ? 'Create your account' : 'Welcome back.'}</h1>
          <p className="introduction">{setup ? 'This account will own your new workspace.' : 'Sign in to your Mindmax account.'}</p>
          <form onSubmit={event => void submit(event)}>
            {setup && <label>Your name<input required maxLength={100} autoComplete="name" value={fields.name} onChange={update('name')} /></label>}
            <label>Email<input required maxLength={254} type="email" autoComplete="email" value={fields.email} onChange={update('email')} /></label>
            <label htmlFor="password">Password</label>
            <div className="password-field">
              <input id="password" required type={showPassword ? 'text' : 'password'} autoComplete={setup ? 'new-password' : 'current-password'} value={fields.password} onChange={update('password')} aria-describedby={setup ? 'password-hint' : undefined} />
              <button type="button" className="show-password" onClick={() => setShowPassword(!showPassword)} aria-pressed={showPassword}>{showPassword ? 'Hide' : 'Show'}<span className="sr-only"> password</span></button>
            </div>
            {setup && <p id="password-hint" className="hint">15–128 characters. Save your password in a password manager; account recovery is not available.</p>}
            {setup && <>
              <label>Workspace name<input required maxLength={100} value={fields.workspaceName} onChange={update('workspaceName')} /></label>
              <label>Setup key<input required maxLength={64} autoComplete="off" value={fields.setupKey} onChange={update('setupKey')} /></label>
              <details open><summary>How do I get my setup key?</summary><p>In your server project directory, run <code>docker compose exec app /mindmax setup-key</code>. For a native install, run <code>./dist/mindmax setup-key</code>. Paste the key above. The key expires after 24 hours.</p></details>
            </>}
            {error && <p className="error" role="alert">{error}</p>}
            {configuredElsewhere ? <button type="button" onClick={() => { focusAfterTransition.current = true; void refresh(); }}>Check account status</button> : <button disabled={pending} type="submit">{pending ? (setup ? 'Creating account…' : 'Signing in…') : (setup ? 'Create account' : 'Sign in')}</button>}
          </form>
        </>}
        <footer>Made for thoughtful work.</footer>
      </main>
    </div>
  </div>;
}
