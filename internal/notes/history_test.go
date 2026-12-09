package notes

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestStoredSnapshotValidationIgnoresJSONBFormattingExpansion(t *testing.T) {
	// A dense but supported document fits the original complete save request.
	// A jsonb-style store adds spaces after commas and colons when read back.
	node := `{"type":"text","text":"x","marks":[{"type":"bold"},{"type":"italic"},{"type":"strike"},{"type":"code"},{"type":"underline"},{"type":"link","attrs":{"href":"https://example.invalid/` + strings.Repeat("a", 70) + `"}}]}`
	compact := []byte(`{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"},"content":[` + strings.TrimSuffix(strings.Repeat(node+",", 4000), ",") + `]}]}`)
	payload, err := json.Marshal(saveInput{MutationID: "22222222-2222-4222-8222-222222222222", ExpectedRevision: 1, Title: "Dense document", SchemaVersion: 1, Content: compact})
	if err != nil || len(payload) > 1<<20 {
		t.Fatalf("fixture exceeds original request limit: %d %v", len(payload), err)
	}
	stored := bytes.ReplaceAll(bytes.ReplaceAll(compact, []byte(`":`), []byte(`": `)), []byte(`,`), []byte(`, `))
	if len(stored) <= 1<<20 {
		t.Fatal("fixture does not reproduce jsonb expansion")
	}
	for _, content := range [][]byte{compact, stored} {
		if err := validateDocument(content); err != nil {
			t.Fatalf("fixture invalid: %v", err)
		}
	}
	if err := ValidateContent("Dense document", 1, stored); err != nil {
		t.Fatalf("valid stored snapshot rejected after jsonb expansion: %v", err)
	}
}
