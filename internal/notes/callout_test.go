package notes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The web tests (web/tests/callout-decision.test.mjs) load the same fixtures, so the Go
// validator and the client validators are checked against identical documents.
func TestSharedCalloutDecisionFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/callout-*.json")
	if err != nil {
		t.Fatal(err)
	}
	more, _ := filepath.Glob("testdata/decision-*.json")
	files = append(files, more...)
	if len(files) < 10 {
		t.Fatalf("expected the callout and decision fixtures, found %d", len(files))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		v, err := documentSchema(raw)
		if strings.Contains(filepath.Base(file), "-invalid") {
			if err == nil {
				t.Errorf("%s: accepted", file)
			}
			continue
		}
		if err != nil || v != 5 {
			t.Errorf("%s: version %d, %v; want 5", file, v, err)
		}
		if !documentMatchesSchema(raw, 5) || documentMatchesSchema(raw, 4) {
			t.Errorf("%s: stated version must equal 5 exactly", file)
		}
	}
}
