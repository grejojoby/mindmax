// Package markdown converts Markdown (CommonMark, GFM tables/task lists/strikethrough and a
// documented subset of Obsidian syntax) into Mindmax note documents. The output is always
// checked with the server's own document validator, so imported content is accepted by the
// same rules as saved notes. Nothing is fetched and no HTML is rendered or kept.
package markdown

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Resolver maps links found in a file to imported notes and attachments. Target is a decoded
// relative path (without fragment) or, for wikilinks, the page name.
type Resolver interface {
	Note(target string, wiki bool) (noteID string, ok bool)
	Asset(target string) (key string, ok bool)
}

// NoLinks resolves nothing: every internal link is reported as unresolved.
type NoLinks struct{}

func (NoLinks) Note(string, bool) (string, bool) { return "", false }
func (NoLinks) Asset(string) (string, bool)      { return "", false }

type Warning struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

type Result struct {
	Title string          `json:"title"`
	Doc   json.RawMessage `json:"doc"`
	// Version is the note schema version the document needs (1, or 2 with tables).
	Version  int       `json:"version"`
	Assets   []string  `json:"assets,omitempty"` // keys returned by Resolver.Asset, in order, unique
	Links    []string  `json:"links,omitempty"`  // note IDs this note links to, unique
	Warnings []Warning `json:"warnings,omitempty"`
}

type Options struct {
	// FileName is the base name without directory, used for the title when the file has none.
	FileName string
	Resolver Resolver
	// NewID returns a UUID for block IDs; nil uses random v4 UUIDs. Tests inject a counter.
	NewID func() string
}

var ErrTooLarge = errors.New("document is too large to import as one note")

// InternalLink is the documented href form for a link to another imported note. The editor does
// not navigate it yet; it keeps the target note ID so links survive and can be wired later.
func InternalLink(id string) string { return "#note=" + id }

type node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []*node        `json:"content,omitempty"`
	Text    *string        `json:"text,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
}
type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

type converter struct {
	src      []byte
	opts     Options
	res      Resolver
	out      *Result
	assets   map[string]bool
	links    map[string]bool
	warned   map[string]bool
	headings int
	depth    int // block nesting while converting quotes and list items; callouts only form at depth 0
}

// Convert turns one Markdown file into a note document.
func Convert(src []byte, opts Options) (*Result, error) {
	if opts.Resolver == nil {
		opts.Resolver = NoLinks{}
	}
	if opts.NewID == nil {
		opts.NewID = uuid
	}
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	body, fmTitle, fmRest := splitFrontMatter(src)
	c := &converter{src: body, opts: opts, res: opts.Resolver, out: &Result{}, assets: map[string]bool{}, links: map[string]bool{}, warned: map[string]bool{}}
	md := goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList, extension.Linkify))
	root := md.Parser().Parse(text.NewReader(body))
	blocks := c.blocks(root)

	title := fmTitle
	if title == "" && len(blocks) > 0 && blocks[0].Type == "heading" && blocks[0].Attrs["level"] == 1 {
		title = plainText(blocks[0])
		blocks = blocks[1:]
	}
	if title == "" {
		title = strings.TrimSuffix(opts.FileName, path.Ext(opts.FileName))
	}
	if fmRest != "" {
		blocks = append(blocks, c.heading(3, "Imported front matter"), c.code("yaml", fmRest))
		c.warn("front-matter", "Unrecognized front matter is kept at the end of the note.")
	}
	if len(blocks) == 0 {
		blocks = []*node{c.paragraph(nil)}
	}
	c.out.Title = cleanTitle(title)
	raw, err := json.Marshal(&node{Type: "doc", Content: blocks})
	if err != nil {
		return nil, err
	}
	version, err := notes.ValidateDocument(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: converted content was not accepted (%v)", ErrTooLarge, err)
	}
	c.out.Doc, c.out.Version = raw, version
	return c.out, nil
}

func cleanTitle(t string) string {
	t = strings.Join(strings.Fields(t), " ")
	runes := []rune(t)
	if len(runes) > 200 {
		t = string(runes[:200])
	}
	if t == "" {
		return "Untitled"
	}
	return t
}

func (c *converter) warn(kind, detail string) {
	key := kind + "\x00" + detail
	if c.warned[key] {
		return
	}
	c.warned[key] = true
	c.out.Warnings = append(c.out.Warnings, Warning{Kind: kind, Detail: detail})
}

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ---- front matter -------------------------------------------------------------------------

var titleLine = regexp.MustCompile(`^title:\s*(.*?)\s*$`)

// splitFrontMatter removes a leading --- block. It returns the body, a simple scalar title, and
// the remaining front matter text (everything except the title line) to preserve.
func splitFrontMatter(src []byte) (body []byte, title, rest string) {
	if !bytes.HasPrefix(src, []byte("---\n")) {
		return src, "", ""
	}
	end := bytes.Index(src[4:], []byte("\n---\n"))
	closeLen := 5
	if end < 0 && bytes.HasSuffix(src[4:], []byte("\n---")) {
		end, closeLen = len(src[4:])-4, 4
	}
	if end < 0 {
		return src, "", ""
	}
	front := string(src[4 : 4+end])
	if 4+end+closeLen > len(src) {
		return nil, "", ""
	}
	body = src[4+end+closeLen:]
	var keep []string
	for line := range strings.SplitSeq(front, "\n") {
		if m := titleLine.FindStringSubmatch(line); m != nil && title == "" && !strings.ContainsAny(m[1], "[{|>&*!") && m[1] != "" {
			title = strings.Trim(m[1], `"'`)
			continue
		}
		keep = append(keep, line)
	}
	rest = strings.TrimSpace(strings.Join(keep, "\n"))
	return body, title, rest
}

