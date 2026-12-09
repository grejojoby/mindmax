// Package export writes a person's notes as a portable archive: Markdown files in the same folder
// layout the Markdown importer reads, their attachments, and a manifest with checksums.
package export

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type node = map[string]any

// Resolver turns a `#note=<id>` target into a relative path for a link, or "" when the note is not in the export.
type Resolver func(noteID string) string

// MeetingTitle describes a meeting block; ok is false when the meeting is unknown.
type MeetingTitle func(meetingID string) (title, minutesNoteID string, ok bool)

type writer struct {
	link    Resolver
	meeting MeetingTitle
}

var escapeChars = regexp.MustCompile("[\\\\`*{}\\[\\]()#+\\-.!_>|~<]")

func escape(s string) string {
	return escapeChars.ReplaceAllString(strings.ReplaceAll(s, "&", "&amp;"), `\$0`)
}

func str(v any) string   { s, _ := v.(string); return s }
func kids(n node) []node { return nodes(n["content"]) }
func attrs(n node) node  { a, _ := n["attrs"].(node); return a }
func nodes(v any) (out []node) {
	list, _ := v.([]any)
	for _, c := range list {
		if n, ok := c.(node); ok {
			out = append(out, n)
		}
	}
	return
}

func fence(value string, minimum int) string {
	longest := 0
	for _, run := range regexp.MustCompile("`+").FindAllString(value, -1) {
		if len(run) > longest {
			longest = len(run)
		}
	}
	n := longest + 1
	if n < minimum {
		n = minimum
	}
	return strings.Repeat("`", n)
}

func markOf(n node, typ string) (node, bool) {
	list, _ := n["marks"].([]any)
	for _, m := range list {
		if mk, ok := m.(node); ok && str(mk["type"]) == typ {
			return mk, true
		}
	}
	return nil, false
}

var markOrder = []string{"link", "strike", "bold", "italic", "code"}

func (w writer) inlineNodes(list []node, depth int) string {
	if depth == len(markOrder) {
		var sb strings.Builder
		for _, n := range list {
			if str(n["type"]) == "hardBreak" {
				sb.WriteString("  \n")
			} else {
				sb.WriteString(escape(str(n["text"])))
			}
		}
		return sb.String()
	}
	typ := markOrder[depth]
	var out strings.Builder
	for i := 0; i < len(list); {
		mark, has := markOf(list[i], typ)
		end := i + 1
		for end < len(list) {
			next, nh := markOf(list[end], typ)
			if has != nh || (has && str(attrs(mark)["href"]) != str(attrs(next)["href"])) {
				break
			}
			end++
		}
		group := list[i:end]
		value := w.inlineNodes(group, depth+1)
		if has {
			switch typ {
			case "code":
				var raw strings.Builder
				for _, n := range group {
					raw.WriteString(str(n["text"]))
				}
				r := raw.String()
				f := fence(r, 1)
				pad := ""
				if strings.HasPrefix(r, "`") || strings.HasSuffix(r, "`") || (strings.HasPrefix(r, " ") && strings.HasSuffix(r, " ") && strings.TrimSpace(r) != "") {
					pad = " "
				}
				value = f + pad + r + pad + f
			case "link":
				if href := w.href(str(attrs(mark)["href"])); href != "" {
					value = "[" + value + "](<" + href + ">)"
				}
			default:
				d := map[string]string{"bold": "**", "italic": "*", "strike": "~~"}[typ]
				body := strings.TrimSpace(value)
				if body != "" {
					lead := value[:len(value)-len(strings.TrimLeft(value, " \t\n"))]
					trail := value[len(strings.TrimRight(value, " \t\n")):]
					value = lead + d + body + d + trail
				}
			}
		}
		out.WriteString(value)
		i = end
	}
	return out.String()
}

var linkEscape = regexp.MustCompile("[\\s<>\\\\()\x00-\x1f\x7f]")
var noteLink = regexp.MustCompile(`^#note=([0-9a-fA-F-]{36})$`)

