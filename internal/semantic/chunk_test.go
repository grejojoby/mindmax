package semantic

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitIsDeterministicAndBounded(t *testing.T) {
	sentence := "The budget for the launch was discussed in detail. "
	text := strings.Repeat(sentence, 120) + strings.Repeat("बजट पर चर्चा हुई। ", 80)
	a, b := Split("Plan", text), Split("Plan", text)
	if len(a) < 4 || len(a) != len(b) {
		t.Fatalf("chunks %d %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatal("the same note must give the same chunks")
		}
		body := strings.TrimPrefix(a[i].Text, "Plan\n")
		if !strings.HasPrefix(a[i].Text, "Plan\n") || utf8.RuneCountInString(body) > maxChunk {
			t.Fatalf("chunk %d: %d runes", i, utf8.RuneCountInString(body))
		}
		if i < len(a)-1 && !strings.HasSuffix(body, ".") && !strings.HasSuffix(body, "।") {
			t.Fatalf("chunk %d should end at a sentence: %q", i, body[len(body)-20:])
		}
	}
	// Editing the last sentence changes only the last chunk.
	edited := Split("Plan", strings.Repeat(sentence, 120)+strings.Repeat("बजट पर चर्चा हुई। ", 79)+"नया वाक्य।")
	changed := 0
	for i := range edited {
		if i >= len(a) || edited[i].Hash != a[i].Hash {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("an edit at the end must change one chunk, changed %d", changed)
	}
}

func TestSplitEdges(t *testing.T) {
	if len(Split("", "")) != 0 {
		t.Fatal("an empty note has no chunks")
	}
	if c := Split("Only a title", "  "); len(c) != 1 || c[0].Text != "Only a title\n" {
		t.Fatalf("%+v", c)
	}
	long := strings.Repeat("x", 5000)
	for _, c := range Split("", long) {
		if utf8.RuneCountInString(c.Text) > maxChunk {
			t.Fatal("an unbreakable word is still cut at the maximum")
		}
	}
}
