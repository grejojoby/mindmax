/** True only when this page is controlled by a worker with a complete shell. */
export async function registerOfflineShell(): Promise<{ ready: boolean }> {
  if (!('serviceWorker' in navigator)) return { ready: false };
  try {
    await navigator.serviceWorker.register('/sw.js', { scope: '/', updateViaCache: 'none' });
    const controller = navigator.serviceWorker.controller;
    if (!controller || controller.state !== 'activated') return { ready: false };
    return await new Promise((resolve) => {
      const channel = new MessageChannel();
      const timer = window.setTimeout(() => { channel.port1.close(); resolve({ ready: false }); }, 3000);
      channel.port1.onmessage = (event: MessageEvent<unknown>) => {
        window.clearTimeout(timer);
        channel.port1.close();
        const data = event.data as { ready?: unknown } | null;
        resolve({ ready: data?.ready === true && navigator.serviceWorker.controller === controller });
      };
      controller.postMessage('mindmax-shell-ready', [channel.port2]);
    });
  } catch {
    return { ready: false };
  }
}
