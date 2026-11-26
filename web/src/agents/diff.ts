// Line diff for reviewing proposed edits: the longest common subsequence of lines, marked kept / removed / added.
export type DiffLine = { kind: 'same' | 'removed' | 'added'; text: string };

export function diffLines(before: string[], after: string[]): DiffLine[] {
  const n = before.length, m = after.length;
  // Notes are bounded (20,000 characters read); fall back to "all removed, all added" for very long inputs.
  if (n * m > 4_000_000) return [...before.map(text => ({ kind: 'removed' as const, text })), ...after.map(text => ({ kind: 'added' as const, text }))];
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) lcs[i][j] = before[i] === after[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
  const out: DiffLine[] = [];
  let i = 0, j = 0;
  while (i < n && j < m) {
    if (before[i] === after[j]) { out.push({ kind: 'same', text: before[i] }); i++; j++; }
    else if (lcs[i + 1][j] >= lcs[i][j + 1]) out.push({ kind: 'removed', text: before[i++] });
    else out.push({ kind: 'added', text: after[j++] });
  }
  while (i < n) out.push({ kind: 'removed', text: before[i++] });
  while (j < m) out.push({ kind: 'added', text: after[j++] });
  return out;
}

/** Plain-language description of a step from the run log. */
export function stepText(s: { tool: string; detail?: string; result: string }): string {
  const d = s.detail ? `"${s.detail}"` : '';
  switch (s.tool) {
    case 'search_notes': return `Searched notes for ${d} (${s.result})`;
    case 'read_note': return `Read ${d}`;
    case 'propose_create_note': return `Proposed a new note ${d}`;
    case 'propose_edit_note': return `Proposed an edit to ${d}`;
    case 'propose_move_note': return `Proposed moving ${d}`;
    case 'finish': return `Finished: ${s.result}`;
    case 'unsupported': return `Asked for an unavailable tool ${d}; refused`;
  }
  return `${s.tool}: ${s.result}`;
}