// ---- block conversion ---------------------------------------------------------------------

func (c *converter) id() string { return c.opts.NewID() }

func (c *converter) paragraph(inline []*node) *node {
	return &node{Type: "paragraph", Attrs: map[string]any{"id": c.id()}, Content: inline}
}

func (c *converter) heading(level int, s string) *node {
	return &node{Type: "heading", Attrs: map[string]any{"id": c.id(), "level": level}, Content: []*node{textNode(s, nil)}}
}

func (c *converter) code(lang, s string) *node {
	n := &node{Type: "codeBlock", Attrs: map[string]any{"id": c.id(), "language": nil}}
	if lang = safeLanguage(lang); lang != "" {
		n.Attrs["language"] = lang
	}
	s = strings.ReplaceAll(strings.TrimRight(s, "\n"), "\x00", "")
	if s != "" {
		n.Content = []*node{{Type: "text", Text: &s}}
	}
	return n
}

func safeLanguage(l string) string {
	l = strings.TrimSpace(l)
	if len(l) > 100 || strings.ContainsFunc(l, unicode.IsControl) {
		return ""
	}
	return l
}

func textNode(s string, marks []mark) *node {
	s = strings.ReplaceAll(s, "\x00", "")
	return &node{Type: "text", Text: &s, Marks: marks}
}

func (c *converter) blocks(parent ast.Node) []*node {
	var out []*node
	for ch := parent.FirstChild(); ch != nil; ch = ch.NextSibling() {
		out = append(out, c.block(ch)...)
	}
	return out
}

func (c *converter) block(n ast.Node) []*node {
	switch v := n.(type) {
	case *ast.Heading:
		level := v.Level
		if level > 3 {
			level = 3
			c.warn("heading-level", "Headings deeper than level 3 were imported as level 3.")
		}
		return []*node{{Type: "heading", Attrs: map[string]any{"id": c.id(), "level": level}, Content: c.inlines(v, nil)}}
	case *ast.Paragraph, *ast.TextBlock:
		return []*node{c.paragraph(c.inlines(v, nil))}
	case *ast.Blockquote:
		top := c.depth == 0
		c.depth++
		inner := c.blocks(v)
		c.depth--
		if len(inner) == 0 {
			inner = []*node{c.paragraph(nil)}
		}
		if top {
			if callout := c.callout(inner); callout != nil {
				return []*node{callout}
			}
		}
		return []*node{{Type: "blockquote", Attrs: map[string]any{"id": c.id()}, Content: inner}}
	case *ast.FencedCodeBlock:
		return []*node{c.code(string(v.Language(c.src)), c.lines(v))}
	case *ast.CodeBlock:
		return []*node{c.code("", c.lines(v))}
	case *ast.ThematicBreak:
		return []*node{{Type: "horizontalRule", Attrs: map[string]any{"id": c.id()}}}
	case *ast.HTMLBlock:
		c.warn("html", "Raw HTML is not rendered; it was kept as a code block.")
		return []*node{c.code("html", c.lines(v))}
	case *ast.List:
		return []*node{c.list(v)}
	case *extast.Table:
		return c.table(v)
	}
	c.warn("unsupported-block", fmt.Sprintf("A %s block was not imported as structure.", n.Kind()))
	return []*node{c.paragraph(c.inlines(n, nil))}
}

