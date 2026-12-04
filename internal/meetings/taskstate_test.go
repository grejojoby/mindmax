package meetings

import (
	"bytes"
	"testing"
)

// The web editor appends an empty paragraph after the transcript toggle; that alone, with a tick, is not an edit.
func TestNoteFingerprintIgnoresTrailingEmptyParagraph(t *testing.T) {
	const generated = `{"type":"doc","content":[{"type":"taskList","attrs":{"id":"a"},"content":[{"type":"taskItem","attrs":{"id":"b","checked":false},"content":[{"type":"paragraph","attrs":{"id":"c"},"content":[{"type":"text","text":"Own the release"}]}]}]},{"type":"toggle","attrs":{"id":"d"},"content":[{"type":"paragraph","attrs":{"id":"e"},"content":[{"type":"text","text":"Transcript"}]}]}]}`
	const ticked = `{"type":"doc","content":[{"type":"taskList","attrs":{"id":"a"},"content":[{"type":"taskItem","attrs":{"id":"b","checked":true,"owner":"Asha"},"content":[{"type":"paragraph","attrs":{"id":"c"},"content":[{"type":"text","text":"Own the release"}]}]}]},{"type":"toggle","attrs":{"id":"d"},"content":[{"type":"paragraph","attrs":{"id":"e"},"content":[{"type":"text","text":"Transcript"}]}]},{"type":"paragraph","attrs":{"id":"f"}}]}`
	const typed = `{"type":"doc","content":[{"type":"taskList","attrs":{"id":"a"},"content":[{"type":"taskItem","attrs":{"id":"b","checked":false},"content":[{"type":"paragraph","attrs":{"id":"c"},"content":[{"type":"text","text":"Own the release"}]}]}]},{"type":"toggle","attrs":{"id":"d"},"content":[{"type":"paragraph","attrs":{"id":"e"},"content":[{"type":"text","text":"Transcript"}]}]},{"type":"paragraph","attrs":{"id":"f"},"content":[{"type":"text","text":"My note"}]}]}`
	want := noteFingerprint("Minutes", []byte(generated))
	if want == nil {
		t.Fatal("no fingerprint")
	}
	if !bytes.Equal(noteFingerprint("Minutes", []byte(ticked)), want) {
		t.Error("a tick plus the editor's trailing empty paragraph counted as an edit")
	}
	if bytes.Equal(noteFingerprint("Minutes", []byte(typed)), want) {
		t.Error("text typed at the end did not count as an edit")
	}
}
