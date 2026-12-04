package decisions

import (
	"testing"
	"time"
)

func TestNorm(t *testing.T) {
	if norm("  Ship   THE\tchange ") != "ship the change" {
		t.Fatal(norm("  Ship   THE\tchange "))
	}
}

func hand(id, note, text, date string, replaces *string) Decision {
	return Decision{ID: "note:" + note + ":" + id, Kind: "decision", Text: text, Date: date, Replaces: replaces, Source: Source{Type: "note", NoteID: note}}
}

func TestDedupHandWrittenWins(t *testing.T) {
	h := []Decision{hand("b1", "minutes", "Use  advisory locks", "2026-12-01", nil), hand("b2", "other", "Use advisory locks", "2026-12-01", nil)}
	m := []meeting{{ID: "m1", Timezone: "UTC", Created: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), MinutesNote: "minutes", NoteID: "minutes",
		Conclusions: []conclusion{{Kind: "decision", Text: "use advisory LOCKS"}, {Kind: "rejected", Text: "No board view"}}}}
	rows, _ := assemble(h, m, filter{})
	if len(rows) != 3 {
		t.Fatalf("want 3 rows, got %d", len(rows))
	}
	var marked, meetingRows int
	for _, r := range rows {
		if r.AlsoInMinutes {
			marked++
			if r.Source.Type != "note" || r.ID != "note:minutes:b1" {
				t.Fatalf("hand-written row must win: %+v", r)
			}
		}
		if r.Source.Type == "meeting" {
			meetingRows++
			if r.ID != "meeting:m1:1" {
				t.Fatalf("index must be kept: %s", r.ID)
			}
		}
	}
	if marked != 1 || meetingRows != 1 {
		t.Fatalf("marked %d meeting rows %d", marked, meetingRows)
	}
}

func TestChainsExactOnly(t *testing.T) {
	s := func(v string) *string { return &v }
	h := []Decision{
		hand("a", "n", "Retry only on 503.", "2026-11-12", s("never retry payments")),
		hand("b", "n", "Never retry payments.", "2026-11-02", nil),
		hand("c", "n", "Ship the retry change", "2026-12-03", s("  retry only on 503. ")),
		hand("d", "n", "Something", "2026-12-04", s("retry only")), // not exact: no link
	}
	rows, _ := assemble(h, nil, filter{})
	by := map[string]Decision{}
	for _, r := range rows {
		by[r.ID] = r
	}
	// "Never retry payments." has a trailing full stop, so the exact rule does not match "never retry payments".
	if by["note:n:b"].ReplacedBy != nil {
		t.Fatal("no fuzzy matching")
	}
	if l := by["note:n:a"].ReplacedBy; l == nil || l.ID != "note:n:c" || l.Date != "2026-12-03" {
		t.Fatalf("a must be replaced by c: %+v", l)
	}
	if by["note:n:c"].ReplacedBy != nil || by["note:n:d"].ReplacedBy != nil {
		t.Fatal("current rows are not replaced")
	}
}

func TestChainSurvivesFilterAndCycleNewestCurrent(t *testing.T) {
	s := func(v string) *string { return &v }
	h := []Decision{hand("x", "n", "A", "2026-12-01", s("B")), hand("y", "n", "B", "2026-12-02", s("A"))}
	rows, _ := assemble(h, nil, filter{To: "2026-12-01"})
	if len(rows) != 1 || rows[0].ReplacedBy == nil || rows[0].ReplacedBy.ID != "note:n:y" {
		t.Fatalf("filtered-out replacer still marks: %+v", rows)
	}
	all, _ := assemble(h, nil, filter{})
	if all[0].ID != "note:n:y" || all[0].ReplacedBy != nil {
		t.Fatalf("newest of a cycle is current: %+v", all)
	}
}

func TestFiltersSortAndCap(t *testing.T) {
	h := []Decision{hand("a", "n", "A", "2026-11-01", nil), hand("b", "n", "B", "2026-12-01", nil)}
	h[0].Kind = "rejected"
	rows, _ := assemble(h, nil, filter{Kinds: map[string]bool{"rejected": true}})
	if len(rows) != 1 || rows[0].Text != "A" {
		t.Fatal(rows)
	}
	rows, _ = assemble(h, nil, filter{})
	if rows[0].Text != "B" {
		t.Fatal("newest first")
	}
	var many []Decision
	for i := 0; i < maxDecisions+5; i++ {
		many = append(many, hand("i"+time.Duration(i).String(), "n", "t"+time.Duration(i).String(), "2026-12-01", nil))
	}
	rows, trunc := assemble(many, nil, filter{})
	if !trunc || len(rows) != maxDecisions {
		t.Fatal(len(rows), trunc)
	}
}

func TestMeetingDateUsesOwnZone(t *testing.T) {
	c := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC) // 01:30 on the 4th in Kolkata
	if d := meetingDate(c, "Asia/Kolkata"); d != "2026-12-04" {
		t.Fatal(d)
	}
	if d := meetingDate(c, "nonsense"); d != "2026-12-03" {
		t.Fatal(d)
	}
}

func TestBlockRowsDateFallbackAndText(t *testing.T) {
	doc := node{"type": "doc", "content": []any{
		node{"type": "toggle", "content": []any{node{"type": "decision", "attrs": node{"id": "d1", "kind": "conditional", "condition": "load test", "date": nil},
			"content": []any{node{"type": "text", "text": "Ship  it"}, node{"type": "hardBreak"}, node{"type": "text", "text": "now"}}}}},
		node{"type": "decision", "attrs": node{"id": "d2", "kind": "bogus"}},
	}}
	rows := blockRows("n1", "T", time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), doc)
	if len(rows) != 1 || rows[0].Text != "Ship it now" || rows[0].Date != "2026-10-05" || *rows[0].Condition != "load test" || rows[0].ID != "note:n1:d1" {
		t.Fatalf("%+v", rows)
	}
}
