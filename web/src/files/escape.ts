// TypeScript mirror of internal/notefile/escape.go (docs/files-contract.md section 6).
// Go works on UTF-8 bytes, so escapeText does too: the results must match byte for byte.

const encoder = new TextEncoder();
const decoder = new TextDecoder();

export type EscCtx = {
  pairs: Set<string>; // characters that could pair with another occurrence in the paragraph
  cell: boolean; // inside a table cell: `|` must be escaped
  link: boolean; // inside link text: brackets must be escaped
};

const startHash = /^ {0,3}#{1,6}(?:[ \t]|$)/;
const startList = /^ {0,3}[-+*](?:[ \t]|$)/;
const startOrd = /^ {0,3}[0-9]{1,9}[.)](?:[ \t]|$)/;
const startRule = /^ {0,3}(?:[-=*_][ \t]*)+$/;
const startEnt = /^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});/;

const ch = (c: string) => c.charCodeAt(0);

function isWordByte(c: number): boolean {
  return c >= 0x80 || c === 0x5f || (c >= 0x30 && c <= 0x39) || (c >= 0x61 && c <= 0x7a) || (c >= 0x41 && c <= 0x5a);
}

function isPunct(c: number): boolean {
  return c > 32 && c < 127 && !/[A-Za-z0-9]/.test(String.fromCharCode(c));
}

/** Escapes the characters of s that would change how the text parses. */
export function escapeText(s: string, c: EscCtx): string {
  const bs = encoder.encode(s);
  // Latin-1 view of the bytes: the patterns are ASCII, and Go tests single bytes as runes.
  const bin = Array.from(bs, b => String.fromCharCode(b)).join('');
  const out: number[] = [];
  for (let i = 0; i < bs.length; i++) {
    const b = bs[i];
    const ca = String.fromCharCode(b);
    const next = i + 1 < bs.length ? bs[i + 1] : -1;
    let esc = false;
    switch (ca) {
      case '\\': esc = next === -1 || isPunct(next); break;
      case '*': case '~': esc = c.pairs.has(ca); break;
      case '`': esc = true; break;
      case '_':
        if (c.pairs.has('_')) esc = !(i > 0 && isWordByte(bs[i - 1]) && next !== -1 && isWordByte(next));
        break;
      case '[': esc = c.link || c.pairs.has(']'); break;
      case ']': esc = c.link; break;
      case '<': esc = next !== -1 && (/\p{L}/u.test(String.fromCharCode(next)) || '/!?'.includes(String.fromCharCode(next))); break;
      case '&': esc = startEnt.test(bin.slice(i)); break;
      case '|': esc = c.cell; break;
    }
    if (esc) out.push(ch('\\'));
    out.push(b);
  }
  return decoder.decode(Uint8Array.from(out));
}

function escapeAt(s: string, i: number): string {
  if (i < 0 || (i > 0 && s[i - 1] === '\\')) return s;
  return s.slice(0, i) + '\\' + s.slice(i);
}

function indexAny(s: string, chars: string): number {
  for (let i = 0; i < s.length; i++) if (chars.includes(s[i])) return i;
  return -1;
}

/** Protects a line whose first characters would start a block. line is already inline-escaped. */
export function escapeLineStart(line: string): string {
  if (line === '') return line;
  const trimmed = line.replace(/^ +/, '');
  if (startHash.test(line)) return escapeAt(line, line.indexOf('#'));
  if (line[0] === '>' || (trimmed.startsWith('>') && line.length - trimmed.length < 4)) return escapeAt(line, line.indexOf('>'));
  if (startList.test(line)) return escapeAt(line, indexAny(line, '-+*'));
  if (startOrd.test(line)) return escapeAt(line, indexAny(line, '.)'));
  if (startRule.test(line)) return escapeAt(line, indexAny(line, '-=*_'));
  return line;
}

/** Turns edge spaces of a line, which a parser would trim, into character references. */
export function padSpaces(line: string): string {
  if (line.startsWith(' ')) line = '&#32;' + line.slice(1);
  if (line.endsWith(' ')) line = line.slice(0, -1) + '&#32;';
  return line;
}
