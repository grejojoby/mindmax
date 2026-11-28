import { useEffect, useState } from 'react';

const NAME = 'mindmax-device-writer-v1';
type Locks = Pick<LockManager, 'request'>;
type State = { ready: boolean; checking: boolean; unsupported: boolean };

/** Takes the device writer lock for this tab. If another tab holds it, this tab reports "open elsewhere" and
 * then waits in line, so it becomes the writer by itself once that tab closes (A18: before, it stayed blocked
 * until Retry, although the browser had already released the closed tab's lock). Returns a stop function. */
export function acquireDeviceWriter(locks: Locks | undefined, report: (s: State) => void): () => void {
  let live = true;
  let release: (() => void) | undefined;
  const waiting = new AbortController();
  if (!locks) { report({ ready: false, checking: false, unsupported: true }); return () => { live = false; }; }
  const hold = async () => {
    if (!live) return;
    report({ ready: true, checking: false, unsupported: false });
    await new Promise<void>(resolve => { release = resolve; });
  };
  report({ ready: false, checking: true, unsupported: false });
  void locks.request(NAME, { ifAvailable: true }, async lock => {
    if (!live) return;
    if (lock) { await hold(); return; }
    report({ ready: false, checking: false, unsupported: false });
    // Queue behind the other tab; never steal. Aborted when this tab stops or retries.
    void locks.request(NAME, { signal: waiting.signal }, hold).catch(() => { /* aborted, or the browser refused */ });
  }).catch(() => { if (live) report({ ready: false, checking: false, unsupported: true }); });
  return () => { live = false; waiting.abort(); release?.(); };
}

// One device writer per origin: ifAvailable never steals; a blocked tab then waits for the lock.
export function useDeviceWriter() {
  const [state, setState] = useState<State>({ ready: false, checking: true, unsupported: false });
  const [attempt, setAttempt] = useState(0);
  useEffect(() => acquireDeviceWriter(navigator.locks, setState), [attempt]);
  return { ...state, retry: () => setAttempt(value => value + 1) };
}
