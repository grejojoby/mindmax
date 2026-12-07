import { createLowlight } from 'lowlight';
import bash from 'highlight.js/lib/languages/bash';
import diff from 'highlight.js/lib/languages/diff';
import go from 'highlight.js/lib/languages/go';
import javascript from 'highlight.js/lib/languages/javascript';
import json from 'highlight.js/lib/languages/json';
import markdown from 'highlight.js/lib/languages/markdown';
import python from 'highlight.js/lib/languages/python';
import sql from 'highlight.js/lib/languages/sql';
import swift from 'highlight.js/lib/languages/swift';
import typescript from 'highlight.js/lib/languages/typescript';
import yaml from 'highlight.js/lib/languages/yaml';

// The code block languages that get colours and a place in the picker (D1, storyboard approved 7 December 2026).
// Only these grammars are bundled. `value` is what the document stores in `codeBlock.language`; `aliases` are other
// stored spellings that are coloured the same (a fence written ```sh or ```golang keeps its text).
export const CODE_LANGUAGES = [
  { value: 'bash', label: 'Bash', aliases: ['sh', 'shell', 'zsh'] },
  { value: 'go', label: 'Go', aliases: ['golang'] },
  { value: 'typescript', label: 'TypeScript', aliases: ['ts', 'tsx'] },
  { value: 'javascript', label: 'JavaScript', aliases: ['js', 'jsx'] },
  { value: 'json', label: 'JSON', aliases: [] },
  { value: 'yaml', label: 'YAML', aliases: ['yml'] },
  { value: 'sql', label: 'SQL', aliases: [] },
  { value: 'python', label: 'Python', aliases: ['py'] },
  { value: 'swift', label: 'Swift', aliases: [] },
  { value: 'diff', label: 'Diff', aliases: ['patch'] },
  { value: 'markdown', label: 'Markdown', aliases: ['md'] },
] as const;

/** The curated language a stored value means (by name or alias), or null: plain text, or unknown and left alone. */
export function languageEntry(value: unknown) {
  if (typeof value !== 'string' || value === '') return null;
  const v = value.toLowerCase();
  return CODE_LANGUAGES.find(l => l.value === v || (l.aliases as readonly string[]).includes(v)) ?? null;
}

// A block longer than this is left uncoloured so typing never waits on the highlighter (measured, see
// docs/evaluations/dev-notes-d1-d2-d12.md). It still works as a code block.
export const HIGHLIGHT_LIMIT = 30_000;

const lowlight = createLowlight({ bash, diff, go, javascript, json, markdown, python, sql, swift, typescript, yaml });
const plain = { type: 'root' as const, children: [], data: { language: null, relevance: 0 } };

/**
 * What the code block extension is given instead of the bare lowlight instance. The stock extension guesses a
 * language (highlightAuto) when none is set or it is unknown; the person chooses, so a guess is never made and an
 * unknown or oversized block stays plain.
 */
export const codeLowlight = {
  listLanguages: () => CODE_LANGUAGES.map(l => l.value) as string[],
  registered: (name: string) => languageEntry(name) !== null,
  highlight: (name: string, text: string) => {
    const entry = languageEntry(name);
    return entry && text.length <= HIGHLIGHT_LIMIT ? lowlight.highlight(entry.value, text) : plain;
  },
  highlightAuto: () => plain,
};
