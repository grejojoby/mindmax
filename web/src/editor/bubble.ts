/** Where the selection bubble goes: centred above the selection, or below it when there is no room,
 * kept 8px inside the viewport's sides. */
export function bubblePosition(sel: { top: number; bottom: number; left: number; right: number }, width: number, height: number, viewportWidth: number): { left: number; top: number } {
  const edge = 8;
  const above = sel.top - height - 8;
  const top = above >= edge ? above : sel.bottom + 8;
  const left = Math.max(edge, Math.min((sel.left + sel.right) / 2 - width / 2, viewportWidth - width - edge));
  return { left, top };
}
