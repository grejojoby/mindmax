package notefile

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/grejojoby/mindmax/internal/notedoc"
)

// Standalone reads a selected file without resolving its links or assigning
// file identity. A reason is returned for documents offered as source only.
func Standalone(src []byte, name string) (file *File, reason string) {
	if len(src) > MaxBytes {
		return nil, "This file is too large to edit in place."
	}
	if HasMergeConflict(src) {
		return nil, "Resolve the Git conflict in the file before editing it here."
	}
	withoutCRLF := bytes.ReplaceAll(src, []byte("\r\n"), nil)
	if bytes.ContainsRune(withoutCRLF, '\r') || (len(withoutCRLF) != len(src) && bytes.ContainsRune(withoutCRLF, '\n')) {
		return nil, "This file uses mixed line endings. Open it as read-only source to preserve them."
	}
	f, err := Read(src, name, Options{})
	if errors.Is(err, ErrNotUTF8) {
		return nil, "This file is not UTF-8. Open it as read-only source to preserve its encoding."
	}
	if err != nil || f.ReadOnly {
		return nil, "This Markdown cannot be edited in place without losing content."
	}
	return f, ""
}

// RewriteStandalone applies the same span rewriter as the vault. The editor's
// baseline supplies its block IDs and default attributes. A fresh parse must
// agree with that baseline and with the proposed document before bytes are returned.
func RewriteStandalone(src []byte, baseline, updated json.RawMessage) ([]byte, error) {
	if len(baseline) > notedoc.MaxContentBytes || len(updated) > notedoc.MaxContentBytes {
		return nil, errors.New("The edited note is too large to save.")
	}
	before, reason := Standalone(src, "")
	if before == nil {
		return nil, errors.New(reason)
	}
	oldDoc, err := decodeDoc(baseline)
	if err != nil {
		return nil, err
	}
	newDoc, err := decodeDoc(updated)
	if err != nil {
		return nil, err
	}
	if _, err = notedoc.ValidateDocument(updated); err != nil {
		return nil, errors.New("The editor contains unsupported content.")
	}
	opts := Options{PreserveSpacing: true}
	w := &bw{opts: &opts}
	original, err := decodeDoc(before.Doc)
	if err != nil {
		return nil, err
	}
	if w.blocks(oldDoc.Content) != w.blocks(original.Content) {
		return nil, errors.New("Mindmax could not match the unchanged text to the original file.")
	}
	if err = before.Rebind(baseline, opts, opts); err != nil {
		return nil, err
	}
	out, err := before.Write(before.Meta, updated, opts)
	if err != nil || bytes.Equal(out, src) {
		return out, err
	}
	after, reason := Standalone(out, "")
	if after == nil {
		return nil, errors.New(reason)
	}
	written, err := decodeDoc(after.Doc)
	if err != nil || w.blocks(newDoc.Content) != w.blocks(written.Content) {
		return nil, errors.New("This change cannot be written as Markdown without losing content.")
	}
	return out, nil
}
