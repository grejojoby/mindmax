package notefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// ErrReadOnly is returned by File.Write for a read-only file whose document was changed.
var ErrReadOnly = errors.New("notefile: file is read-only")

func decodeDoc(doc json.RawMessage) (*node, error) {
	var root node
	if err := json.Unmarshal(doc, &root); err != nil {
		return nil, err
	}
	if root.Type != "doc" {
		return nil, errors.New("notefile: not a doc node")
	}
	return &root, nil
}

// Write produces the canonical file for a document: LF, one blank line between blocks,
// one final newline, empty paragraphs dropped.
func Write(meta Meta, doc json.RawMessage, opts Options) ([]byte, error) {
	root, err := decodeDoc(doc)
	if err != nil {
		return nil, err
	}
	w := &bw{opts: &opts}
	body := w.blocks(root.Content)
	fm := newFrontMatter(meta)
	var out string
	switch {
	case body == "":
		out = fm
	case fm == "":
		// A leading "---" line would be read as front matter, so the rule is written as "***".
		if strings.HasPrefix(body, "---\n") {
			body = "***" + body[3:]
		}
		out = body + "\n"
	default:
		out = fm + "\n" + body + "\n"
	}
	return []byte(out), nil
}

// Write rewrites the file for a changed document and metadata. Top-level blocks whose id and
// content are unchanged keep their original bytes, as does the spacing between two blocks
// that were neighbours before. Writing an unedited file returns its original bytes.
func (f *File) Write(meta Meta, doc json.RawMessage, opts Options) ([]byte, error) {
	if f.ReadOnly {
		if canonJSON(doc) == f.canon {
			return append([]byte(nil), f.orig...), nil
		}
		return nil, ErrReadOnly
	}
	if canonJSON(doc) == f.canon && f.sameMeta(meta) {
		return append([]byte(nil), f.orig...), nil
	}
	root, err := decodeDoc(doc)
	if err != nil {
		return nil, err
	}
	byID := map[string]int{}
	for i, u := range f.units {
		byID[u.id] = i
	}
	w := &bw{opts: &opts}
	var fmText string
	if f.fm != nil {
		fmText = f.fm.update(meta)
	} else {
		fmText = newFrontMatter(meta)
	}
	var body strings.Builder
	prev := -2 // index of the previous emitted unit, -1 for none emitted yet
	first, any := true, false
	lastUnit := -2
	firstGen := false
	for _, n := range root.Content {
		if isEmptyPara(n) {
			continue
		}
		id, _ := n.Attrs["id"].(string)
		k, ok := byID[id]
		if ok && f.units[k].canon != canonJSON(marshal(n)) {
			ok = false
		}
		var text string
		if ok {
			text = f.body[f.units[k].start:f.units[k].end]
		} else {
			text = w.block(n)
		}
		if first {
			firstGen = !ok
		}
		switch {
		case first:
			lead := ""
			if ok && k == 0 {
				lead = f.body[:f.units[0].start]
			}
			if lead == "" && fmText != "" {
				lead = "\n"
			}
			body.WriteString(lead)
		case ok && prev >= 0 && k == prev+1:
			body.WriteString(f.body[f.units[prev].end:f.units[k].start])
		default:
			body.WriteString("\n\n")
		}
		body.WriteString(text)
		first, any = false, true
		if ok {
			prev = k
		} else {
			prev = -2
		}
		lastUnit = prev
	}
	switch {
	case !any:
	case lastUnit == len(f.units)-1 && lastUnit >= 0:
		body.WriteString(f.body[f.units[lastUnit].end:])
	default:
		body.WriteString("\n")
	}
	bs := body.String()
	if fmText == "" && firstGen && strings.HasPrefix(bs, "---\n") {
		bs = "***" + bs[3:]
	}
	out := fmText + bs
	if f.crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	b := []byte(out)
	if f.bom {
		b = append([]byte("\xef\xbb\xbf"), b...)
	}
	return b, nil
}

func (m Meta) isZero() bool {
	return m.ID == "" && m.Title == "" && m.Icon == "" && len(m.Attachments) == 0 && !m.Templates
}

func (f *File) sameMeta(m Meta) bool {
	if f.fm != nil && f.fm.opaque {
		return true
	}
	for _, k := range fmKeyOrder {
		if !metaEqual(k, f.Meta, m) {
			return false
		}
	}
	return true
}

var _ = bytes.Equal