var admonition = regexp.MustCompile(`(?i)^\[!(NOTE|TIP|WARNING|CAUTION|IMPORTANT)\][ \t]*`)

// callout turns a quote that starts with a GitHub-style marker into a callout. [!CAUTION] is a risk and
// [!IMPORTANT] a warning. An unknown marker is not matched, and a quote holding anything but paragraphs and
// lists stays a quote (with a warning), so nothing is flattened silently.
func (c *converter) callout(inner []*node) *node {
	first := inner[0]
	if first.Type != "paragraph" || len(first.Content) == 0 || first.Content[0].Type != "text" || first.Content[0].Text == nil || len(first.Content[0].Marks) > 0 {
		return nil
	}
	m := admonition.FindStringSubmatch(*first.Content[0].Text)
	if m == nil {
		return nil
	}
	for _, b := range inner {
		switch b.Type {
		case "paragraph", "bulletList", "orderedList", "taskList":
		default:
			c.warn("callout-content", "A quote with a callout marker holds more than paragraphs and lists, so it was kept as a quote.")
			return nil
		}
	}
	kind := map[string]string{"NOTE": "note", "TIP": "tip", "WARNING": "warning", "CAUTION": "risk", "IMPORTANT": "warning"}[strings.ToUpper(m[1])]
	rest := first.Content[1:]
	var content []*node
	if t := (*first.Content[0].Text)[len(m[0]):]; t != "" {
		content = append(content, textNode(t, nil))
	} else if len(rest) > 0 && rest[0].Type == "hardBreak" {
		rest = rest[1:]
	}
	first.Content = append(content, rest...)
	return &node{Type: "callout", Attrs: map[string]any{"id": c.id(), "kind": kind}, Content: inner}
}

func (c *converter) lines(n ast.Node) string {
	var b strings.Builder
	ls := n.Lines()
	for i := 0; i < ls.Len(); i++ {
		seg := ls.At(i)
		b.Write(seg.Value(c.src))
	}
	return b.String()
}

func (c *converter) list(l *ast.List) *node {
	tasks := true
	for it := l.FirstChild(); it != nil; it = it.NextSibling() {
		if !startsWithCheckbox(it) {
			tasks = false
		}
	}
	kind, item := "bulletList", "listItem"
	attrs := map[string]any{"id": c.id()}
	if tasks && l.FirstChild() != nil {
		kind, item = "taskList", "taskItem"
	} else if l.IsOrdered() {
		kind = "orderedList"
		if l.Start > 1 && l.Start < 2147483647 {
			attrs["start"] = l.Start
		}
	}
	out := &node{Type: kind, Attrs: attrs}
	for it := l.FirstChild(); it != nil; it = it.NextSibling() {
		li := &node{Type: item, Attrs: map[string]any{"id": c.id()}}
		if item == "taskItem" {
			li.Attrs["checked"] = checkboxChecked(it)
		}
		c.depth++
		children := c.blocks(it)
		c.depth--
		if item == "listItem" {
			children = c.markCheckboxes(it, children)
		}
		if len(children) == 0 || children[0].Type != "paragraph" {
			children = append([]*node{c.paragraph(nil)}, children...)
		}
		li.Content = children
		out.Content = append(out.Content, li)
	}
	if len(out.Content) == 0 {
		out.Content = []*node{{Type: item, Attrs: map[string]any{"id": c.id()}, Content: []*node{c.paragraph(nil)}}}
		if item == "taskItem" {
			out.Content[0].Attrs["checked"] = false
		}
	}
	return out
}

