// TypeScript mirror of internal/filenames (Go), following docs/files-contract.md section 3.
// Both sides are checked against internal/filenames/testdata/names.json.

const forbidden = new Set(['/', '\\', ':', '*', '?', '"', '<', '>', '|']);
const maxNameBytes = 200;
const encoder = new TextEncoder();
const decoder = new TextDecoder();

function replaceForbidden(s: string): string {
  let out = '';
  for (const ch of s) {
    const cp = ch.codePointAt(0) ?? 0;
    out += cp < 0x20 || cp === 0x7f || forbidden.has(ch) ? '-' : ch;
  }
  return out;
}

// Removes leading dots and trailing spaces and dots.
function trim(s: string): string {
  return s.replace(/^\.+/, '').replace(/[ .]+$/, '');
}

// Upper-cases ASCII letters only, matching the Go side.
function asciiUpper(s: string): string {
  return s.replace(/[a-z]/g, c => c.toUpperCase());
}

function reservedDevice(s: string): boolean {
  const base = asciiUpper(s.split('.', 1)[0]);
  if (base === 'CON' || base === 'PRN' || base === 'AUX' || base === 'NUL') return true;
  return base.length === 4 && /^(COM|LPT)[1-9]$/.test(base);
}

/** Base name (without `.md`) for a note title; `needsTitle` means the exact title goes in front matter. */
export function fileName(title: string): { name: string; needsTitle: boolean } {
  let s = trim(replaceForbidden(title.normalize('NFC')));
  if (s === '') s = 'Untitled';
  if (reservedDevice(s)) s += ' (note)';
  else if (asciiUpper(s) === '_ATTACHMENTS') s += ' (note)';
  const bytes = encoder.encode(s);
  if (bytes.length > maxNameBytes) {
    // Back up to a code-point boundary: continuation bytes look like 10xxxxxx.
    let cut = maxNameBytes;
    while ((bytes[cut] & 0xc0) === 0x80) cut--;
    s = trim(decoder.decode(bytes.slice(0, cut)));
    if (s === '') s = 'Untitled';
  }
  return { name: s, needsTitle: s !== title };
}

/**
 * Collision key for sibling names: NFC, then lowercase. Go uses strings.ToLower (simple case
 * mapping per rune). JS toLowerCase() on a whole string is context-sensitive (final sigma) and
 * maps U+0130 to two code points, so lowercase per code point and map U+0130 to 'i' to match Go.
 */
export function nameKey(name: string): string {
  return Array.from(name.normalize('NFC'), ch => (ch === 'İ' ? 'i' : ch.toLowerCase())).join('');
}

/** Returns `name` if no sibling collides with it under nameKey, else the first free " (n)" with n >= 2. */
export function unique(name: string, siblings: readonly string[]): string {
  const taken = new Set(siblings.map(nameKey));
  if (!taken.has(nameKey(name))) return name;
  for (let n = 2; ; n++) {
    const candidate = `${name} (${n})`;
    if (!taken.has(nameKey(candidate))) return candidate;
  }
}
