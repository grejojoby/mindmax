package notefile

import (
	"slices"
	"strings"
)

// Mark nesting in Markdown output: see orderMarks (longest extent outermost, markRank breaks ties).

type inlineWriter struct {
	opts  *Options
	ctx   escCtx
	inTbl bool
}

func newInlineWriter(opts *Options, cell bool, content []*node) *inlineWriter {
	w := &inlineWriter{opts: opts, inTbl: cell}
	w.ctx = escCtx{pairs: map[byte]bool{}, cell: cell}
	for _, n := range content {
		if n.Type == "text" {
			for _, c := range []byte("*_~]") {
				if strings.IndexByte(*n.Text, c) >= 0 {
					w.ctx.pairs[c] = true
				}
			}
		}
	}
	return w
}

// writeInline renders paragraph-level inline content as one Markdown string (lines joined by "\n").
func writeInline(content []*node, opts *Options, cell bool) string {
	for len(content) > 0 && content[len(content)-1].Type == "hardBreak" {
		content = content[:len(content)-1]
	}
	w := newInlineWriter(opts, cell, content)
	s := w.emit(orderMarks(content), 0)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = padSpaces(l, true, true)
		lines[i] = escapeLineStart(l)
	}
	return strings.Join(lines, "\n")
}

// orderMarks fixes the nesting of marks for output. A mark that continues into the next text
// node stays open, so marks are opened longest-extent first (as prosemirror-markdown does);
// marks already open keep their place, ties break by markRank, and code is always innermost.
func orderMarks(in []*node) []*node {
	out := make([]*node, len(in))
	var prev []mark
	for i, n := range in {
		c := *n
		out[i] = &c
		if n.Type != "text" {
			prev = nil
			continue
		}
		has := func(m mark) bool {
			return slices.ContainsFunc(n.Marks, func(x mark) bool { return sameMark(x, m) })
		}
		ext := func(m mark) int {
			k := i
			for k < len(in) && in[k].Type == "text" && slices.ContainsFunc(in[k].Marks, func(x mark) bool { return sameMark(x, m) }) {
				k++
			}
			return k - i
		}
		var cur, fresh []mark
		code := false
		for _, m := range prev {
			if has(m) {
				cur = append(cur, m)
			}
		}
		for _, m := range n.Marks {
			switch {
			case m.Type == "code":
				code = true
			case !slices.ContainsFunc(cur, func(x mark) bool { return sameMark(x, m) }):
				fresh = append(fresh, m)
			}
		}
		slices.SortStableFunc(fresh, func(a, b mark) int {
			if d := ext(b) - ext(a); d != 0 {
				return d
			}
			return markRank[a.Type] - markRank[b.Type]
		})
		cur = append(cur, fresh...)
		prev = slices.Clone(cur)
		if code {
			cur = append(cur, mark{Type: "code"})
		}
		c.Marks = cur
	}
	return out
}

func sameMark(a, b mark) bool {
	return a.Type == b.Type && markKey([]mark{a}) == markKey([]mark{b})
}

func (w *inlineWriter) emit(nodes []*node, level int) string {
	var sb strings.Builder
	for i := 0; i < len(nodes); {
		n := nodes[i]
		if n.Type == "hardBreak" {
			if w.inTbl {
				sb.WriteString("<br/>")
			} else {
				sb.WriteString("\\\n")
			}
			i++
			continue
		}
		if len(n.Marks) <= level {
			sb.WriteString(escapeText(strings.ReplaceAll(*n.Text, "\n", " "), w.ctx, ""))
			i++
			continue
		}
		m := n.Marks[level]
		j := i + 1
		for j < len(nodes) && nodes[j].Type == "text" && len(nodes[j].Marks) > level && sameMark(nodes[j].Marks[level], m) {
			j++
		}
		sb.WriteString(w.wrap(m, nodes[i:j], level))
		i = j
	}
	return sb.String()
}

func (w *inlineWriter) wrap(m mark, run []*node, level int) string {
	if m.Type == "code" {
		var t strings.Builder
		for _, n := range run {
			t.WriteString(*n.Text)
		}
		s := t.String()
		if w.inTbl {
			s = strings.ReplaceAll(s, "|", `\|`)
		}
		return codeSpan(s)
	}
	if m.Type == "link" {
		return w.link(m, run, level)
	}
	inner := w.emit(run, level+1)
	core := strings.Trim(inner, " ")
	if core == "" {
		return inner
	}
	lead, trail := inner[:strings.Index(inner, core)], inner[strings.Index(inner, core)+len(core):]
	var open, closeS string
	switch m.Type {
	case "bold":
		open, closeS = "**", "**"
	case "italic":
		open, closeS = "*", "*"
	case "strike":
		open, closeS = "~~", "~~"
	case "underline":
		open, closeS = "<u>", "</u>"
	}
	return lead + open + core + closeS + trail
}

func codeSpan(s string) string {
	longest, cur := 0, 0
	for _, r := range s {
		if r == '`' {
			if cur++; cur > longest {
				longest = cur
			}
		} else {
			cur = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	pad := ""
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || (strings.HasPrefix(s, " ") && strings.HasSuffix(s, " ") && strings.Trim(s, " ") != "") {
		pad = " "
	}
	return fence + pad + s + pad + fence
}

func escapeDest(s string) string {
	r := strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E")
	return r.Replace(s)
}

func (w *inlineWriter) link(m mark, run []*node, level int) string {
	href, _ := m.Attrs["href"].(string)
	plain := true
	var t strings.Builder
	for _, n := range run {
		if len(n.Marks) > level+1 {
			plain = false
		}
		t.WriteString(*n.Text)
	}
	lk := w.opts.Links
	if id, ok := strings.CutPrefix(href, "#note="); ok {
		wiki := false
		if i := strings.Index(id, "&form=wiki"); i >= 0 {
			id, wiki = id[:i], true
		}
		if wiki && plain && lk != nil && !strings.ContainsAny(t.String(), "[]|\n") {
			if title, ok := lk.TitleForNote(id); ok && !strings.ContainsAny(title, "[]|\n") {
				if t.String() == title {
					return "[[" + title + "]]"
				}
				return "[[" + title + "|" + t.String() + "]]"
			}
		}
		href = "#note=" + id
		if lk != nil {
			if p, ok := lk.PathForNote(id); ok {
				href = escapeDest(p)
			}
		}
	} else {
		href = escapeDest(href)
		if strings.HasPrefix(href, "http") || strings.HasPrefix(href, "mailto") {
			// keep absolute URLs readable: only spaces and parens were escaped
		}
	}
	lw := *w
	lw.ctx.link = true
	return "[" + lw.emit(run, level+1) + "](" + href + ")"
}