func firstCheckbox(item ast.Node) *extast.TaskCheckBox {
	if tb := item.FirstChild(); tb != nil {
		if cb, ok := tb.FirstChild().(*extast.TaskCheckBox); ok {
			return cb
		}
	}
	return nil
}
func startsWithCheckbox(item ast.Node) bool { return firstCheckbox(item) != nil }
func checkboxChecked(item ast.Node) bool {
	cb := firstCheckbox(item)
	return cb != nil && cb.IsChecked
}

// markCheckboxes keeps a checkbox visible as text when only some items of a list are tasks.
func (c *converter) markCheckboxes(item ast.Node, children []*node) []*node {
	cb := firstCheckbox(item)
	if cb == nil || len(children) == 0 || children[0].Type != "paragraph" {
		return children
	}
	prefix := "[ ] "
	if cb.IsChecked {
		prefix = "[x] "
	}
	children[0].Content = append([]*node{textNode(prefix, nil)}, children[0].Content...)
	return children
}

func (c *converter) table(t *extast.Table) []*node {
	var rows [][]ast.Node
	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		var cells []ast.Node
		for cell := r.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, cell)
		}
		rows = append(rows, cells)
	}
	width := 0
	for _, r := range rows {
		if len(r) > width {
			width = len(r)
		}
	}
	if width > 8 || len(rows) > 5000 || width == 0 {
		c.warn("table-too-large", "A table with more than 8 columns or 5000 rows was kept as plain text rows.")
		var b strings.Builder
		for _, r := range rows {
			parts := make([]string, len(r))
			for i, cell := range r {
				parts[i] = plainInline(c, cell)
			}
			b.WriteString(strings.Join(parts, " | ") + "\n")
		}
		return []*node{c.code("", b.String())}
	}
	tbl := &node{Type: "table"}
	for i, r := range rows {
		row := &node{Type: "tableRow"}
		for col := 0; col < width; col++ {
			kind := "tableCell"
			if i == 0 {
				kind = "tableHeader"
			}
			var inline []*node
			if col < len(r) {
				inline = c.inlines(r[col], nil)
			}
			row.Content = append(row.Content, &node{Type: kind, Content: []*node{c.paragraph(inline)}})
		}
		tbl.Content = append(tbl.Content, row)
	}
	return []*node{tbl}
}

func plainInline(c *converter, n ast.Node) string {
	var b strings.Builder
	for _, in := range c.inlines(n, nil) {
		if in.Text != nil {
			b.WriteString(*in.Text)
		}
	}
	return b.String()
}

func plainText(n *node) string {
	var b strings.Builder
	var walk func(*node)
	walk = func(x *node) {
		if x.Text != nil {
			b.WriteString(*x.Text)
		}
		for _, ch := range x.Content {
			walk(ch)
		}
	}
	walk(n)
	return b.String()
}

// ---- inline conversion --------------------------------------------------------------------

var wikilink = regexp.MustCompile(`(!?)\[\[([^\[\]\n]+?)\]\]`)

func (c *converter) inlines(parent ast.Node, marks []mark) []*node {
	var raw []*node
	for ch := parent.FirstChild(); ch != nil; ch = ch.NextSibling() {
		raw = append(raw, c.inline(ch, marks)...)
	}
	return c.finishInline(raw)
}

// finishInline merges adjacent text with identical marks and then resolves wikilinks, which the
// Markdown parser splits across several text nodes.
func (c *converter) finishInline(in []*node) []*node {
	var merged []*node
	for _, n := range in {
		if n.Type == "text" && n.Text != nil && *n.Text == "" {
			continue
		}
		if k := len(merged) - 1; k >= 0 && n.Type == "text" && merged[k].Type == "text" && sameMarks(merged[k].Marks, n.Marks) {
			s := *merged[k].Text + *n.Text
			merged[k] = &node{Type: "text", Text: &s, Marks: n.Marks}
			continue
		}
		merged = append(merged, n)
	}
	var out []*node
	for _, n := range merged {
		if n.Type != "text" || hasMark(n.Marks, "code") || hasMark(n.Marks, "link") || !strings.Contains(*n.Text, "[[") {
			out = append(out, n)
			continue
		}
		out = append(out, c.wikilinks(*n.Text, n.Marks)...)
	}
	return out
}

