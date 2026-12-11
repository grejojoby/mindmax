import { lazy, Suspense } from 'react';
const Notes = lazy(() => import('./notes/Notes').then(module => ({ default: module.Notes })));
import { useCallback, useEffect, useRef, useState } from 'react';
import { projectURL, sourceURL } from "./project-links";
import { checkReadiness } from './readiness';
import { shareToken } from './sharing/api';
const PublicShare = lazy(() => import('./sharing/PublicShare').then(m => ({ default: m.PublicShare })));
const ChangePassword = lazy(() => import('./sharing/ChangePassword').then(m => ({ default: m.ChangePassword })));
import { setupPasswordFeedback } from './password';
import { findHandler, NativeBridge } from './meetings/native-bridge';
import { logout, requestSession, SessionError, type Session } from './session';
import { clearProfile, enableProfile, lastProfile, lockLastProfile, profileScope, type Profile } from './offline/device-store';
import { canOfferOffline, clearForSignOut, DeviceIdentityChangedError, verifyDeviceSession } from './offline/device-session';

type Fields = { name: string; email: string; password: string; workspaceName: string };
const empty: Fields = { name: '', email: '', password: '', workspaceName: '' };

export function App() {
  // A secret link is a page address fragment (/#share=…); follow changes in an already open tab too.
  const [linkToken, setLinkToken] = useState(() => shareToken(window.location.hash));
  useEffect(() => {
    const changed = () => setLinkToken(shareToken(window.location.hash));
    window.addEventListener('hashchange', changed);
    return () => window.removeEventListener('hashchange', changed);
  }, []);
  const [session, setSession] = useState<Session | null>(null);
  const [loading, setLoading] = useState(true);
  const [setup, setSetup] = useState(false);
  const [folderStep, setFolderStep] = useState(false);
  const [notesFolder, setNotesFolder] = useState('');
  const [fields, setFields] = useState<Fields>(empty);
  const [showPassword, setShowPassword] = useState(false);
  const [passwordAttempted, setPasswordAttempted] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [configuredElsewhere, setConfiguredElsewhere] = useState(false);
  const [ready, setReady] = useState<boolean | null>(null);
  const [profile, setProfile] = useState<Profile | null>(null);
  const [offline, setOffline] = useState(false);
  const [deviceUnavailable, setDeviceUnavailable] = useState(false);
  const [continueOnline, setContinueOnline] = useState(false);
  const sessionRef = useRef(session), profileRef = useRef(profile), offlineRef = useRef(offline);
  sessionRef.current = session; profileRef.current = profile; offlineRef.current = offline;
  const heading = useRef<HTMLHeadingElement>(null);
  const focusAfterTransition = useRef(false);
  const activeCheck = useRef<AbortController | null>(null);
  const passwordInput = useRef<HTMLInputElement>(null);
  const passwordFeedback = setupPasswordFeedback(fields.password);
  const passwordError = setup && passwordAttempted ? passwordFeedback.error : '';

  const acceptSession = useCallback(async (state: Session, current: () => boolean = () => true) => {
    if (!current()) return;
    try {
      let verified = await verifyDeviceSession(state);
      if (!current()) return;
      if (!verified && state.user && state.workspace) verified = await enableProfile(state.user, state.workspace);
      if (!current()) return;
      setProfile(verified);
      setDeviceUnavailable(false);
    } catch {
      if (!current()) return;
      const previous = profileRef.current;
      const same = state.user && state.workspace && previous?.scope === profileScope(state.user.id, state.workspace.id);
      setProfile(same ? previous : null);
      setDeviceUnavailable(!same);
    }
    setSession(state);
    setOffline(false); offlineRef.current = false;
    setContinueOnline(false);
  }, []);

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
        await acceptSession(state, () => !controller.signal.aborted);
        setSetup(false);
        setConfiguredElsewhere(false);
        return state;
      }
      throw new DOMException('Account check was superseded.', 'AbortError');
    } catch (err) {
      if (!controller.signal.aborted) {
        let resumedLocally = false;
        try {
          if (canOfferOffline(err)) {
            const candidate = await lastProfile();
            if (!controller.signal.aborted && candidate?.enabled && !candidate.locked) {
              const live = sessionRef.current;
              if (!live?.user || !live.workspace || profileScope(live.user.id, live.workspace.id) !== candidate.scope) setSession(null);
              setProfile(candidate); setOffline(true); offlineRef.current = true;
              resumedLocally = true;
            } else if (!offlineRef.current) setSession(null);
          } else {
            await lockLastProfile();
            setProfile(null); setSession(null); setOffline(false); offlineRef.current = false;
          }
        } catch { if (!offlineRef.current) setSession(null); }
        setError(resumedLocally ? '' : 'Could not check your account. Please check your connection and try again.');
      }
      throw err;
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }, [acceptSession]);
  useEffect(() => {
    void refresh().catch(() => {});
    return () => activeCheck.current?.abort();
  }, [refresh]);
  useEffect(() => {
    if (focusAfterTransition.current && !loading) {
      heading.current?.focus();
      focusAfterTransition.current = false;
    }
  }, [setup, folderStep, session, loading]);

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    setError('');
    if (setup) {
      setPasswordAttempted(true);
      if (passwordFeedback.error) {
        passwordInput.current?.focus();
        return;
      }
      if (!folderStep && session?.defaultNotesFolder) {
        if (!notesFolder) setNotesFolder(session.defaultNotesFolder);
        focusAfterTransition.current = true;
        setFolderStep(true);
        return;
      }
    }
    setPending(true);
    activeCheck.current?.abort();
    try {
      const state = await requestSession(setup ? '/api/v1/setup' : '/api/v1/login', setup ? { ...fields, ...(folderStep ? { notesFolder } : {}) } : { email: fields.email, password: fields.password }, fetch, undefined, folderStep ? 65_000 : undefined);
      focusAfterTransition.current = true;
      await acceptSession(state);
      setFields(empty);
      setSetup(false);
      setFolderStep(false);
      setShowPassword(false);
      setPasswordAttempted(false);
    } catch (err) {
      if (setup && err instanceof SessionError && err.status === 409) {
        setConfiguredElsewhere(true);
        setError('This server has already been set up. Check the account status to sign in.');
      } else {
        setError(err instanceof SessionError ? err.message : 'Could not connect. Please try again.');
      }
    } finally { setPending(false); }
  }

  async function signOut(discardLocalChanges = false) {
    setPending(true);
    setError('');
    try {
      const state = sessionRef.current;
      if (!state?.user || !state.workspace || offlineRef.current) throw new Error('Reconnect before signing out.');
      if (discardLocalChanges) await clearProfile(profileScope(state.user.id, state.workspace.id));
      else await clearForSignOut(state.user.id, state.workspace.id);
      setProfile(null);
      await logout();
      setSession(null); sessionRef.current = null;
      focusAfterTransition.current = true;
      await refresh();
    } catch (err) { setError(err instanceof Error ? err.message : 'Could not sign out. Please try again.'); }
    finally { setPending(false); }
  }
  const update = (key: keyof Fields) => (event: React.ChangeEvent<HTMLInputElement>) => {
    setFields(previous => ({ ...previous, [key]: event.target.value }));
    if (!configuredElsewhere) setError('');
  };
  const signedIn = session?.user && session.workspace;
  const folderPicker = session?.localFolderPicker ? findHandler() : undefined;

  async function chooseFolder() {
    if (!folderPicker) return;
    try {
      const result: unknown = await new NativeBridge(folderPicker).call('folder.choose');
      if (result && typeof result === 'object' && 'path' in result && typeof result.path === 'string') {
        setNotesFolder(result.path);
        setError('');
      }
    } catch { setError('Could not open the folder picker. Enter the folder path instead.'); }
  }
  const identity = signedIn ? { user: session.user!, workspace: session.workspace! } : offline && profile ? profile : null;

  async function reconnect(quiet = false) {
    const expected = profileRef.current?.scope || (sessionRef.current?.user && sessionRef.current.workspace ? profileScope(sessionRef.current.user.id, sessionRef.current.workspace.id) : null);
    if (quiet) {
      let state: Session;
      try { state = await requestSession('/api/v1/session'); }
      catch (reason) {
        if (reason instanceof SessionError && (reason.status === 401 || reason.status === 403)) throw new DeviceIdentityChangedError();
        throw reason;
      }
      if (!expected || !state.user || !state.workspace || profileScope(state.user.id, state.workspace.id) !== expected) throw new DeviceIdentityChangedError();
      if (profileRef.current?.scope !== expected) throw new DOMException('Account check was superseded.', 'AbortError');
      await acceptSession(state, () => profileRef.current?.scope === expected);
      setError('');
      return;
    }
    setPending(true);
    try {
      const state = await refresh();
      if (!expected || !state.user || !state.workspace || profileScope(state.user.id, state.workspace.id) !== expected) {
        throw new Error('Sign in to the same account and workspace to recover these device notes.');
      }
    } catch (reason) { setError(''); throw reason;
    } finally { setPending(false); }
  }

  if (linkToken) return <Suspense fallback={<p role="status">Opening the shared note…</p>}><PublicShare key={linkToken} token={linkToken} /></Suspense>;
  if (signedIn && session!.user!.mustChangePassword) return <Suspense fallback={<p role="status">Loading…</p>}><ChangePassword name={session!.user!.name} onDone={() => void refresh().catch(() => {})} onSignOut={() => void signOut(false)} /></Suspense>;
  if (identity && deviceUnavailable && !continueOnline && !profile) return <main id="workspace">
    <h1>Device saving is unavailable.</h1>
    <p>Your browser could not open device storage. Existing device copies have not been removed.</p>
    <button onClick={() => setContinueOnline(true)}>Continue online without device saving</button>
  </main>;
  if (identity) return <Suspense fallback={<p role="status">Loading notes…</p>}><Notes key={profileScope(identity.user.id, identity.workspace.id)} user={identity.user.name} workspace={identity.workspace.name} userId={identity.user.id} workspaceId={identity.workspace.id} admin={signedIn ? !!session!.user!.admin : false} notesInFolder={session?.notesInFolder === true} profile={profile} offline={offline} onReconnect={reconnect} onSignOut={discard => void signOut(discard)} signOutError={error} pending={pending} /></Suspense>;

  return <div className="app-shell">
    <a className="skip-link" href="#workspace">Skip to content</a>
    <aside className="sidebar" aria-label="Workspace sidebar">
      <div className="brand"><span className="brand-mark" aria-hidden="true">m</span>Mindmax</div>
      <nav aria-label="Main navigation"><p className="current-location" aria-current="page">Getting started</p></nav>
      <div className="sidebar-note"><p>Self-hosted notes and meetings.</p></div>
    </aside>
    <div className="workspace-frame">
      <header className="topbar"><span>Getting started</span><span className="phase-label">{ready === null ? 'Checking server…' : ready ? 'Server connected' : 'Server unavailable'}</span></header>
      <main id="workspace" tabIndex={-1}>
        {loading ? <p role="status">Checking your account…</p> : !session ? <>
          <h1 ref={heading} tabIndex={-1}>Could not connect.</h1>
          <p className="introduction" role="alert">{error}</p>
          <button onClick={() => { focusAfterTransition.current = true; void refresh().catch(() => {}); }}>Try again</button>
        </> : session.setupRequired && !setup ? <>
          <p className="eyebrow">Getting started</p>
          <h1 ref={heading} tabIndex={-1}>Your notes. Your workspace.</h1>
          <p className="introduction">Mindmax is an open-source app for self-hosted notes and multilingual meetings.</p>
          <button onClick={() => { focusAfterTransition.current = true; setSetup(true); }}>Create your account</button>
        </> : setup && folderStep ? <>
          <h1 ref={heading} tabIndex={-1}>Choose a notes folder</h1>
          <p className="introduction">Mindmax keeps your notes as Markdown files in this folder.</p>
          <form onSubmit={event => void submit(event)}>
            <label>{folderPicker ? 'Folder' : 'Folder on the server'}
              <input required maxLength={4096} spellCheck={false} autoComplete="off" value={notesFolder} onChange={event => { setNotesFolder(event.target.value); setError(''); }} aria-describedby={error ? 'notes-folder-error' : undefined} aria-invalid={error && !configuredElsewhere ? true : undefined} />
            </label>
            {error && <p className="error" id="notes-folder-error" role="alert">{error}</p>}
            {folderPicker && <button type="button" disabled={pending} onClick={() => void chooseFolder()}>Choose folder…</button>}
            {configuredElsewhere ? <button type="button" onClick={() => { setFolderStep(false); void refresh().catch(() => {}); }}>Check account status</button> : <button disabled={pending} type="submit">{pending ? 'Opening folder…' : 'Use this folder'}</button>}
            <button type="button" disabled={pending} onClick={() => { focusAfterTransition.current = true; setFolderStep(false); setError(''); }}>Back</button>
          </form>
        </> : <>
          <p className="eyebrow">Getting started{setup ? ' / Account setup' : ''}</p>
          <h1 ref={heading} tabIndex={-1}>{setup ? 'Create your account' : 'Welcome back.'}</h1>
          <p className="introduction">{setup ? 'Create the first account to own this workspace.' : 'Sign in to your Mindmax account.'}</p>
          <form onSubmit={event => void submit(event)}>
            {setup && <label>Your name<input required maxLength={100} autoComplete="name" value={fields.name} onChange={update('name')} /></label>}
            <label>Email<input required maxLength={254} type="email" autoComplete="email" value={fields.email} onChange={update('email')} /></label>
            <label htmlFor="password">Password</label>
            <div className="password-field">
              <input id="password" ref={passwordInput} required type={showPassword ? 'text' : 'password'} autoComplete={setup ? 'new-password' : 'current-password'} value={fields.password} onChange={update('password')} aria-invalid={passwordError ? true : undefined} aria-describedby={setup ? `password-hint${passwordError ? ' password-error' : ''}` : undefined} />
              <button type="button" className="show-password" onClick={() => setShowPassword(!showPassword)} aria-pressed={showPassword}>{showPassword ? 'Hide' : 'Show'}<span className="sr-only"> password</span></button>
            </div>
            {setup && <p id="password-hint" className="hint">15–128 characters · {passwordFeedback.length} entered. Save your password in a password manager; account recovery is not available.</p>}
            {passwordError && <p id="password-error" className="error field-error" role="alert">{passwordError}</p>}
            {setup && <>
              <label>Workspace name<input required maxLength={100} value={fields.workspaceName} onChange={update('workspaceName')} /></label>
            </>}
            {error && <p className="error" role="alert">{error}</p>}
            {configuredElsewhere ? <button type="button" onClick={() => { focusAfterTransition.current = true; void refresh().catch(() => {}); }}>Check account status</button> : <button disabled={pending} type="submit">{pending ? (setup ? 'Creating account…' : 'Signing in…') : (setup ? (session.defaultNotesFolder ? 'Continue' : 'Create account') : 'Sign in')}</button>}
          </form>
        </>}
        <footer className="project-links">
          {'showOpenFilePicker' in window && <a href="/markdown.html" target="_blank" rel="noreferrer">Open Markdown file</a>}
          <a href={sourceURL} target="_blank" rel="noreferrer">Source code</a>
          <a href={projectURL + "/blob/main/CONTRIBUTING.md"} target="_blank" rel="noreferrer">Contribute</a>
        </footer>
      </main>
    </div>
  </div>;
}
