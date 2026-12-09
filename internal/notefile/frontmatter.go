package notefile

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Meta is the Mindmax data kept in front matter (files contract, section 4).
// Title is the front matter `title` only; it is empty when the file name holds the title.
type Meta struct {
	ID          string   `json:"id,omitempty"`
	Title       string   `json:"title,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	Templates   bool     `json:"templates,omitempty"`
}

type fmEntry struct {
	key string // "" for leading comments or blank lines
	raw string // the key line and its continuation lines, each ending in "\n"
}

// frontMatter is a parsed front matter block (LF-normalised). When opaque, it is kept
// exactly and never touched, and meta is empty.
type frontMatter struct {
	raw     string
	entries []fmEntry
	opaque  bool
	meta    Meta
}

var fmKeyLine = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_. -]*):(?:[ \t]+(.*))?$`)

const (
	keyID, keyTitle, keyIcon, keyAtt, keyTpl = "mindmax-id", "title", "mindmax-icon", "mindmax-attachments", "mindmax-templates"
)

func mindmaxKey(k string) bool {
	switch k {
	case keyID, keyTitle, keyIcon, keyAtt, keyTpl:
		return true
	}
	return false
}

// splitFrontMatter finds front matter at the very start of text. It returns nil and 0 when
// there is none, otherwise the parsed block and the offset where the body starts.
func splitFrontMatter(text string) (*frontMatter, int) {
	if !strings.HasPrefix(text, "---\n") {
		return nil, 0
	}
	pos := 4
	for pos <= len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		var line string
		next := len(text)
		if end < 0 {
			line = text[pos:]
		} else {
			line = text[pos : pos+end]
			next = pos + end + 1
		}
		if line == "---" || line == "..." {
			fm := &frontMatter{raw: text[:next]}
			fm.parse(text[4:pos])
			return fm, next
		}
		if end < 0 {
			break
		}
		pos = next
	}
	return nil, 0
}

func (fm *frontMatter) parse(inner string) {
	lines := splitKeepNL(inner)
	var cur *fmEntry
	for _, l := range lines {
		t := strings.TrimRight(l, "\n")
		if m := fmKeyLine.FindStringSubmatch(t); m != nil && !strings.HasPrefix(t, " ") {
			fm.entries = append(fm.entries, fmEntry{key: strings.TrimSpace(m[1]), raw: l})
			cur = &fm.entries[len(fm.entries)-1]
			continue
		}
		cont := t == "" || strings.TrimSpace(t) == "" || t[0] == ' ' || t[0] == '\t' || t[0] == '#' || strings.HasPrefix(t, "- ") || t == "-"
		if !cont {
			fm.opaque = true
			return
		}
		if cur == nil || t != "" && t[0] == '#' {
			fm.entries = append(fm.entries, fmEntry{raw: l})
			cur = &fm.entries[len(fm.entries)-1]
			continue
		}
		cur.raw += l
	}
	seen := map[string]bool{}
	for _, e := range fm.entries {
		if !mindmaxKey(e.key) {
			continue
		}
		if seen[e.key] || !fm.setMeta(e) {
			fm.opaque, fm.meta = true, Meta{}
			return
		}
		seen[e.key] = true
	}
}

func splitKeepNL(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, s+"\n")
			break
		}
		out = append(out, s[:i+1])
		s = s[i+1:]
	}
	return out
}

// entryValue returns the text after the key's colon and the continuation lines.
func entryValue(e fmEntry) (string, []string) {
	lines := splitKeepNL(e.raw)
	first := strings.TrimRight(lines[0], "\n")
	v := strings.TrimSpace(first[strings.Index(first, ":")+1:])
	var rest []string
	for _, l := range lines[1:] {
		rest = append(rest, strings.TrimRight(l, "\n"))
	}
	return v, rest
}

func (fm *frontMatter) setMeta(e fmEntry) bool {
	v, rest := entryValue(e)
	switch e.key {
	case keyID, keyTitle, keyIcon:
		for _, r := range rest {
			if s := strings.TrimSpace(r); s != "" && s[0] != '#' {
				return false
			}
		}
		s, ok := parseScalar(v)
		if !ok {
			return false
		}
		switch e.key {
		case keyID:
			fm.meta.ID = s
		case keyTitle:
			fm.meta.Title = s
		default:
			fm.meta.Icon = s
		}
	case keyTpl:
		switch v {
		case "true":
			fm.meta.Templates = true
		case "false", "":
		default:
			return false
		}
	case keyAtt:
		items, ok := parseList(v, rest)
		if !ok {
			return false
		}
		fm.meta.Attachments = items
	}
	return true
}