func sameMarks(a, b []mark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || fmt.Sprint(a[i].Attrs) != fmt.Sprint(b[i].Attrs) {
			return false
		}
	}
	return true
}
func hasMark(ms []mark, t string) bool {
	for _, m := range ms {
		if m.Type == t {
			return true
		}
	}
	return false
}

func (c *converter) wikilinks(s string, marks []mark) []*node {
	var out []*node
	last := 0
	for _, loc := range wikilink.FindAllStringSubmatchIndex(s, -1) {
		if loc[0] > last {
			out = append(out, textNode(s[last:loc[0]], marks))
		}
		embed := s[loc[2]:loc[3]] == "!"
		target, label := splitWiki(s[loc[4]:loc[5]])
		out = append(out, c.wikiNode(embed, target, label, marks)...)
		last = loc[1]
	}
	if last < len(s) {
		out = append(out, textNode(s[last:], marks))
	}
	return out
}

// splitWiki separates [[Page#Heading|label]] into the page and the visible label.
func splitWiki(inner string) (target, label string) {
	target = inner
	if before, after, found := strings.Cut(inner, "|"); found {
		target, label = before, strings.TrimSpace(after)
	}
	target = strings.TrimSpace(target)
	if i := strings.IndexAny(target, "#^"); i >= 0 {
		if label == "" {
			label = strings.TrimSpace(target)
		}
		target = strings.TrimSpace(target[:i])
	}
	if label == "" {
		label = target
	}
	return target, label
}

func (c *converter) wikiNode(embed bool, target, label string, marks []mark) []*node {
	if target == "" { // [[#Heading]] refers to this note
		c.warn("heading-link", "Links to a heading in the same note are kept as text.")
		return []*node{textNode(label, marks)}
	}
	if embed {
		if key, ok := c.res.Asset(target); ok {
			c.addAsset(key)
			c.warn("embed", "Embedded files are attached to the note instead of shown inline.")
			return []*node{textNode("[Attachment: "+label+"]", marks)}
		}
		if id, ok := c.res.Note(target, true); ok {
			c.addLink(id)
			c.warn("note-embed", "An embedded note became a link.")
			return []*node{linkNode(label, InternalLink(id), marks)}
		}
		c.warn("unresolved-embed", target)
		return []*node{textNode("[Missing: "+label+"]", marks)}
	}
	if id, ok := c.res.Note(target, true); ok {
		c.addLink(id)
		return []*node{linkNode(label, InternalLink(id), marks)}
	}
	c.warn("unresolved-link", target)
	return []*node{textNode(label, marks)}
}

func linkNode(label, href string, marks []mark) *node {
	ms := append(append([]mark{}, marks...), mark{Type: "link", Attrs: map[string]any{"href": href}})
	return textNode(label, ms)
}

func (c *converter) addAsset(key string) {
	if !c.assets[key] {
		c.assets[key] = true
		c.out.Assets = append(c.out.Assets, key)
	}
}
func (c *converter) addLink(id string) {
	if !c.links[id] {
		c.links[id] = true
		c.out.Links = append(c.out.Links, id)
	}
}

func withMark(marks []mark, m mark) []mark {
	for _, e := range marks {
		if e.Type == m.Type {
			return marks
		}
	}
	return append(append([]mark{}, marks...), m)
}

