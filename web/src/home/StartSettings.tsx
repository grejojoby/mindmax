import { useState } from 'react';
import { readStartOn, startKey, type StartOn } from './home-logic.ts';

/** Settings ▸ General: what Mindmax opens on (this device). */
export function StartSettings({ userId, workspaceId }: { userId: string; workspaceId: string }) {
  const key = startKey(userId, workspaceId);
  const [value, setValue] = useState<StartOn>(() => readStartOn(globalThis.localStorage, key));
  return <section className="settings-section" aria-labelledby="general-title">
    <h2 id="general-title" tabIndex={-1}>General</h2>
    <label className="settings-field">Open Mindmax on
      <select value={value} onChange={e => {
        const next = e.target.value === 'last' ? 'last' : 'home';
        setValue(next);
        try { localStorage.setItem(key, next); } catch { /* per-device convenience only */ }
      }}>
        <option value="home">Home</option>
        <option value="last">The last note I had open</option>
      </select>
    </label>
    <p className="settings-hint">Remembered on this device.</p>
  </section>;
}