func parseList(v string, rest []string) ([]string, bool) {
	if strings.HasPrefix(v, "[") {
		if !strings.HasSuffix(v, "]") {
			return nil, false
		}
		inner := strings.TrimSpace(v[1 : len(v)-1])
		var out []string
		for inner != "" {
			var item string
			if inner[0] == '"' || inner[0] == '\'' {
				end := quotedEnd(inner)
				if end < 0 {
					return nil, false
				}
				item, inner = inner[:end], strings.TrimSpace(inner[end:])
				if inner != "" {
					if inner[0] != ',' {
						return nil, false
					}
					inner = strings.TrimSpace(inner[1:])
				}
			} else {
				i := strings.IndexByte(inner, ',')
				if i < 0 {
					item, inner = inner, ""
				} else {
					item, inner = inner[:i], strings.TrimSpace(inner[i+1:])
				}
			}
			s, ok := parseScalar(strings.TrimSpace(item))
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	if v != "" && v[0] != '#' {
		return nil, false
	}
	var out []string
	for _, r := range rest {
		t := strings.TrimSpace(r)
		if t == "" || t[0] == '#' {
			continue
		}
		if !strings.HasPrefix(t, "- ") {
			return nil, false
		}
		s, ok := parseScalar(strings.TrimSpace(t[2:]))
		if !ok || s == "" {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// quotedEnd returns the index just past the closing quote of the quoted scalar at s[0].
func quotedEnd(s string) int {
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q:
			if q == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			return i + 1
		}
	}
	return -1
}

// parseScalar reads a YAML plain, single- or double-quoted scalar. ok is false for anything
// else (block scalars, anchors, flow collections, tags), which callers treat as not understood.
func parseScalar(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" || v == "~" || v == "null" {
		return "", true
	}
	switch v[0] {
	case '"', '\'':
		end := quotedEnd(v)
		if end < 0 {
			return "", false
		}
		if t := strings.TrimSpace(v[end:]); t != "" && t[0] != '#' {
			return "", false
		}
		body := v[1 : end-1]
		if v[0] == '\'' {
			return strings.ReplaceAll(body, "''", "'"), true
		}
		s, err := strconv.Unquote(`"` + strings.ReplaceAll(body, `\/`, "/") + `"`)
		return s, err == nil
	case '|', '>', '&', '*', '!', '%', '@', '`', '[', '{':
		return "", false
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	if strings.Contains(v, ": ") || strings.HasSuffix(v, ":") {
		return "", false
	}
	return v, true
}

var yamlWord = regexp.MustCompile(`(?i)^(true|false|null|yes|no|on|off|y|n|~|[-+]?[0-9][0-9_.,:eE+-]*|0x[0-9a-f]+|\.inf|\.nan)$`)

func needsQuote(s string) bool {
	if s == "" || s != strings.TrimSpace(s) || yamlWord.MatchString(s) {
		return true
	}
	if strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(s[0])) {
		return true
	}
	if strings.Contains(s, ": ") || strings.Contains(s, " #") || strings.HasSuffix(s, ":") {
		return true
	}
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' || r == utf8.RuneError })
}

func quoteYAML(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			b.WriteString(`\u` + strings.ToUpper(strconv.FormatInt(int64(r)+0x10000, 16)[1:]))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func yamlScalar(s string) string {
	if needsQuote(s) {
		return quoteYAML(s)
	}
	return s
}

// renderKey writes one Mindmax key canonically, or "" when the value is unset.
func renderKey(key string, m Meta) string {
	switch key {
	case keyID:
		if m.ID != "" {
			return keyID + ": " + yamlScalar(m.ID) + "\n"
		}
	case keyTitle:
		if m.Title != "" {
			return keyTitle + ": " + yamlScalar(m.Title) + "\n"
		}
	case keyIcon:
		if m.Icon != "" {
			return keyIcon + ": " + quoteYAML(m.Icon) + "\n"
		}
	case keyAtt:
		if len(m.Attachments) > 0 {
			var b strings.Builder
			b.WriteString(keyAtt + ":\n")
			for _, a := range m.Attachments {
				b.WriteString("  - " + yamlScalar(a) + "\n")
			}
			return b.String()
		}
	case keyTpl:
		if m.Templates {
			return keyTpl + ": true\n"
		}
	}
	return ""
}

var fmKeyOrder = []string{keyID, keyTitle, keyIcon, keyAtt, keyTpl}

func metaEqual(key string, a, b Meta) bool {
	switch key {
	case keyID:
		return a.ID == b.ID
	case keyTitle:
		return a.Title == b.Title
	case keyIcon:
		return a.Icon == b.Icon
	case keyAtt:
		return slices.Equal(a.Attachments, b.Attachments)
	}
	return a.Templates == b.Templates
}

// newFrontMatter is the canonical front matter of a new file, or "" when m is empty.
func newFrontMatter(m Meta) string {
	var b strings.Builder
	for _, k := range fmKeyOrder {
		b.WriteString(renderKey(k, m))
	}
	if b.Len() == 0 {
		return ""
	}
	return "---\n" + b.String() + "---\n"
}

// update returns the front matter text for m. Unknown keys and unchanged Mindmax keys keep
// their bytes; changed keys are replaced in place; new keys are appended at the end.
func (fm *frontMatter) update(m Meta) string {
	if fm.opaque {
		return fm.raw
	}
	var b strings.Builder
	b.WriteString("---\n")
	seen := map[string]bool{}
	for _, e := range fm.entries {
		if !mindmaxKey(e.key) {
			b.WriteString(e.raw)
			continue
		}
		seen[e.key] = true
		if metaEqual(e.key, fm.meta, m) {
			b.WriteString(e.raw)
		} else {
			b.WriteString(renderKey(e.key, m))
		}
	}
	for _, k := range fmKeyOrder {
		if !seen[k] {
			b.WriteString(renderKey(k, m))
		}
	}
	closer := "---\n"
	if i := strings.LastIndex(strings.TrimSuffix(fm.raw, "\n"), "\n"); i >= 0 {
		closer = fm.raw[i+1:]
	}
	b.WriteString(closer)
	return b.String()
}
