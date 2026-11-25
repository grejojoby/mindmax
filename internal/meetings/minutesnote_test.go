package meetings

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/notes"
)

func ptr(s string) *string { return &s }

// Action items are written as to-do items so the Tasks view lists them with owner and deadline.
func TestMinutesActionItemsAreTasks(t *testing.T) {
	tr := Transcript{Provider: "p", Locale: "en", Timing: timingEstimated, Segments: []Segment{{ID: "s0001", Start: 12, Text: "I will send the deck."}}}
	m := &Minutes{Language: "en", ActionItems: []ActionItem{
		{Task: "Send the deck", Owner: ptr("Asha"), Deadline: ptr("2026-12-01"), Evidence: []string{"s0001"}},
		{Task: "Book the room", Owner: ptr("  "), Deadline: ptr("next Friday"), Evidence: []string{"s0001"}},
		{Task: "Review budget", Owner: ptr("Sam\u0007"), Evidence: nil},
	}}
	title, raw, err := buildMinutesNote(noteMeta{Title: "Weekly", Created: time.Unix(0, 0)}, tr, m, 60)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := notes.ValidateDocument(raw)
	if err != nil || schema != 3 {
		t.Fatalf("a note with owner/due is schema 3 and valid: %d %v", schema, err)
	}
	if err := notes.ValidateContent(title, schema, raw); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Content []struct {
			Type    string `json:"type"`
			Content []struct {
				Attrs map[string]any `json:"attrs"`
			} `json:"content"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	for _, b := range doc.Content {
		if b.Type == "taskList" {
			for _, it := range b.Content {
				items = append(items, it.Attrs)
			}
		}
	}
	if len(items) != 3 {
		t.Fatalf("want 3 task items, got %d", len(items))
	}
	if items[0]["owner"] != "Asha" || items[0]["due"] != "2026-12-01" || items[0]["checked"] != false {
		t.Fatalf("first item: %v", items[0])
	}
	if items[1]["owner"] != nil || items[1]["due"] != nil {
		t.Fatalf("a blank owner and a free-text deadline must not become attributes: %v", items[1])
	}
	body := string(raw)
	for _, want := range []string{"Book the room (deadline next Friday; source ~00:12)", "Send the deck (source ~00:12)"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(body, "Sam") || items[2]["owner"] != nil {
		t.Errorf("an owner with control characters must not become an attribute: %v", items[2])
	}
}
