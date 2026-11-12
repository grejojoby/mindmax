import { useCallback, useEffect, useRef, useState } from 'react';
import { checkReadiness } from './readiness';

type Connection = 'checking' | 'ready' | 'unavailable';

const connectionCopy: Record<Connection, { title: string; description: string }> = {
  checking: {
    title: 'Checking connection…',
    description: 'Connecting to your Mindmax server.',
  },
  ready: {
    title: 'Server connected',
    description: 'This browser can reach your Mindmax server.',
  },
  unavailable: {
    title: 'Could not connect',
    description: 'Your server may be starting or temporarily unavailable. Try checking again.',
  },
};

export function App() {
  const [connection, setConnection] = useState<Connection>('checking');
  const request = useRef<AbortController | null>(null);

  const checkConnection = useCallback(async () => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setConnection('checking');
    const ready = await checkReadiness(controller.signal);
    if (!controller.signal.aborted) setConnection(ready ? 'ready' : 'unavailable');
  }, []);

  useEffect(() => {
    void checkConnection();
    return () => request.current?.abort();
  }, [checkConnection]);

  return (
    <div className="app-shell">
      <a className="skip-link" href="#workspace">Skip to workspace</a>
      <aside className="sidebar" aria-label="Workspace sidebar">
        <div className="brand"><span className="brand-mark" aria-hidden="true">m</span>Mindmax</div>
        <nav aria-label="Main navigation">
          <p className="current-location" aria-current="page">
            <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
              <rect x="3.5" y="3.5" width="13" height="13" rx="2" />
              <path d="M7.5 3.5v13M7.5 8h9" />
            </svg>
            Workspace
          </p>
        </nav>
        <div className="sidebar-note">
          <p>Your space, taking shape.</p>
          <p>Notes and meetings will follow account setup.</p>
        </div>
      </aside>

      <div className="workspace-frame">
        <header className="topbar"><span>Workspace</span><span className="phase-label">Getting started</span></header>
        <main id="workspace" tabIndex={-1}>
          <div className="welcome-mark" aria-hidden="true">
            <svg viewBox="0 0 40 40" fill="none">
              <path d="M11 9.5h14l5 5v16H11z" />
              <path d="M25 9.5v5h5M16 21h9M16 26h6" />
            </svg>
          </div>
          <p className="eyebrow">Make room for your ideas</p>
          <h1>Welcome to Mindmax.</h1>
          <p className="introduction">A quiet place for your notes and meetings.<br className="desktop-break" /> Your workspace is not set up yet.</p>

          <section className="connection-section" aria-labelledby="connection-heading">
            <h2 id="connection-heading">Server connection</h2>
            <div className="connection-status" role="status" aria-live="polite" aria-atomic="true">
              <span className={`status-symbol ${connection}`} aria-hidden="true">
                {connection === 'ready' ? '✓' : connection === 'unavailable' ? '!' : '·'}
              </span>
              <div>
                <p className="status-title">{connectionCopy[connection].title}</p>
                <p className="status-description">{connectionCopy[connection].description}</p>
              </div>
            </div>
            <button type="button" aria-disabled={connection === 'checking'} onClick={() => {
              if (connection !== 'checking') void checkConnection();
            }}>
              {connection === 'checking' ? 'Checking connection…' : 'Check connection'}
            </button>
          </section>

          <section className="next-section" aria-labelledby="next-heading">
            <p className="eyebrow">Coming next</p>
            <h2 id="next-heading">A workspace of your own</h2>
            <p>Account setup is the next step we're building. Then you’ll be able to start bringing your notes and meetings together.</p>
          </section>
          <footer>Made for thoughtful work.</footer>
        </main>
      </div>
    </div>
  );
}