func (c *converter) inline(n ast.Node, marks []mark) []*node {
	switch v := n.(type) {
	case *ast.Text:
		out := []*node{textNode(string(v.Segment.Value(c.src)), marks)}
		if v.HardLineBreak() {
			out = append(out, &node{Type: "hardBreak"})
		} else if v.SoftLineBreak() {
			out = append(out, textNode(" ", marks))
		}
		return out
	case *ast.String:
		return []*node{textNode(string(v.Value), marks)}
	case *ast.CodeSpan:
		var b strings.Builder
		for ch := v.FirstChild(); ch != nil; ch = ch.NextSibling() {
			if t, ok := ch.(*ast.Text); ok {
				b.Write(t.Segment.Value(c.src))
			}
		}
		return []*node{textNode(strings.ReplaceAll(b.String(), "\n", " "), withMark(marks, mark{Type: "code"}))}
	case *ast.Emphasis:
		t := "italic"
		if v.Level == 2 {
			t = "bold"
		}
		return c.children(v, withMark(marks, mark{Type: t}))
	case *extast.Strikethrough:
		return c.children(v, withMark(marks, mark{Type: "strike"}))
	case *extast.TaskCheckBox:
		return nil
	case *ast.Link:
		return c.link(v, string(v.Destination), marks)
	case *ast.AutoLink:
		u := string(v.URL(c.src))
		return c.link(v, u, marks)
	case *ast.Image:
		return c.image(v, marks)
	case *ast.RawHTML:
		c.warn("html", "Inline HTML is not rendered and was dropped.")
		return nil
	}
	return c.children(n, marks)
}

func (c *converter) children(n ast.Node, marks []mark) []*node {
	var out []*node
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		out = append(out, c.inline(ch, marks)...)
	}
	return out
}

func labelOf(c *converter, n ast.Node) string { return plainInline(c, n) }

func (c *converter) link(n ast.Node, dest string, marks []mark) []*node {
	inner := c.children(n, marks)
	label := labelOf(c, n)
	if label == "" {
		label = dest
		inner = []*node{textNode(dest, marks)}
	}
	href, plain := c.destination(dest)
	if plain || href == "" {
		return inner
	}
	for _, x := range inner {
		if x.Type == "text" {
			x.Marks = withMark(x.Marks, mark{Type: "link", Attrs: map[string]any{"href": href}})
		}
	}
	return inner
}

// destination maps a Markdown link target to a stored href. plain reports that the text is
// kept without a link (for example an unresolved or unsafe target).
func (c *converter) destination(dest string) (href string, plain bool) {
	d := strings.TrimSpace(dest)
	u, err := url.Parse(d)
	if err != nil {
		c.warn("unsafe-link", "A malformed link was kept as text.")
		return "", true
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http":
		if u.Host == "" || u.User != nil {
			return "", true
		}
		return d, false
	case "mailto", "tel":
		return d, false
	case "":
	default:
		c.warn("unsafe-link", "A link with the "+u.Scheme+": scheme was kept as text.")
		return "", true
	}
	if u.Path == "" && u.Fragment != "" {
		c.warn("heading-link", "Links to a heading in the same note are kept as text.")
		return "", true
	}
	target := decodePath(u.Path)
	if id, ok := c.res.Note(target, false); ok {
		c.addLink(id)
		return InternalLink(id), false
	}
	if key, ok := c.res.Asset(target); ok {
		c.addAsset(key)
		c.warn("file-link", "Linked files are attached to the note instead of linked.")
		return "", true
	}
	c.warn("unresolved-link", target)
	return "", true
}

func decodePath(p string) string {
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	return p
}

func (c *converter) image(v *ast.Image, marks []mark) []*node {
	alt := plainInline(c, v)
	dest := strings.TrimSpace(string(v.Destination))
	if u, err := url.Parse(dest); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		c.warn("remote-image", "Remote images are never fetched; they were kept as links.")
		label := alt
		if label == "" {
			label = dest
		}
		if _, plain := c.destination(dest); plain {
			return []*node{textNode("[Image: "+label+"]", marks)}
		}
		return []*node{linkNode("[Image: "+label+"]", dest, marks)}
	}
	target := dest
	if u, err := url.Parse(dest); err == nil {
		target = decodePath(u.Path)
	}
	label := alt
	if label == "" {
		label = path.Base(target)
	}
	if key, ok := c.res.Asset(target); ok {
		c.addAsset(key)
		c.warn("image-not-inline", "Images are attached to the note instead of shown inline.")
		return []*node{textNode("[Image: "+label+"]", marks)}
	}
	c.warn("unresolved-image", target)
	return []*node{textNode("[Missing image: "+label+"]", marks)}
}
