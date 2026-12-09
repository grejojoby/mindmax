package notefile

import (
	"errors"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
)

// errSource means a construct cannot be represented as nodes; the caller keeps its source.
var errSource = errors.New("notefile: keep as markdownSource")

type reader struct {
	src  []byte
	opts *Options
	md   goldmark.Markdown
	cell bool // inside a table cell: <br> is a paragraph break
}

func newReader(src []byte, opts *Options) *reader {
	md := goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList))
	return &reader{src: src, opts: opts, md: md}
}

// markRank fixes the nesting order of marks (outermost first) in documents and in Markdown.
var markRank = map[string]int{"link": 0, "bold": 1, "italic": 2, "strike": 3, "underline": 4, "code": 5}

func sortMarks(m []mark) []mark {
	out := slices.Clone(m)
	slices.SortStableFunc(out, func(a, b mark) int { return markRank[a.Type] - markRank[b.Type] })
	return out
}

func markKey(m []mark) string {
	var b strings.Builder
	for _, x := range m {
		b.WriteString(x.Type)
		if h, ok := x.Attrs["href"].(string); ok {
			b.WriteString("=" + h)
		}
		b.WriteByte(';')
	}
	return b.String()
}

func isPunct(c byte) bool {
	return c > 32 && c < 127 && !unicode.IsLetter(rune(c)) && !unicode.IsDigit(rune(c))
}

var entityRe = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)

