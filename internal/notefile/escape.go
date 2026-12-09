package notefile

import (
	"regexp"
	"strings"
	"unicode"
)

// escCtx describes the paragraph an inline run is written into.
type escCtx struct {
	pairs   map[byte]bool // characters that could pair with another occurrence in the paragraph
	cell    bool          // inside a table cell: `|` must be escaped
	link    bool          // inside link text: brackets must be escaped
	strong  bool          // aggressive mode: escape every ASCII punctuation character that has meaning
	lineBeg bool          // the run starts at the start of a Markdown line
}

var (
	startHash  = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t]|$)`)
	startList  = regexp.MustCompile(`^ {0,3}[-+*](?:[ \t]|$)`)
	startOrd   = regexp.MustCompile(`^ {0,3}[0-9]{1,9}[.)](?:[ \t]|$)`)
	startRule  = regexp.MustCompile(`^ {0,3}(?:[-=*_][ \t]*)+$`)
	startEntRe = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
)

// escapeText escapes the characters of s that would change how the text parses (contract
// section 6). first and last say whether s begins or ends a Markdown line, which is where
// block syntax and trimmed whitespace matter. rest is the text of the whole line, used for
// line-start checks.
func escapeText(s string, c escCtx, line string) string {
	var b strings.Builder
	bs := []byte(s)
	for i := 0; i < len(bs); i++ {
		ch := bs[i]
		esc := false
		switch ch {
		case '\\':
			esc = i+1 == len(bs) || isPunct(bs[i+1])
		case '*', '~':
			esc = c.strong || c.pairs[ch]
		case '`':
			esc = true
		case '_':
			if c.strong || c.pairs[ch] {
				l, r := i > 0 && isWordByte(bs[i-1]), i+1 < len(bs) && isWordByte(bs[i+1])
				esc = !(l && r)
			}
		case '[':
			esc = c.strong || c.link || c.pairs[']']
		case ']':
			esc = c.strong || c.link
		case '!':
			esc = c.strong && i+1 < len(bs) && bs[i+1] == '['
		case '<':
			esc = i+1 < len(bs) && (unicode.IsLetter(rune(bs[i+1])) || strings.IndexByte("/!?", bs[i+1]) >= 0)
		case '&':
			esc = startEntRe.MatchString(s[i:])
		case '|':
			esc = c.cell || c.strong
		case '$', '%':
			esc = c.strong || (i+1 < len(bs) && bs[i+1] == ch && i == 0 && c.lineBeg)
		case '#':
			esc = c.strong && i == 0
		}
		if esc {
			b.WriteByte('\\')
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func isWordByte(c byte) bool {
	return c >= 0x80 || c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// escapeLineStart protects a line whose first characters would start a block. line is the
// already inline-escaped text of the line.
func escapeLineStart(line string) string {
	switch {
	case line == "":
		return line
	case startHash.MatchString(line):
		return escapeAt(line, strings.IndexByte(line, '#'))
	case line[0] == '>' || strings.HasPrefix(strings.TrimLeft(line, " "), ">") && len(line)-len(strings.TrimLeft(line, " ")) < 4:
		return escapeAt(line, strings.IndexByte(line, '>'))
	case startList.MatchString(line):
		return escapeAt(line, strings.IndexAny(line, "-+*"))
	case startOrd.MatchString(line):
		return escapeAt(line, strings.IndexAny(line, ".)"))
	case startRule.MatchString(line):
		return escapeAt(line, strings.IndexAny(line, "-=*_"))
	}
	return line
}

func escapeAt(s string, i int) string {
	if i < 0 || (i > 0 && s[i-1] == '\\') {
		return s
	}
	return s[:i] + `\` + s[i:]
}

// padSpaces turns edge whitespace of a line, which a parser would trim, into character references.
func padSpaces(line string, lead, trail bool) string {
	if lead && strings.HasPrefix(line, " ") {
		line = "&#32;" + line[1:]
	}
	if trail && strings.HasSuffix(line, " ") {
		line = line[:len(line)-1] + "&#32;"
	}
	return line
}
