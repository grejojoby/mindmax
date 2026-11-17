import { useId } from 'react';
import type { DeviceRecord } from './device-store';
import './device-panel.css';

export type DevicePanelProps = {
  enabled: boolean;
  records: DeviceRecord[];
  selectedId: string | null;
  busy: boolean;
  shellStatus: 'checking' | 'ready' | 'not-ready';
  offline: boolean;
  needsVerification?: boolean;
  uncommitted?: boolean;
  error: string;
  onEnable: () => void;
  onClear: () => void;
  onOpen: (id: string) => void;
  onReconnect: () => void;
  onCheckShell?: () => void;
};

function copyLabel(record: DeviceRecord) {
  if (record.conflict) return 'Conflict · Both versions kept';
  if (record.pending) return 'Save pending · Retry needed';
  if (record.dirty) return 'Local draft · Unsent';
  return 'Saved copy';
}

export function DevicePanel({ enabled, records, selectedId, busy, shellStatus, offline, needsVerification = false, uncommitted = false, error, onEnable, onClear, onOpen, onReconnect, onCheckShell }: DevicePanelProps) {
  const headingId = useId();
  const unsent = records.filter(record => record.dirty || record.pending || record.conflict).length;

  function enable() {
    if (busy || offline) return;
    if (window.confirm('Keep notes on this device?\n\nOpened notes, unsent edits, pending content saves and conflict copies will be stored unencrypted in this browser. Anyone with access to this browser profile may be able to read them. Files and sign-in credentials are not stored.\n\nBrowser storage may be cleared or removed. Device copies are not a backup. Enable device notes?')) onEnable();
  }

  function clear() {
    if (busy) return;
    const warning = (uncommitted ? 'Your open note has changes that did not finish saving on this device. Export them first; they can be lost when this workspace closes.\n\n' : '') + (unsent > 0
      ? `${unsent} ${unsent === 1 ? 'note has' : 'notes have'} unsent edits, pending save requests or conflict copies. These will be permanently removed from this browser. Export anything you want to keep first.\n\n`
      : '');
    if (window.confirm(`Clear this account’s device copies?\n\n${warning}This removes copies for this account and workspace only. Server notes are unchanged.\n\nClear device copies?`)) onClear();
  }

  return <section className="device-panel" aria-labelledby={headingId} aria-busy={busy}>
    <h2 id={headingId} className="device-panel-heading">On this device</h2>
    {enabled ? <>
      <p className="device-panel-hint">Copies available in this browser.</p>
      {records.length ? <ul className="device-copy-list">
        {records.map(record => <li key={record.note.id}>
          <button type="button" className="device-copy" aria-current={record.note.id === selectedId ? 'page' : undefined} disabled={busy} onClick={() => onOpen(record.note.id)}>
            <bdi className="device-copy-title">{record.note.title || 'Untitled'}</bdi>
            <span className="device-copy-state">{copyLabel(record)}</span>
          </button>
        </li>)}
      </ul> : <p className="device-panel-hint">No device copies yet. Open a note to keep a copy here.</p>}
    </> : <>
      <p className="device-panel-hint">Keep opened notes and unsent edits in this browser. Device copies are not a backup.</p>
      <button type="button" className="device-panel-control" disabled={busy || offline || needsVerification} onClick={enable}>Enable device notes…</button>
      {offline && <p className="device-panel-hint">Reconnect and verify your account to enable device notes.</p>}
    </>}
    {(offline || needsVerification) && <div className="device-panel-offline">
      <p className="device-panel-hint">{offline ? 'Offline. Server folders, moves, favorites, history, trash, files and sign-out are unavailable.' : 'Verify your account before sending device edits or using server actions.'}</p>
      <button type="button" className="device-panel-control" disabled={busy} onClick={onReconnect}>Reconnect</button>
    </div>}
    {error && <p className="device-panel-error" role="alert">{error}</p>}
    <details className="device-settings">
      <summary>Device settings</summary>
      <p className="device-panel-hint">Device saving {enabled ? 'enabled' : 'disabled'}.</p>
      <p className="device-panel-hint" role="status">{shellStatus === 'ready' ? 'Offline shell ready.' : shellStatus === 'checking' ? 'Checking offline shell…' : 'Offline shell not ready. Let it prepare online, then reload online and check again.'}</p>
      {shellStatus !== 'ready' && onCheckShell && <button type="button" className="device-panel-control" disabled={busy || shellStatus === 'checking'} onClick={onCheckShell}>Check offline shell</button>}
      {enabled && <>
        <p className="device-panel-hint">Copies are unencrypted. Browser storage can be removed. Export important notes.</p>
        <button type="button" className="device-panel-control" disabled={busy} onClick={clear}>Clear device copies…</button>
      </>}
    </details>
  </section>;
}
