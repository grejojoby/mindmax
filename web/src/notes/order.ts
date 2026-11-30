// Sidebar project order helpers (review, 30 November 2026).
/** The order with `dragged` placed just before `target` (dropping a project heading on another project). */
export function placeBefore(ids: string[], dragged: string, target: string): string[] {
  const rest = ids.filter(id => id !== dragged);
  const at = rest.indexOf(target);
  return at < 0 || !ids.includes(dragged) ? ids : [...rest.slice(0, at), dragged, ...rest.slice(at)];
}
/** The order with `id` moved one place up (-1) or down (+1). */
export function moveBy(ids: string[], id: string, step: -1 | 1): string[] {
  const from = ids.indexOf(id), to = from + step;
  if (from < 0 || to < 0 || to >= ids.length) return ids;
  const out = [...ids];
  [out[from], out[to]] = [out[to], out[from]];
  return out;
}
