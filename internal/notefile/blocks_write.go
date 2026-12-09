package notefile

import (
	"strconv"
	"strings"
)

var calloutNames = map[string]string{"note": "NOTE", "tip": "TIP", "warning": "WARNING", "risk": "CAUTION"}
var decisionNames = map[string]string{"decision": "DECISION", "conditional": "CONDITIONAL", "rejected": "REJECTED", "proposal": "PROPOSAL", "open": "QUESTION"}

type bw struct{ opts *Options }

func attrStr(n *node, k string) string { s, _ := n.Attrs[k].(string); return s }
func attrInt(n *node, k string, def int) int {
	switch v := n.Attrs[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

func prefixLines(s, first, rest string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		p := rest
		if i == 0 {
			p = first
		}
		if l == "" {
			lines[i] = strings.TrimRight(p, " ")
		} else {
			lines[i] = p + l
		}
	}
	return strings.Join(lines, "\n")
}

func isEmptyPara(n *node) bool { return n.Type == "paragraph" && len(n.Content) == 0 }

// blocks writes a sequence of blocks separated by one blank line; empty paragraphs are dropped.
func (w *bw) blocks(in []*node) string {
	var parts []string
	for _, n := range in {
		if isEmptyPara(n) {
			continue
		}
		parts = append(parts, w.block(n))
	}
	return strings.Join(parts, "\n\n")
}

func (w *bw) block(n *node) string {
	switch n.Type {
	case "paragraph":
		return writeInline(n.Content, w.opts, false)
	case "heading":
		h := strings.Repeat("#", attrInt(n, "level", 1))
		if len(n.Content) == 0 {
			return h
		}
		return h + " " + writeInline(n.Content, w.opts, false)
	case "horizontalRule":
		return "---"
	case "markdownSource":
		if len(n.Content) == 0 {
			return ""
		}
		return *n.Content[0].Text
	case "codeBlock":
		return codeFence(n)
	case "bulletList", "orderedList", "taskList":
		return w.list(n)
	case "blockquote":
		return prefixLines(w.blocks(n.Content), "> ", "> ")
	case "callout":
		return prefixLines("[!"+calloutNames[attrStr(n, "kind")]+"]\n"+w.blocks(n.Content), "> ", "> ")
	case "decision":
		return w.decision(n)
	case "toggle":
		title := ""
		if len(n.Content) > 0 {
			title = writeInline(n.Content[0].Content, w.opts, true)
			title = strings.ReplaceAll(title, "\n", " ")
		}
		s := "<details>\n<summary>" + title + "</summary>"
		if body := w.blocks(n.Content[1:]); body != "" {
			s += "\n\n" + body
		}
		return s + "\n\n</details>"
	case "table":
		return w.table(n)
	case "meetingBlock":
		s := "```mindmax-meeting\nid: " + attrStr(n, "meetingId") + "\n"
		if w.opts.MeetingFiles != nil {
			if f := w.opts.MeetingFiles(attrStr(n, "meetingId")); f != "" {
				s += "files: " + f + "\n"
			}
		}
		return s + "```"
	}
	return ""
}

func codeFence(n *node) string {
	text := ""
	if len(n.Content) > 0 {
		text = *n.Content[0].Text
	}
	longest, cur := 0, 0
	for _, r := range text {
		if r == '`' {
			if cur++; cur > longest {
				longest = cur
			}
		} else {
			cur = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	s := fence + attrStr(n, "language") + "\n"
	if text != "" {
		s += text + "\n"
	}
	return s + fence
}

func (w *bw) list(n *node) string {
	var items []string
	num := attrInt(n, "start", 1)
	for _, it := range n.Content {
		marker := "- "
		switch n.Type {
		case "orderedList":
			marker = strconv.Itoa(num) + ". "
			num++
		case "taskList":
			marker = "- [ ] "
			if it.Attrs["checked"] == true {
				marker = "- [x] "
			}
		}
		items = append(items, w.item(it, marker, n.Type == "taskList"))
	}
	return strings.Join(items, "\n")
}

func escField(s string) string {
	return strings.NewReplacer(`\`, `\\`, `]`, `\]`).Replace(s)
}

func (w *bw) item(it *node, marker string, task bool) string {
	var first string
	var rest []*node
	if len(it.Content) > 0 {
		first = writeInline(it.Content[0].Content, w.opts, false)
		rest = it.Content[1:]
	}
	if task {
		if o := attrStr(it, "owner"); o != "" {
			first += " [owner:: " + escField(o) + "]"
		}
		if d := attrStr(it, "due"); d != "" {
			first += " [due:: " + d + "]"
		}
		first = strings.TrimPrefix(first, " ")
	}
	var sb strings.Builder
	sb.WriteString(first)
	for _, c := range rest {
		if isEmptyPara(c) {
			continue
		}
		sep := "\n\n"
		if c.Type == "bulletList" || c.Type == "orderedList" || c.Type == "taskList" {
			sep = "\n"
		}
		sb.WriteString(sep + w.block(c))
	}
	return prefixLines(sb.String(), marker, strings.Repeat(" ", len(marker)))
}

func (w *bw) decision(n *node) string {
	head := "[!" + decisionNames[attrStr(n, "kind")] + "]"
	if d := attrStr(n, "date"); d != "" {
		head += " " + d
	}
	s := head + "\n" + writeInline(n.Content, w.opts, false)
	var f []string
	if c := attrStr(n, "condition"); c != "" {
		f = append(f, "[condition:: "+escField(c)+"]")
	}
	if r := attrStr(n, "replaces"); r != "" {
		f = append(f, "[replaces:: "+escField(r)+"]")
	}
	if len(f) > 0 {
		s += "\n" + strings.Join(f, " ")
	}
	return prefixLines(s, "> ", "> ")
}

func (w *bw) table(n *node) string {
	var lines []string
	for ri, row := range n.Content {
		cells := make([]string, 0, len(row.Content))
		for _, c := range row.Content {
			var ps []string
			for _, p := range c.Content {
				ps = append(ps, strings.ReplaceAll(writeInline(p.Content, w.opts, true), "\n", " "))
			}
			cells = append(cells, strings.Join(ps, "<br>"))
			// A merged cell keeps later columns aligned by padding with empty cells.
			for k := 1; k < attrInt(c, "colspan", 1); k++ {
				cells = append(cells, "")
			}
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
		if ri == 0 {
			sep := make([]string, len(cells))
			for i := range sep {
				sep[i] = "---"
			}
			lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
		}
	}
	return strings.Join(lines, "\n")
}
