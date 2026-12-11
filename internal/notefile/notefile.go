// Package notefile reads and writes Markdown note files as Mindmax TipTap documents,
// byte-exact, following docs/files-contract.md (F1).
//
// Reading splits a file into front matter and top-level blocks, remembers each block's
// source span and the node JSON it produced, and Write re-emits original bytes for every
// block whose id and JSON are unchanged. Block ids are not stored in the file: they are
// assigned on read in pre-order, so a reader that wants stable ids must keep the document.
package notefile

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/notedoc"
)

// ErrNotUTF8 is returned by Read for a file that is not valid UTF-8 (the caller shows it as source).
var ErrNotUTF8 = errors.New("notefile: file is not valid UTF-8")

const (
	MaxBytes = 4 << 20
	MaxNodes = 200000
)

// Links resolves links between notes (contract section 7).
type Links interface {
	NoteForPath(rel string) (id string, ok bool)    // decoded relative destination, no fragment
	NoteForTitle(title string) (id string, ok bool) // [[Title]] wikilinks
	PathForNote(id string) (rel string, ok bool)    // relative path from this note's file, unescaped
	TitleForNote(id string) (title string, ok bool) // for writing a wikilink back
}

type Options struct {
	PreserveSpacing bool                          // keep separators adjacent to edited blocks in an in-place document
	Links           Links                         // nil resolves nothing
	NewID           func() string                 // block ids; nil = random v4
	MeetingFiles    func(meetingID string) string // `files:` line of a meeting block; "" omits it
}

// File is the result of Read. Doc and Version are what the editor opens.
type File struct {
	Title    string // front matter title, else the fileTitle passed to Read
	Meta     Meta
	Doc      json.RawMessage
	Version  int
	ReadOnly bool // too large, or not representable as a valid document: Doc is one markdownSource

	meetingFiles map[string]string
	orig         []byte
	bom          bool
	crlf         bool
	fm           *frontMatter
	body         string // LF-normalised text after the front matter
	units        []unit
	canon        string // canonical JSON of the document as read
}

// unit is one top-level block of the document and the body bytes it came from.
type unit struct {
	id         string
	canon      string
	start, end int
}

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

func needsID(t string) bool {
	switch t {
	case "paragraph", "heading", "blockquote", "listItem", "bulletList", "orderedList", "codeBlock",
		"horizontalRule", "taskList", "taskItem", "toggle", "callout", "decision", "markdownSource":
		return true
	}
	return false
}

// assignIDs gives every node that needs one an id, in pre-order.
func assignIDs(n *node, newID func() string) {
	if needsID(n.Type) {
		if n.Attrs == nil {
			n.Attrs = map[string]any{}
		}
		n.Attrs["id"] = newID()
	}
	for _, c := range n.Content {
		assignIDs(c, newID)
	}
}

func countNodes(n *node) int {
	c := 1
	for _, k := range n.Content {
		c += countNodes(k)
	}
	return c
}

func marshal(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// canonJSON re-encodes JSON with sorted object keys so two documents compare as strings.
func canonJSON(raw []byte) string {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return string(raw)
	}
	return string(marshal(v))
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Read parses one Markdown note file. Reading never changes the file and never adds an id.
func Read(src []byte, fileTitle string, opts Options) (*File, error) {
	if !utf8.Valid(src) {
		return nil, ErrNotUTF8
	}
	if opts.NewID == nil {
		opts.NewID = randomID
	}
	f := &File{orig: src, Title: fileTitle}
	text := string(src)
	if strings.HasPrefix(text, "\xef\xbb\xbf") {
		f.bom, text = true, text[3:]
	}
	if strings.Contains(text, "\r\n") {
		f.crlf, text = true, strings.ReplaceAll(text, "\r\n", "\n")
	}
	fm, off := splitFrontMatter(text)
	f.fm, f.body = fm, text[off:]
	if fm != nil && !fm.opaque {
		f.Meta = fm.meta
		if fm.meta.Title != "" {
			f.Title = fm.meta.Title
		}
	}
	if len(src) > MaxBytes {
		f.makeReadOnly(opts)
		return f, nil
	}
	units, blocks := parseBody(f.body, &opts)
	if len(blocks) == 0 {
		blocks = []*node{{Type: "paragraph"}}
	}
	doc := &node{Type: "doc", Content: blocks}
	if countNodes(doc) > MaxNodes {
		f.makeReadOnly(opts)
		return f, nil
	}
	for _, b := range blocks {
		assignIDs(b, opts.NewID)
	}
	raw := marshal(doc)
	version, err := notedoc.ValidateDocument(raw)
	if err != nil {
		f.makeReadOnly(opts)
		return f, nil
	}
	for i := range units {
		b := marshal(blocks[i])
		units[i].canon = canonJSON(b)
		units[i].id, _ = blocks[i].Attrs["id"].(string)
		if blocks[i].Type == "meetingBlock" {
			id, _ := blocks[i].Attrs["meetingId"].(string)
			for _, line := range strings.Split(f.body[units[i].start:units[i].end], "\n") {
				if path, ok := strings.CutPrefix(line, "files:"); ok {
					if f.meetingFiles == nil {
						f.meetingFiles = map[string]string{}
					}
					f.meetingFiles[id] = strings.TrimSpace(path)
				}
			}
		}
	}
	f.Doc, f.Version, f.units, f.canon = raw, version, units, canonJSON(raw)
	return f, nil
}

// makeReadOnly turns the whole body into one markdownSource that is never rewritten.
func (f *File) makeReadOnly(opts Options) {
	f.ReadOnly, f.units = true, nil
	b := &node{Type: "paragraph"}
	f.Version = 1
	if f.body != "" {
		s := strings.TrimRight(strings.ReplaceAll(f.body, "\x00", "�"), "\n")
		b = &node{Type: "markdownSource", Content: []*node{{Type: "text", Text: &s}}}
		f.Version = 6
	}
	assignIDs(b, opts.NewID)
	f.Doc = marshal(&node{Type: "doc", Content: []*node{b}})
	f.canon = canonJSON(f.Doc)
}

// MeetingReferences returns meeting asset directories explicitly listed in Markdown.
func (f *File) MeetingReferences() map[string]string { return f.meetingFiles }

func (f *File) MeetingFiles(id string) string { return f.meetingFiles[id] }
