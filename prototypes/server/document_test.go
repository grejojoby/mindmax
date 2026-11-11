package main

import (
	"encoding/json"
	"testing"
)

func TestDocumentGrammarRejectsUnrenderableTrees(t *testing.T) {
	invalid := []string{
		`{"type":"doc","content":[1]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":7}]}]}`,
		`{"type":"doc","content":[{"type":"text","text":"not a block"}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":""}]}]}`,
		`{"type":"doc","content":[{"type":"script"}]}`,
		`{"type":"doc","content":[{"type":"bulletList","content":[{"type":"paragraph"}]}]}`,
		`{"type":"doc","content":[{"type":"heading","attrs":{"level":7}}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello","marks":[{"type":"bold"},{"type":"bold"}]}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello","marks":[{"type":"code"},{"type":"bold"}]}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"bad","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}]}`,
	}
	for _, raw := range invalid {
		if validDocument(json.RawMessage(raw)) {
			t.Errorf("accepted unrenderable/unsafe document: %s", raw)
		}
	}
}

func TestDocumentGrammarAcceptsStarterKitContent(t *testing.T) {
	valid := []string{
		`{"type":"doc","content":[{"type":"paragraph"}]}`,
		`{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"नमस्ते"}]},{"type":"paragraph","content":[{"type":"text","text":"Hello","marks":[{"type":"bold"},{"type":"link","attrs":{"href":"https://example.com","target":"_blank","rel":"noopener noreferrer nofollow","class":null}}]},{"type":"hardBreak"}]}]}`,
		`{"type":"doc","content":[{"type":"orderedList","attrs":{"start":1},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"A task"}]},{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph"}]}]}]}]},{"type":"codeBlock","attrs":{"language":null},"content":[{"type":"text","text":"print('Hello')"}]},{"type":"horizontalRule"}]}`,
	}
	for _, raw := range valid {
		if !validDocument(json.RawMessage(raw)) {
			t.Errorf("rejected supported document: %s", raw)
		}
	}
}
