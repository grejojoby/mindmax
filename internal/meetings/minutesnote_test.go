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
	// Version 4: the transcript folds away in a toggle (owner/due alone would be 3).
	if err != nil || schema != 4 {
		t.Fatalf("a minutes note with a transcript toggle is schema 4 and valid: %d %v", schema, err)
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

// At a glance, per-speaker points and a folded transcript (review, 30 November 2026).
func TestGlanceSpeakersAndTranscriptToggle(t *testing.T) {
	segs := []Segment{{ID: "s0001", Text: "Login is out for now."}, {ID: "s0002", Text: "Then we use email links."}}
	raw := `{"glance":[{"text":"No login yet","evidence":["s0001"]},{"text":"a","evidence":["s0001"]},{"text":"b","evidence":["s0001"]},{"text":"c","evidence":["s0001"]},{"text":"d","evidence":["s0002"]}],
	 "summary":[{"text":"Login deferred","evidence":["s0001"]}],
	 "speakers":[{"speaker":"Speaker A","inferred":false,"points":[{"text":"Dropped login","evidence":["s0001"]}]},{"speaker":"Speaker B","inferred":true,"points":[{"text":"Proposed email links","evidence":["s0002"]}]}],
	 "actionItems":[],"conclusions":[{"kind":"open","text":"Nothing final","evidence":["s0002"]}]}`
	m, err := parseMinutes(raw, segs)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Glance) != maxGlance || !m.Speakers[0].Inferred || !m.Speakers[1].Inferred {
		t.Fatalf("glance is capped and unlabelled speakers are inferred: %+v", m)
	}
	labelled := []Segment{{ID: "s0001", Text: "Login is out.", Speaker: "Speaker 1"}}
	m2, err := parseMinutes(`{"summary":[],"speakers":[{"speaker":"Speaker 1","inferred":true,"points":[{"text":"x","evidence":["s0001"]}]}],"actionItems":[],"conclusions":[]}`, labelled)
	if err != nil || m2.Speakers[0].Inferred {
		t.Fatalf("a transcript label is not inferred: %+v %v", m2, err)
	}
	if _, err := parseMinutes(`{"summary":[],"speakers":[{"speaker":"Ghost","points":[{"text":"x","evidence":["s0009"]}]}],"actionItems":[],"conclusions":[]}`, segs); err == nil {
		t.Fatal("a speaker point must cite existing lines")
	}
	m.Language = "en"
	_, note, err := buildMinutesNote(noteMeta{Title: "Plan", Created: time.Unix(0, 0)}, Transcript{Timing: "estimated", Segments: segs}, &m, 60)
	if err != nil {
		t.Fatal(err)
	}
	s := string(note)
	for _, want := range []string{`"At a glance"`, `"By speaker"`, `"Speaker A (inferred)"`, `"type":"toggle"`, `"Transcript · 2 lines"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("note lacks %s: %s", want, s)
		}
	}
	if v, err := notes.ValidateDocument(note); err != nil || v != 4 {
		t.Fatalf("note: %d %v", v, err)
	}
	if strings.Index(s, `"At a glance"`) > strings.Index(s, `"Summary"`) || strings.Index(s, `"type":"toggle"`) < strings.Index(s, `"Conclusions"`) {
		t.Fatal("order: At a glance, Summary ... Conclusions, then the folded transcript")
	}
}
