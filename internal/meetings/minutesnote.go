package meetings

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/notes"
)

// The minutes note is an ordinary note: heading, a facts paragraph, then Summary,
// Action items, Conclusions and Transcript as tables. See "Minutes are a child
// note" in docs/meeting-ai-contract.md. Segment IDs stay on the meeting record;
// the note carries only readable source times.

type noteMeta struct {
	Title    string
	Created  time.Time
	Timezone string
}

func location(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil && name != "" {
		return loc
	}
	return time.UTC
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == 0 || r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func paragraphNode(text string) map[string]any {
	n := map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}}
	if text = clean(text); text != "" {
		n["content"] = []any{map[string]any{"type": "text", "text": text}}
	}
	return n
}
func headingNode(level int, text string) map[string]any {
	return map[string]any{"type": "heading", "attrs": map[string]any{"id": notes.NewID(), "level": level}, "content": []any{map[string]any{"type": "text", "text": clean(text)}}}
}
func tableNode(header []string, rows [][]string) map[string]any {
	cell := func(kind, text string) map[string]any {
		return map[string]any{"type": kind, "attrs": map[string]any{"colspan": 1, "rowspan": 1, "colwidth": nil}, "content": []any{paragraphNode(text)}}
	}
	out := []any{}
	h := []any{}
	for _, t := range header {
		h = append(h, cell("tableHeader", t))
	}
	out = append(out, map[string]any{"type": "tableRow", "content": h})
	for _, row := range rows {
		cells := []any{}
		for _, t := range row {
			cells = append(cells, cell("tableCell", t))
		}
		out = append(out, map[string]any{"type": "tableRow", "content": cells})
	}
	return map[string]any{"type": "table", "content": out}
}

func clockText(seconds float64) string {
	s := int(seconds)
	if s < 0 {
		s = 0
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// sourceCell lists the times of the cited segments, `~`-prefixed when estimated.
func sourceCell(ids []string, t Transcript) string {
	byID := map[string]Segment{}
	for _, s := range t.Segments {
		byID[s.ID] = s
	}
	prefix := ""
	if t.Timing == timingEstimated {
		prefix = "~"
	}
	var parts []string
	for _, id := range ids {
		if s, ok := byID[id]; ok {
			parts = append(parts, prefix+clockText(s.Start))
		}
	}
	return strings.Join(parts, ", ")
}

func minutesTitle(meta noteMeta) string {
	title := clean(meta.Title)
	if title == "" {
		title = "Meeting " + meta.Created.In(location(meta.Timezone)).Format("2006-01-02 15:04")
	}
	return truncate(title+" — minutes", 300)
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

var kindLabel = map[string]string{"decision": "Decision", "proposal": "Proposal", "open": "Open"}

// buildMinutesNote returns the note title and document. minutes may be nil when only
// the transcript exists so far; the note is then rewritten when minutes arrive.
func buildMinutesNote(meta noteMeta, t Transcript, m *Minutes, durationSeconds float64) (string, json.RawMessage, error) {
	loc := location(meta.Timezone)
	title := minutesTitle(meta)
	facts := []string{meta.Created.In(loc).Format("2006-01-02 15:04 MST"), "Duration " + clockText(durationSeconds), "Provider " + t.Provider, "Spoken language " + t.Locale}
	if m != nil {
		facts = append(facts, "Output language "+OutputLanguages[m.Language])
		if m.Provider != "" && m.Provider != t.Provider {
			facts = append(facts, "Minutes by "+m.Provider)
		}
	}
	if t.Timing == timingEstimated {
		facts = append(facts, "Times are estimated")
	}
	content := []any{headingNode(1, title), paragraphNode(strings.Join(facts, " · "))}
	if m == nil {
		content = append(content, paragraphNode("Minutes have not been written yet."))
	} else {
		content = append(content, headingNode(2, "Summary"))
		if len(m.Summary) == 0 {
			content = append(content, paragraphNode("None found."))
		} else {
			rows := [][]string{}
			for i, p := range m.Summary {
				rows = append(rows, []string{fmt.Sprint(i + 1), p.Text, sourceCell(p.Evidence, t)})
			}
			content = append(content, tableNode([]string{"#", "Point", "Source"}, rows))
		}
		content = append(content, headingNode(2, "Action items"))
		if len(m.ActionItems) == 0 {
			content = append(content, paragraphNode("None found."))
		} else {
			rows := [][]string{}
			for _, a := range m.ActionItems {
				owner, deadline := "", ""
				if a.Owner != nil {
					owner = *a.Owner
				}
				if a.Deadline != nil {
					deadline = *a.Deadline
				}
				rows = append(rows, []string{a.Task, owner, deadline, sourceCell(a.Evidence, t)})
			}
			content = append(content, tableNode([]string{"Task", "Owner", "Deadline", "Source"}, rows))
		}
		content = append(content, headingNode(2, "Conclusions"))
		if len(m.Conclusions) == 0 {
			content = append(content, paragraphNode("None found."))
		} else {
			rows := [][]string{}
			for _, c := range m.Conclusions {
				rows = append(rows, []string{kindLabel[c.Kind], c.Text, sourceCell(c.Evidence, t)})
			}
			content = append(content, tableNode([]string{"Type", "Conclusion", "Source"}, rows))
		}
	}
	content = append(content, headingNode(2, "Transcript"))
	if len(t.Segments) == 0 {
		content = append(content, paragraphNode("None found."))
	} else {
		prefix := ""
		if t.Timing == timingEstimated {
			prefix = "~"
		}
		rows := make([][]string, 0, len(t.Segments))
		for _, s := range t.Segments {
			rows = append(rows, []string{prefix + clockText(s.Start), s.Text})
		}
		content = append(content, tableNode([]string{"Time", "Text"}, rows))
	}
	raw, err := json.Marshal(map[string]any{"type": "doc", "content": content})
	return title, raw, err
}
