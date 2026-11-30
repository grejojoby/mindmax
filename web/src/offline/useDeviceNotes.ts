import { useCallback, useEffect, useRef, useState } from 'react';
import { listRecords, putRecord, readRecord, removeRecord, type DeviceRecord, type Profile } from './device-store';

// One ordered stream covers typing, pending intents, acknowledgements and
// recovery choices. A failed write never turns a pending edit into "saved".
export function useDeviceNotes(profile: Profile | null, writerReady: boolean) {
  const [records, setRecords] = useState<DeviceRecord[]>([]);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const active = useRef(profile);
  const writer = useRef(writerReady);
  active.current = profile; writer.current = writerReady;
  const pending = useRef<DeviceRecord | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const stream = useRef<Promise<unknown>>(Promise.resolve());
  const count = useRef(0), failed = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; writer.current = false; if (timer.current) clearTimeout(timer.current); }; }, []);
  useEffect(() => {
    let cancelled = false;
    if (!profile) { setRecords([]); setError(''); failed.current = false; return; }
    listRecords(profile.scope).then(value => { if (!cancelled) setRecords(value); }).catch(reason => {
      if (!cancelled) { failed.current = true; setError(reason instanceof Error ? reason.message : 'Could not read device notes.'); }
    });
    return () => { cancelled = true; };
  }, [profile?.scope]);
  const persist = useCallback((record: DeviceRecord, override?: Profile): Promise<DeviceRecord> => {
    const target = override ?? active.current;
    if (!target) return Promise.resolve(record);
    if (!writer.current) {
      failed.current = true;
      const reason = new Error('This workspace is open elsewhere or device saving is unavailable. Close the other tab and retry.');
      if (mounted.current) { setError(reason.message); setBusy(false); }
      return Promise.reject(reason);
    }
    const snapshot = structuredClone(record);
    count.current++;
    if (mounted.current) setBusy(true);
    const work = stream.current.catch(() => {}).then(() => {
      if (!writer.current || !mounted.current) throw new Error('Device writer access ended before the save.');
      return putRecord(target.scope, snapshot);
    });
    stream.current = work;
    return work.then(saved => {
      if (active.current?.scope === target.scope && mounted.current) {
        setRecords(previous => [...previous.filter(item => item.note.id !== saved.note.id), saved]);
        if (count.current === 1 && !pending.current) { failed.current = false; setError(''); }
      }
      return saved;
    }, reason => {
      failed.current = true;
      if (mounted.current) setError(reason instanceof Error ? reason.message : 'Device save failed. Download a copy.');
      throw reason;
    }).finally(() => {
      count.current--;
      if (mounted.current && count.current === 0 && !pending.current) setBusy(false);
    });
  }, []);
  const flush = useCallback((record: DeviceRecord, override?: Profile) => {
    if (timer.current) { clearTimeout(timer.current); timer.current = null; }
    pending.current = null;
    return persist(record, override);
  }, [persist]);
  const schedule = useCallback((record: DeviceRecord) => {
    if (!active.current) return;
    pending.current = structuredClone(record);
    setBusy(true);
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      timer.current = null;
      const snapshot = pending.current;
      pending.current = null;
      if (snapshot) void persist(snapshot).catch(() => {});
    }, 100);
  }, [persist]);
  const read = useCallback((noteID: string) => active.current ? readRecord(active.current.scope, noteID) : Promise.resolve(null), []);
  const removeClean = useCallback(async (noteID: string) => {
    const target = active.current;
    if (!target) return;
    try {
      if (!writer.current) throw new Error('Device writer access is unavailable.');
      const record = await readRecord(target.scope, noteID);
      if (record && !record.dirty && !record.pending && !record.conflict) {
        await removeRecord(target.scope, noteID);
        if (mounted.current) setRecords(previous => previous.filter(item => item.note.id !== noteID));
      }
    } catch (reason) {
      failed.current = true;
      if (mounted.current) setError(reason instanceof Error ? reason.message : 'Could not invalidate device copies.');
      throw reason;
    }
  }, []);
  // Removes a device copy even with unsent edits. Only for a note the server no longer has (deleted forever or
  // otherwise gone), and only after the person explicitly confirms discarding it.
  const removeDiscarded = useCallback(async (noteID: string) => {
    const target = active.current;
    if (!target) return;
    if (!writer.current) throw new Error('Device writer access is unavailable.');
    if (pending.current?.note.id === noteID) { if (timer.current) { clearTimeout(timer.current); timer.current = null; } pending.current = null; }
    await stream.current.catch(() => {});
    await removeRecord(target.scope, noteID);
    if (mounted.current) setRecords(previous => previous.filter(item => item.note.id !== noteID));
  }, []);
  const refresh = useCallback(async () => {
    const target = active.current;
    if (!target) return [];
    const copies = await listRecords(target.scope);
    if (mounted.current && active.current?.scope === target.scope) setRecords(copies);
    return copies;
  }, []);
  const discardPending = useCallback(async () => {
    // Called only after explicit destructive confirmation. Cancel the debounce
    // before clearing the profile so it cannot enqueue another write afterward.
    if (timer.current) { clearTimeout(timer.current); timer.current = null; }
    pending.current = null;
    await stream.current.catch(() => {});
    if (mounted.current && count.current === 0) setBusy(false);
  }, []);
  return { records, error, busy, persist, flush, schedule, read, removeClean, removeDiscarded, refresh, discardPending,
    uncommitted: () => !!pending.current || count.current > 0 || failed.current,
    hasFailure: () => failed.current,
    wait: () => stream.current,
  };
}
