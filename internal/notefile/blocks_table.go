package notefile

import (
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// table reads a GFM table. The first row is the header. Alignment is not stored.
func (p *bp) table(v *extast.Table) (*node, error) {
	p.tables++
	out := &node{Type: "table"}
	p.r.cell = true
	defer func() { p.r.cell = false }()
	for row := v.FirstChild(); row != nil; row = row.NextSibling() {
		kind := "tableCell"
		if _, ok := row.(*extast.TableHeader); ok {
			kind = "tableHeader"
		}
		r := &node{Type: "tableRow"}
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			content, err := p.r.inlines(c)
			if err != nil {
				return nil, err
			}
			cell := &node{Type: kind}
			para := &node{Type: "paragraph"}
			for _, n := range content {
				if n.Type == cellBreak {
					cell.Content = append(cell.Content, para)
					para = &node{Type: "paragraph"}
					continue
				}
				para.Content = append(para.Content, n)
			}
			cell.Content = append(cell.Content, para)
			r.Content = append(r.Content, cell)
		}
		if len(r.Content) > maxCols {
			return nil, errSource
		}
		out.Content = append(out.Content, r)
	}
	if len(out.Content) == 0 || p.tables > 20 || len(out.Content) > 5000 {
		return nil, errSource
	}
	return out, nil
}

const maxCols = 8

var _ ast.Node