// href is the destination written for a link. A link to another exported note becomes a relative path,
// one to a note not in the export becomes nothing (the text stays, the link is dropped).
func (w writer) href(h string) string {
	if m := noteLink.FindStringSubmatch(h); m != nil {
		if w.link == nil {
			return ""
		}
		return w.link(strings.ToLower(m[1]))
	}
	return linkEscape.ReplaceAllStringFunc(h, func(c string) string {
		e := url.QueryEscape(c)
		if c == "(" || c == ")" {
			e = "%" + strings.ToUpper(strconv.FormatInt(int64(c[0]), 16))
		}
		if c == " " {
			e = "%20"
		}
		return e
	})
}

func (w writer) inline(n node) string {
	t := str(n["type"])
	if t == "text" || t == "hardBreak" {
		return w.inlineNodes([]node{n}, 0)
	}
	return w.inlineNodes(kids(n), 0)
}

func plain(n node) string {
	if str(n["type"]) == "text" {
		return str(n["text"])
	}
	var sb strings.Builder
	for _, c := range kids(n) {
		sb.WriteString(plain(c))
	}
	return sb.String()
}

func taskDetails(n node) string {
	var parts []string
	if o := str(attrs(n)["owner"]); o != "" {
		parts = append(parts, "owner: "+escape(o))
	}
	if d := str(attrs(n)["due"]); d != "" {
		parts = append(parts, "due: "+d)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

func (w writer) list(n node) string {
	start := 1
	if f, ok := attrs(n)["start"].(float64); ok && f >= 1 {
		start = int(f)
	}
	typ := str(n["type"])
	var lines []string
	for i, item := range kids(n) {
		prefix := "- "
		indent := 2
		switch typ {
		case "orderedList":
			prefix = strconv.Itoa(start+i) + ". "
			indent = len(prefix)
		case "taskList":
			prefix = "- [ ] "
			if c, _ := attrs(item)["checked"].(bool); c {
				prefix = "- [x] "
			}
			indent = 2
		}
		var body strings.Builder
		for ci, child := range kids(item) {
			if ci > 0 {
				ct := str(child["type"])
				if ct == "bulletList" || ct == "orderedList" || ct == "taskList" {
					body.WriteString("\n")
				} else {
					body.WriteString("\n\n")
				}
			}
			body.WriteString(w.block(child))
			if ci == 0 && typ == "taskList" {
				body.WriteString(taskDetails(item))
			}
		}
		text := strings.ReplaceAll(body.String(), "\n", "\n"+strings.Repeat(" ", indent))
		text = regexp.MustCompile(`(?m)^ +$`).ReplaceAllString(text, "")
		lines = append(lines, prefix+text)
	}
	return strings.Join(lines, "\n")
}

func (w writer) table(n node) string {
	var rows [][]string
	for _, row := range kids(n) {
		var cells []string
		for _, cell := range kids(row) {
			var ps []string
			for _, p := range kids(cell) {
				t := w.inline(p)
				t = strings.ReplaceAll(strings.ReplaceAll(t, "  \n", "<br>"), "\n", "<br>")
				ps = append(ps, t)
			}
			cells = append(cells, strings.Join(ps, "<br>"))
			span := 1
			if f, ok := attrs(cell)["colspan"].(float64); ok && f >= 1 && f <= 8 {
				span = int(f)
			}
			for s := 1; s < span; s++ {
				cells = append(cells, "")
			}
		}
		rows = append(rows, cells)
	}
	width := 1
	for _, r := range rows {
		if len(r) > width {
			width = len(r)
		}
	}
	line := func(r []string) string {
		cells := make([]string, width)
		for i := range cells {
			if i < len(r) {
				cells[i] = r[i]
			}
		}
		return strings.TrimRight(regexp.MustCompile(` +\|`).ReplaceAllString("| "+strings.Join(cells, " | ")+" |", " |"), " ")
	}
	if len(rows) == 0 {
		rows = [][]string{nil}
	}
	out := []string{line(rows[0]), "| " + strings.TrimSuffix(strings.Repeat("--- | ", width), " ")}
	for _, r := range rows[1:] {
		out = append(out, line(r))
	}
	return strings.Join(out, "\n")
}

func (w writer) block(n node) string {
	switch str(n["type"]) {
	case "paragraph":
		return w.inline(n)
	case "heading":
		level := 1
		if f, ok := attrs(n)["level"].(float64); ok && f >= 1 && f <= 6 {
			level = int(f)
		}
		return strings.Repeat("#", level) + " " + w.inline(n)
	case "bulletList", "orderedList", "taskList":
		return w.list(n)
	case "blockquote":
		var parts []string
		for _, c := range kids(n) {
			parts = append(parts, w.block(c))
		}
		lines := strings.Split(strings.Join(parts, "\n\n"), "\n")
		for i, l := range lines {
			if l == "" {
				lines[i] = ">"
			} else {
				lines[i] = "> " + l
			}
		}
		return strings.Join(lines, "\n")
	case "callout":
		marker := map[string]string{"note": "NOTE", "tip": "TIP", "warning": "WARNING", "risk": "CAUTION"}[str(attrs(n)["kind"])]
		if marker == "" {
			marker = "NOTE"
		}
		var parts []string
		for _, c := range kids(n) {
			parts = append(parts, w.block(c))
		}
		lines := []string{"[!" + marker + "]"}
		if len(parts) > 0 {
			lines = append(lines, strings.Split(strings.Join(parts, "\n\n"), "\n")...)
		}
		for i, l := range lines {
			if l == "" {
				lines[i] = ">"
			} else {
				lines[i] = "> " + l
			}
		}
		return strings.Join(lines, "\n")
	case "decision":
		label := map[string]string{"decision": "Decision", "conditional": "Conditional decision", "rejected": "Rejected decision", "proposal": "Proposal", "open": "Open question"}[str(attrs(n)["kind"])]
		if label == "" {
			label = "Decision"
		}
		if d := str(attrs(n)["date"]); d != "" {
			label += " (" + d + ")"
		}
		lead := "**" + label + ":**"
		if t := w.inline(n); t != "" {
			lead += " " + t
		}
		lines := []string{lead}
		if c := str(attrs(n)["condition"]); c != "" {
			lines = append(lines, "On condition: "+escape(c))
		}
		if r := str(attrs(n)["replaces"]); r != "" {
			lines = append(lines, "Replaces: "+escape(r))
		}
		return strings.Join(lines, "  \n")
	case "horizontalRule":
		return "---"
	case "table":
		return w.table(n)
	case "meetingBlock":
		title, minutes, ok := "", "", false
		if w.meeting != nil {
			title, minutes, ok = w.meeting(str(attrs(n)["meetingId"]))
		}
		if !ok {
			title = "Meeting"
		}
		out := "Meeting: " + escape(title)
		if minutes != "" && w.link != nil {
			if p := w.link(minutes); p != "" {
				out += " — [minutes](<" + p + ">)"
			}
		}
		return out
	case "codeBlock":
		v := plain(n)
		f := fence(v, 3)
		lang := regexp.MustCompile(`[^\w+#.-]`).ReplaceAllString(str(attrs(n)["language"]), "")
		nl := "\n"
		if strings.HasSuffix(v, "\n") {
			nl = ""
		}
		return f + lang + "\n" + v + nl + f
	case "text", "hardBreak":
		return w.inline(n)
	}
	var parts []string
	for _, c := range kids(n) {
		parts = append(parts, w.block(c))
	}
	return strings.Join(parts, "\n\n")
}

// Markdown renders a note document. Links to other notes go through link; meeting blocks through meeting.
func Markdown(doc node, link Resolver, meeting MeetingTitle) string {
	return writer{link: link, meeting: meeting}.block(doc)
}
