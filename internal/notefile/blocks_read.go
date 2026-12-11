package notefile

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/grejojoby/mindmax/internal/notedoc"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

type span struct{ start, end int }

// bp converts the top-level blocks of one body and remembers each block's source span.
type bp struct {
	r      *reader
	src    []byte
	kids   []ast.Node
	spans  []span
	tables int
	depth  int
}

var (
	hrRe        = regexp.MustCompile(`^ {0,3}(?:(?:- *){3,}|(?:\* *){3,}|(?:_ *){3,})$`)
	fenceOpenRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	toggleOpen  = regexp.MustCompile(`^<details(?: open)?>\n<summary>(.*)</summary>$`)
	footnoteRe  = regexp.MustCompile(`^ {0,3}\[\^[^\]\s]+\]:`)
)

// parseBody splits a body into top-level blocks and their spans.
func parseBody(body string, opts *Options) ([]unit, []*node) {
	if strings.TrimSpace(body) == "" {
		return nil, nil
	}
	src := []byte(body)
	r := newReader(src, opts)
	root := r.md.Parser().Parse(text.NewReader(src))
	p := &bp{r: r, src: src}
	for c := root.FirstChild(); c != nil; c = c.NextSibling() {
		p.kids = append(p.kids, c)
	}
	p.computeSpans()
	nodes, units := p.seq(0, len(p.kids), true)
	return units, nodes
}

func (p *bp) lineStart(i int) int { return bytes.LastIndexByte(p.src[:i], '\n') + 1 }
func (p *bp) lineEnd(i int) int {
	if j := bytes.IndexByte(p.src[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(p.src)
}

// scan returns the start of the first line at or after from that is not blank and, when re
// is non-nil, matches re.
func (p *bp) scan(from int, re *regexp.Regexp) int {
	if from > 0 && from <= len(p.src) && p.src[from-1] != '\n' {
		from = p.lineEnd(from) + 1
	}
	for i := from; i < len(p.src); i = p.lineEnd(i) + 1 {
		line := p.src[i:p.lineEnd(i)]
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if re == nil || re.Match(line) {
			return i
		}
	}
	return len(p.src)
}

func (p *bp) extent(n ast.Node) (lo, hi int) {
	lo, hi = -1, -1
	add := func(s, e int) {
		if lo < 0 || s < lo {
			lo = s
		}
		if e > hi {
			hi = e
		}
	}
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if t, ok := c.(*ast.Text); ok {
			add(t.Segment.Start, t.Segment.Stop)
		}
		if c.Type() == ast.TypeBlock {
			ls := c.Lines()
			for i := 0; i < ls.Len(); i++ {
				add(ls.At(i).Start, ls.At(i).Stop)
			}
		}
		if h, ok := c.(*ast.HTMLBlock); ok && h.HasClosure() {
			add(h.ClosureLine.Start, h.ClosureLine.Stop)
		}
		return ast.WalkContinue, nil
	})
	return
}

func (p *bp) fenceEnd(start int) int {
	m := fenceOpenRe.FindSubmatch(p.src[start:p.lineEnd(start)])
	if m == nil {
		return p.lineEnd(start)
	}
	ch, n := m[1][0], len(m[1])
	for i := p.lineEnd(start) + 1; i < len(p.src); i = p.lineEnd(i) + 1 {
		t := bytes.TrimLeft(p.src[i:p.lineEnd(i)], " ")
		if k := len(t) - len(bytes.TrimLeft(t, string(ch))); k >= n && len(bytes.TrimSpace(t[k:])) == 0 {
			return p.lineEnd(i)
		}
	}
	return len(p.src)
}

func (p *bp) computeSpans() {
	starts := make([]int, len(p.kids))
	prev := 0
	for i, k := range p.kids {
		lo, hi := p.extent(k)
		var start int
		switch k.(type) {
		case *ast.ThematicBreak:
			start = p.scan(prev, hrRe)
		case *ast.FencedCodeBlock:
			if lo >= 0 {
				start = p.lineStart(p.lineStart(lo) - 1)
				if p.lineStart(lo) == 0 {
					start = 0
				}
			} else {
				start = p.scan(prev, fenceOpenRe)
			}
		default:
			if lo >= 0 {
				start = p.lineStart(lo)
			} else {
				start = p.scan(prev, nil)
			}
		}
		starts[i] = start
		switch k.(type) {
		case *ast.ThematicBreak:
			prev = p.lineEnd(start)
		case *ast.FencedCodeBlock:
			prev = p.fenceEnd(start)
		default:
			prev = max(hi, start)
			if lo < 0 { // definition with no lines: step past its first line
				prev = p.lineEnd(start) + 1
			}
		}
	}
	p.spans = make([]span, len(p.kids))
	for i, s := range starts {
		stop := len(p.src)
		if i+1 < len(starts) {
			stop = starts[i+1]
		}
		p.spans[i] = span{s, s + len(trimBlank(p.src[s:stop]))}
	}
}

// trimBlank drops trailing blank lines and the final newline, keeping trailing spaces of the last line.
func trimBlank(b []byte) []byte {
	end := len(b)
	for end > 0 {
		e := end
		if b[e-1] == '\n' {
			e--
		}
		ls := bytes.LastIndexByte(b[:e], '\n') + 1
		if len(bytes.TrimSpace(b[ls:e])) > 0 {
			return b[:e]
		}
		end = ls
	}
	return b[:0]
}

func (p *bp) source(i int) *node {
	s := strings.ReplaceAll(string(p.src[p.spans[i].start:p.spans[i].end]), "\x00", "�")
	return &node{Type: "markdownSource", Content: []*node{{Type: "text", Text: &s}}}
}

