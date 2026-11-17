import { useEffect, useState } from 'react';

// One device writer per origin. ifAvailable never steals or queues behind another
// tab; its callback owns the lock until this component unmounts or retries.
export function useDeviceWriter() {
  const [state, setState] = useState({ ready: false, checking: true, unsupported: false });
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let live = true;
    let release: (() => void) | undefined;
    setState({ ready: false, checking: true, unsupported: false });
    if (!navigator.locks) {
      setState({ ready: false, checking: false, unsupported: true });
      return () => { live = false; };
    }
    void navigator.locks.request('mindmax-device-writer-v1', { ifAvailable: true }, async lock => {
      if (!live) return;
      if (!lock) { setState({ ready: false, checking: false, unsupported: false }); return; }
      setState({ ready: true, checking: false, unsupported: false });
      await new Promise<void>(resolve => { release = resolve; });
    }).catch(() => { if (live) setState({ ready: false, checking: false, unsupported: true }); });
    return () => { live = false; release?.(); };
  }, [attempt]);
  return { ...state, retry: () => setAttempt(value => value + 1) };
}