// unescapeText resolves backslash escapes and character references, as a renderer would.
func unescapeText(s string) string {
	if !strings.ContainsAny(s, "\\&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\\' && i+1 < len(s) && isPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if c == '&' {
			if m := entityRe.FindString(s[i:]); m != "" {
				if u := html.UnescapeString(m); u != m {
					b.WriteString(u)
					i += len(m)
					continue
				}
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

type skip struct{ lo, hi int }

type inlineCtx struct {
	r         *reader
	skips     []skip
	underline int
	err       error
	out       []*node
}

// inlines converts the inline children of parent. Text inside the skip intervals (byte
// offsets of the source) is dropped; they carve marker lines and trailing fields away.
func (r *reader) inlines(parent ast.Node, skips ...skip) ([]*node, error) {
	ic := &inlineCtx{r: r, skips: skips}
	ic.walk(parent, nil)
	if ic.err != nil {
		return nil, ic.err
	}
	if ic.underline != 0 {
		return nil, errSource
	}
	out, err := r.finishInline(ic.out)
	if err == nil && !r.cell && slices.ContainsFunc(out, func(n *node) bool { return n.Type == cellBreak }) {
		return nil, errSource
	}
	return out, err
}

func (ic *inlineCtx) emit(s string, marks []mark) {
	if s == "" {
		return
	}
	if ic.underline > 0 {
		marks = append(slices.Clone(marks), mark{Type: "underline"})
	}
	ic.out = append(ic.out, &node{Type: "text", Text: &s, Marks: sortMarks(marks)})
}

func (ic *inlineCtx) text(t *ast.Text, marks []mark) {
	seg := t.Segment
	stop := seg.Stop
	skipped := false
	for _, s := range ic.skips {
		if seg.Start >= s.lo && seg.Start < s.hi {
			skipped = true
		} else if seg.Start < s.lo && stop > s.lo {
			stop = s.lo
			if s.lo > seg.Start {
				seg.Stop = stop
			}
		}
	}
	if !skipped {
		s := unescapeText(strings.TrimRight(string(ic.r.src[seg.Start:seg.Stop]), "\n"))
		if stop != t.Segment.Stop {
			s = strings.TrimRight(s, " \t")
		}
		ic.emit(s, marks)
	}
	switch {
	case t.HardLineBreak():
		ic.out = append(ic.out, &node{Type: "hardBreak"})
	case t.SoftLineBreak():
		ic.emit(" ", marks)
	}
}

func (ic *inlineCtx) walk(parent ast.Node, marks []mark) {
	for c := parent.FirstChild(); c != nil && ic.err == nil; c = c.NextSibling() {
		switch v := c.(type) {
		case *ast.Text:
			ic.text(v, marks)
		case *ast.String:
			ic.emit(string(v.Value), marks)
		case *ast.CodeSpan:
			var sb strings.Builder
			for k := v.FirstChild(); k != nil; k = k.NextSibling() {
				if t, ok := k.(*ast.Text); ok {
					sb.Write(t.Segment.Value(ic.r.src))
				}
			}
			ic.emit(strings.ReplaceAll(sb.String(), "\n", " "), append(slices.Clone(marks), mark{Type: "code"}))
		case *ast.Emphasis:
			name := "italic"
			if v.Level >= 2 {
				name = "bold"
			}
			ic.walk(v, append(slices.Clone(marks), mark{Type: name}))
		case *extast.Strikethrough:
			ic.walk(v, append(slices.Clone(marks), mark{Type: "strike"}))
		case *ast.Link:
			if t, ok := v.FirstChild().(*ast.Text); ok && t.Segment.Start > 0 && ic.r.src[t.Segment.Start-1] == '[' && ic.r.src[t.Segment.Start] == '^' {
				ic.emit("[", marks)
				ic.walk(v, marks)
				ic.emit("]", marks)
				break
			}
			href, ok := ic.r.href(string(unescapeBytes(v.Destination)))
			if !ok {
				ic.walk(v, marks)
				break
			}
			n := len(ic.out)
			ic.walk(v, append(slices.Clone(marks), mark{Type: "link", Attrs: map[string]any{"href": href}}))
			if len(ic.out) == n {
				ic.err = errSource
			}
		case *ast.AutoLink:
			dest := string(v.URL(ic.r.src))
			if v.AutoLinkType == ast.AutoLinkEmail {
				dest = "mailto:" + dest
			}
			if href, ok := ic.r.href(dest); ok {
				ic.emit(string(v.Label(ic.r.src)), append(slices.Clone(marks), mark{Type: "link", Attrs: map[string]any{"href": href}}))
			} else {
				ic.emit(string(v.Label(ic.r.src)), marks)
			}
		case *ast.RawHTML:
			var sb strings.Builder
			for i := 0; i < v.Segments.Len(); i++ {
				seg := v.Segments.At(i)
				sb.Write(seg.Value(ic.r.src))
			}
			switch strings.ToLower(sb.String()) {
			case "<u>":
				ic.underline++
			case "</u>":
				if ic.underline--; ic.underline < 0 {
					ic.err = errSource
				}
			case "<br>":
				ic.out = append(ic.out, &node{Type: cellBreak})
			case "<br/>", "<br />":
				if !ic.r.cell {
					ic.err = errSource
					break
				}
				ic.out = append(ic.out, &node{Type: "hardBreak"})
			default:
				ic.err = errSource
			}
		case *ast.Image:
			ic.err = errSource
		case *extast.TaskCheckBox:
		default:
			ic.walk(c, marks)
		}
	}
}

// cellBreak is a temporary node type for <br> inside table cells.
const cellBreak = "\x00br"

func unescapeBytes(b []byte) []byte { return []byte(unescapeText(string(b))) }

// safeHref mirrors the server's link rule so unusable links fall back to text.
func safeHref(s string) bool {
	if s == "" || len(s) > 4096 || strings.TrimSpace(s) != s || strings.ContainsAny(s, "\\") || strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http":
		return u.Host != ""
	case "mailto", "tel":
		return u.Opaque != ""
	case "":
		return u.Host == "" && !strings.HasPrefix(s, "//")
	}
	return false
}

// href maps a Markdown link destination to a document href (contract section 7).
func (r *reader) href(dest string) (string, bool) {
	if dest == "" {
		return "", false
	}
	if u, err := url.Parse(dest); err == nil && u.Scheme == "" && !strings.HasPrefix(dest, "#") && !strings.HasPrefix(dest, "//") && r.opts.Links != nil {
		p := dest
		if i := strings.IndexAny(p, "#?"); i >= 0 {
			p = p[:i]
		}
		if d, err := url.PathUnescape(p); err == nil {
			p = d
		}
		if id, ok := r.opts.Links.NoteForPath(p); ok {
			return "#note=" + id, true
		}
	}
	if !safeHref(dest) {
		return "", false
	}
	return dest, true
}

var wikiRe = regexp.MustCompile(`\[\[([^\[\]\n|]+)(?:\|([^\[\]\n]*))?\]\]`)

func (r *reader) finishInline(in []*node) ([]*node, error) {
	merged := mergeText(in)
	var out []*node
	for _, n := range merged {
		if n.Type != "text" {
			out = append(out, n)
			continue
		}
		if slices.ContainsFunc(n.Marks, func(m mark) bool { return m.Type == "code" || m.Type == "link" }) {
			out = append(out, n)
			continue
		}
		if strings.Contains(*n.Text, "![[") {
			return nil, errSource
		}
		s, last := *n.Text, 0
		for _, loc := range wikiRe.FindAllStringSubmatchIndex(s, -1) {
			target := strings.TrimSpace(s[loc[2]:loc[3]])
			label := target
			if loc[4] >= 0 {
				label = s[loc[4]:loc[5]]
			}
			var id string
			var ok bool
			if r.opts.Links != nil && label != "" {
				id, ok = r.opts.Links.NoteForTitle(target)
			}
			if !ok {
				continue
			}
			if loc[0] > last {
				t := s[last:loc[0]]
				out = append(out, &node{Type: "text", Text: &t, Marks: n.Marks})
			}
			lm := sortMarks(append(slices.Clone(n.Marks), mark{Type: "link", Attrs: map[string]any{"href": "#note=" + id + "&form=wiki"}}))
			out = append(out, &node{Type: "text", Text: &label, Marks: lm})
			last = loc[1]
		}
		if last == 0 {
			out = append(out, n)
		} else if last < len(s) {
			t := s[last:]
			out = append(out, &node{Type: "text", Text: &t, Marks: n.Marks})
		}
	}
	return mergeText(out), nil
}

func mergeText(in []*node) []*node {
	var out []*node
	for _, n := range in {
		if k := len(out) - 1; k >= 0 && n.Type == "text" && out[k].Type == "text" && markKey(out[k].Marks) == markKey(n.Marks) {
			s := *out[k].Text + *n.Text
			out[k] = &node{Type: "text", Text: &s, Marks: out[k].Marks}
			continue
		}
		out = append(out, n)
	}
	return out
}
