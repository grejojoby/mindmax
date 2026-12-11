package notefile

import (
	"regexp"
	"strings"

	"github.com/grejojoby/mindmax/internal/notedoc"
	"github.com/yuin/goldmark/ast"
)

var (
	markerRe   = regexp.MustCompile(`^\[!([A-Za-z]+)\]([+-]?)(?:[ \t]+(.*))?$`)
	condLineRe = regexp.MustCompile(`^(?:\[(?:condition|replaces):: (?:[^\]\\]|\\.)*\])(?: \[(?:condition|replaces):: (?:[^\]\\]|\\.)*\])?$`)
	fieldRe    = regexp.MustCompile(`\[(owner|due|condition|replaces):: ((?:[^\]\\]|\\.)*)\]`)
)

var calloutKinds = map[string]string{"NOTE": "note", "TIP": "tip", "WARNING": "warning", "IMPORTANT": "warning", "CAUTION": "risk"}
var decisionKinds = map[string]string{"DECISION": "decision", "CONDITIONAL": "conditional", "REJECTED": "rejected", "PROPOSAL": "proposal", "QUESTION": "open"}

// trimEdges trims leading and/or trailing spaces of the first/last text node.
func trimEdges(c []*node, start, end bool) []*node {
	if start {
		for len(c) > 0 && c[0].Type == "text" {
			s := strings.TrimLeft(*c[0].Text, " \t")
			if s != "" {
				c[0] = &node{Type: "text", Text: &s, Marks: c[0].Marks}
				break
			}
			c = c[1:]
		}
	}
	if end {
		for len(c) > 0 && c[len(c)-1].Type == "text" {
			k := len(c) - 1
			s := strings.TrimRight(*c[k].Text, " \t")
			if s != "" {
				c[k] = &node{Type: "text", Text: &s, Marks: c[k].Marks}
				break
			}
			c = c[:k]
		}
	}
	return c
}

// lineSpan returns the source range of line i of a leaf block.
func lineSpan(n ast.Node, i int) (int, int) {
	s := n.Lines().At(i)
	return s.Start, s.Stop
}

func (p *bp) quote(v *ast.Blockquote) (*node, error) {
	if p.depth == 0 {
		if para, ok := v.FirstChild().(*ast.Paragraph); ok && para.Lines().Len() > 0 {
			lo, hi := lineSpan(para, 0)
			if m := markerRe.FindStringSubmatch(strings.TrimRight(string(p.src[lo:hi]), " \t\r\n")); m != nil {
				kind := strings.ToUpper(m[1])
				if k, ok := calloutKinds[kind]; ok && m[3] == "" {
					return p.callout(v, para, k, lo, hi)
				}
				if k, ok := decisionKinds[kind]; ok && m[2] == "" {
					if n, err := p.decision(v, para, k, m[3], lo, hi); err == nil {
						return n, nil
					}
					return nil, errSource
				}
			}
		}
	}
	p.depth++
	defer func() { p.depth-- }()
	c, err := p.children(v)
	if err != nil || len(c) == 0 {
		return nil, errSource
	}
	return &node{Type: "blockquote", Content: c}, nil
}

func (p *bp) callout(v *ast.Blockquote, para *ast.Paragraph, kind string, lo, hi int) (*node, error) {
	content, err := p.r.inlines(para, skip{lo, hi})
	if err != nil {
		return nil, err
	}
	first := &node{Type: "paragraph", Content: trimEdges(content, true, false)}
	out := []*node{first}
	p.depth++
	defer func() { p.depth-- }()
	for c := para.NextSibling(); c != nil; c = c.NextSibling() {
		b, err := p.block(c)
		if err != nil {
			return nil, err
		}
		if b.Type != "paragraph" && b.Type != "bulletList" && b.Type != "orderedList" && b.Type != "taskList" {
			return nil, errSource
		}
		out = append(out, b)
	}
	if v.FirstChild() != para {
		return nil, errSource
	}
	return &node{Type: "callout", Attrs: map[string]any{"kind": kind}, Content: out}, nil
}

func (p *bp) decision(v *ast.Blockquote, para *ast.Paragraph, kind, rest string, lo, hi int) (*node, error) {
	if para.NextSibling() != nil {
		return nil, errSource
	}
	attrs := map[string]any{"kind": kind}
	if rest != "" {
		if !notedoc.ValidTaskDue(rest) {
			return nil, errSource
		}
		attrs["date"] = rest
	}
	skips := []skip{{lo, hi}}
	nl := para.Lines().Len()
	if nl > 1 {
		flo, fhi := lineSpan(para, nl-1)
		line := strings.TrimRight(string(p.src[flo:fhi]), " \t\r\n")
		if condLineRe.MatchString(line) {
			for _, m := range fieldRe.FindAllStringSubmatch(line, -1) {
				val := unescapeText(m[2])
				if _, dup := attrs[m[1]]; dup || (m[1] == "condition" && !validText(val, 1)) || (m[1] == "replaces" && !validText(val, 0)) {
					return nil, errSource
				}
				attrs[m[1]] = val
			}
			skips = append(skips, skip{flo, fhi})
		}
	}
	content, err := p.r.inlines(para, skips...)
	if err != nil {
		return nil, err
	}
	return &node{Type: "decision", Attrs: attrs, Content: trimEdges(content, true, true)}, nil
}

func validText(s string, min int) bool {
	n := len([]rune(s))
	return n >= min && n <= 500 && !strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r == 127 })
}
