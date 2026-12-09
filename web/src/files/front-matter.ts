// TypeScript mirror of the new-file front matter writer in internal/notefile/frontmatter.go
// (docs/files-contract.md section 4). Only writing is ported; reading stays in Go.

export type NoteMeta = { id?: string; title?: string; icon?: string; attachments?: string[]; templates?: boolean };

const yamlWord = /^(true|false|null|yes|no|on|off|y|n|~|[-+]?[0-9][0-9_.,:eE+-]*|0x[0-9a-f]+|\.inf|\.nan)$/i;
// Go's unicode.IsSpace set (TrimSpace), which differs from String.trim at U+FEFF.
const goSpaceClass = '[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]';
const goSpace = new RegExp(`^${goSpaceClass}+|${goSpaceClass}+$`, 'g');

function isControl(cp: number): boolean {
  return cp < 0x20 || (cp >= 0x7f && cp <= 0x9f);
}

function needsQuote(s: string): boolean {
  if (s === '' || s !== s.replace(goSpace, '') || yamlWord.test(s)) return true;
  if ('-?:,[]{}#&*!|>\'"%@`'.includes(s[0])) return true;
  if (s.includes(': ') || s.includes(' #') || s.endsWith(':')) return true;
  for (const c of s) {
    const cp = c.codePointAt(0) ?? 0;
    if (isControl(cp) || cp === 0x2028 || cp === 0x2029 || cp === 0xfffd) return true;
  }
  return false;
}

function quoteYAML(s: string): string {
  let out = '"';
  for (const c of s) {
    const cp = c.codePointAt(0) ?? 0;
    if (c === '"' || c === '\\') out += '\\' + c;
    else if (c === '\n') out += '\\n';
    else if (c === '\t') out += '\\t';
    else if (c === '\r') out += '\\r';
    else if (isControl(cp) || cp === 0x2028 || cp === 0x2029) out += '\\u' + cp.toString(16).toUpperCase().padStart(4, '0');
    else out += c;
  }
  return out + '"';
}

const yamlScalar = (s: string) => (needsQuote(s) ? quoteYAML(s) : s);

/** The canonical front matter of a new file, or '' when meta is empty. */
export function newFrontMatter(m: NoteMeta): string {
  let b = '';
  if (m.id) b += 'mindmax-id: ' + yamlScalar(m.id) + '\n';
  if (m.title) b += 'title: ' + yamlScalar(m.title) + '\n';
  if (m.icon) b += 'mindmax-icon: ' + quoteYAML(m.icon) + '\n';
  if (m.attachments?.length) b += 'mindmax-attachments:\n' + m.attachments.map(a => '  - ' + yamlScalar(a) + '\n').join('');
  if (m.templates) b += 'mindmax-templates: true\n';
  return b === '' ? '' : '---\n' + b + '---\n';
}
