package notefile

import (
	"regexp"

	"github.com/grejojoby/mindmax/internal/notedoc"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

var taskTailRe = regexp.MustCompile(`(?:[ \t]*\[(?:owner|due):: (?:[^\]\\]|\\.)*\]){1,2}[ \t]*$`)

func isTaskItem(li ast.Node) bool {
	c := li.FirstChild()
	if c == nil {
		return false
	}
	_, ok := c.FirstChild().(*extast.TaskCheckBox)
	return ok
}

func (p *bp) list(v *ast.List) (*node, error) {
	tasks, n := 0, 0
	for li := v.FirstChild(); li != nil; li = li.NextSibling() {
		n++
		if isTaskItem(li) {
			tasks++
		}
	}
	if tasks != 0 && tasks != n {
		return nil, errSource
	}
	p.depth++
	defer func() { p.depth-- }()
	typ := "bulletList"
	var attrs map[string]any
	switch {
	case tasks > 0:
		typ = "taskList"
	case v.IsOrdered():
		typ = "orderedList"
		if v.Start != 1 {
			attrs = map[string]any{"start": v.Start}
		}
	}
	out := &node{Type: typ, Attrs: attrs}
	for li := v.FirstChild(); li != nil; li = li.NextSibling() {
		item, err := p.item(li, tasks > 0)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, item)
	}
	return out, nil
}

func (p *bp) item(li ast.Node, task bool) (*node, error) {
	out := &node{Type: "listItem"}
	if task {
		out = &node{Type: "taskItem", Attrs: map[string]any{"checked": false}}
	}
	first := li.FirstChild()
	if first == nil {
		return nil, errSource
	}
	switch first.(type) {
	case *ast.Paragraph, *ast.TextBlock:
	default:
		return nil, errSource
	}
	var skips []skip
	if task {
		cb := first.FirstChild().(*extast.TaskCheckBox)
		out.Attrs["checked"] = cb.IsChecked
		if first.Lines().Len() > 0 {
			lo, hi := lineSpan(first, 0)
			line := string(p.src[lo:hi])
			if loc := taskTailRe.FindStringIndex(line); loc != nil {
				vals := map[string]string{}
				ok := true
				for _, m := range fieldRe.FindAllStringSubmatch(line[loc[0]:], -1) {
					val := unescapeText(m[2])
					if _, dup := vals[m[1]]; dup || (m[1] == "owner" && !notedoc.ValidTaskOwner(val)) || (m[1] == "due" && !notedoc.ValidTaskDue(val)) {
						ok = false
					}
					vals[m[1]] = val
				}
				if ok {
					for k, val := range vals {
						out.Attrs[k] = val
					}
					skips = append(skips, skip{lo + loc[0], hi})
				}
			}
		}
	}
	content, err := p.r.inlines(first, skips...)
	if err != nil {
		return nil, err
	}
	content = trimEdges(content, false, len(skips) > 0)
	out.Content = []*node{{Type: "paragraph", Content: content}}
	for c := first.NextSibling(); c != nil; c = c.NextSibling() {
		b, err := p.block(c)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, b)
	}
	return out, nil
}