func (p *bp) isToggleOpen(i int) bool {
	_, ok := p.kids[i].(*ast.HTMLBlock)
	return ok && toggleOpen.Match(p.src[p.spans[i].start:p.spans[i].end])
}

func (p *bp) isToggleClose(i int) bool {
	_, ok := p.kids[i].(*ast.HTMLBlock)
	return ok && string(p.src[p.spans[i].start:p.spans[i].end]) == "</details>"
}

// seq converts kids[lo:hi]. A block that cannot be represented becomes a markdownSource.
func (p *bp) seq(lo, hi int, top bool) ([]*node, []unit) {
	var out []*node
	var units []unit
	for i := lo; i < hi; {
		j := i
		var n *node
		if p.isToggleOpen(i) {
			depth := 0
			for k := i; k < hi; k++ {
				if p.isToggleOpen(k) {
					depth++
				} else if p.isToggleClose(k) {
					if depth--; depth == 0 {
						if t := p.toggle(i, k); t != nil {
							n, j = t, k
						}
						break
					}
				}
			}
		}
		if n == nil {
			var err error
			if n, err = p.block(p.kids[i]); err != nil {
				n = p.source(i)
			}
		}
		out = append(out, n)
		if top {
			units = append(units, unit{start: p.spans[i].start, end: p.spans[j].end})
		}
		i = j + 1
	}
	return out, units
}

func (p *bp) toggle(open, closeAt int) *node {
	m := toggleOpen.FindSubmatch(p.src[p.spans[open].start:p.spans[open].end])
	title := bytes.TrimSpace(m[1])
	sr := newReader(title, p.r.opts)
	root := sr.md.Parser().Parse(text.NewReader(title))
	var para *node
	if len(title) == 0 {
		para = &node{Type: "paragraph"}
	} else {
		first, ok := root.FirstChild().(*ast.Paragraph)
		if !ok || first.NextSibling() != nil {
			return nil
		}
		content, err := sr.inlines(first)
		if err != nil {
			return nil
		}
		para = &node{Type: "paragraph", Content: content}
	}
	body, _ := p.seq(open+1, closeAt, false)
	return &node{Type: "toggle", Content: append([]*node{para}, body...)}
}

func (p *bp) children(n ast.Node) ([]*node, error) {
	var out []*node
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b, err := p.block(c)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (p *bp) block(n ast.Node) (*node, error) {
	switch v := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return p.paragraph(n)
	case *ast.Heading:
		c, err := p.r.inlines(v)
		if err != nil {
			return nil, err
		}
		return &node{Type: "heading", Attrs: map[string]any{"level": v.Level}, Content: c}, nil
	case *ast.ThematicBreak:
		return &node{Type: "horizontalRule"}, nil
	case *ast.FencedCodeBlock:
		return p.code(v)
	case *ast.Blockquote:
		return p.quote(v)
	case *ast.List:
		return p.list(v)
	case *extast.Table:
		return p.table(v)
	}
	return nil, errSource
}

func (p *bp) paragraph(n ast.Node) (*node, error) {
	if _, ok := n.(*ast.Paragraph); ok {
		if n.Lines().Len() == 0 { // link reference definitions leave no lines
			return nil, errSource
		}
		lo, hi := p.extent(n)
		if lo >= 0 {
			first := p.src[p.lineStart(lo):hi]
			t := bytes.TrimLeft(first, " ")
			if footnoteRe.Match(first) || bytes.HasPrefix(t, []byte("$$")) ||
				(bytes.HasPrefix(t, []byte("%%")) && bytes.HasSuffix(bytes.TrimSpace(first), []byte("%%"))) {
				return nil, errSource
			}
		}
	}
	c, err := p.r.inlines(n)
	if err != nil {
		return nil, err
	}
	if len(c) == 0 { // e.g. a footnote or link reference definition: keep its source
		return nil, errSource
	}
	return &node{Type: "paragraph", Content: c}, nil
}

func (p *bp) code(v *ast.FencedCodeBlock) (*node, error) {
	lang := ""
	if v.Info != nil {
		info := strings.TrimSpace(string(v.Info.Segment.Value(p.src)))
		lang = string(v.Language(p.src))
		if info != lang {
			return nil, errSource
		}
	}
	var sb strings.Builder
	for i := 0; i < v.Lines().Len(); i++ {
		seg := v.Lines().At(i)
		sb.Write(seg.Value(p.src))
	}
	s := strings.TrimSuffix(sb.String(), "\n")
	if lang == "mindmax-meeting" {
		return meetingNode(s)
	}
	if strings.ContainsRune(s, 0) || len(lang) > 100 || strings.ContainsAny(lang, "\x00\t") {
		return nil, errSource
	}
	n := &node{Type: "codeBlock"}
	if lang != "" {
		n.Attrs = map[string]any{"language": lang}
	}
	if s != "" {
		n.Content = []*node{{Type: "text", Text: &s}}
	}
	return n, nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// meetingNode reads the `id:` line of a mindmax-meeting block; the `files:` line is derived
// data and is ignored on read.
func meetingNode(body string) (*node, error) {
	id := ""
	for _, l := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			return nil, errSource
		}
		switch k {
		case "id":
			id = strings.TrimSpace(v)
		case "files":
		default:
			return nil, errSource
		}
	}
	if !uuidRe.MatchString(id) {
		return nil, errSource
	}
	return &node{Type: "meetingBlock", Attrs: map[string]any{"meetingId": id}}, nil
}

var _ = notedoc.ValidTaskDue
