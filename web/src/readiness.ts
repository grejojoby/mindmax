// The response is deliberately narrow: reachability alone does not mean ready.
export async function checkReadiness(
  signal: AbortSignal,
  fetcher: typeof fetch = fetch,
  timeoutMs = 5_000,
): Promise<boolean> {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), timeoutMs);
  try {
    const response = await fetcher('/readyz', {
      signal: AbortSignal.any([signal, timeout.signal]),
      cache: 'no-store',
      headers: { Accept: 'application/json' },
    });
    if (response.status !== 200) return false;
    const body: unknown = await response.json();
    return typeof body === 'object' && body !== null &&
      'status' in body && body.status === 'ready';
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}
