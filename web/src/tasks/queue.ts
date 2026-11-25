// Tasks added offline are queued on the device and sent when the connection is back. Each carries a
// client-chosen id, so a send whose reply was lost is harmless: the server returns the task it already made.
import type { QueuedTask } from '../offline/device-store.ts';

export type FlushResult = { sent: number; dropped: number; stopped: boolean };

/** Sends queued tasks oldest first. A refusal (400/422) drops that task; anything else stops and keeps the rest. */
export async function flushQueue(
  queue: QueuedTask[],
  send: (q: QueuedTask) => Promise<unknown>,
  remove: (id: string) => Promise<unknown>,
  active: () => boolean = () => true,
): Promise<FlushResult> {
  const result: FlushResult = { sent: 0, dropped: 0, stopped: false };
  for (const q of queue) {
    if (!active()) { result.stopped = true; break; }
    try { await send(q); result.sent++; }
    catch (e) {
      const status = (e as { status?: number })?.status;
      if (status === 400 || status === 422) result.dropped++;
      else { result.stopped = true; break; }
    }
    await remove(q.id);
  }
  return result;
}

export const newQueued = (text: string, destination: 'shared' | 'today', date: string, id = crypto.randomUUID()): QueuedTask => ({ id, text: text.trim(), destination, date });
