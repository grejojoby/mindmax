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
// Action items (as to-do items), Conclusions and Transcript (tables). See "Minutes are a child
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
func bulletList(lines []string) map[string]any {
	items := []any{}
	for _, l := range lines {
		items = append(items, map[string]any{"type": "listItem", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{paragraphNode(l)}})
	}
	return map[string]any{"type": "bulletList", "attrs": map[string]any{"id": notes.NewID()}, "content": items}
}

// toggleNode folds blocks away under a title paragraph (note schema version 4).
func toggleNode(title string, blocks ...any) map[string]any {
	return map[string]any{"type": "toggle", "attrs": map[string]any{"id": notes.NewID()}, "content": append([]any{paragraphNode(title)}, blocks...)}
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

// MeetingDate describes when a meeting happened, in its own time zone, for resolving relative dates in minutes:
// "Thursday 26 November 2026, time zone Asia/Kolkata".
func MeetingDate(created time.Time, timezone string) string {
	loc := location(timezone)
	return created.In(loc).Format("Monday 2 January 2006") + ", time zone " + loc.String()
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

// actionTaskItem writes an action item as a to-do, so it appears in the Tasks view. A clean owner
// and a YYYY-MM-DD deadline become the item's owner and due date; anything else (a name with odd
// characters, "next Friday") stays readable in the text rather than being guessed or dropped.
func actionTaskItem(a ActionItem, t Transcript) map[string]any {
	text := clean(a.Task)
	attrs := map[string]any{"id": notes.NewID(), "checked": false}
	var extra []string
	if a.Owner != nil {
		if o := clean(*a.Owner); notes.ValidTaskOwner(o) {
			attrs["owner"] = o
		} else if o != "" {
			extra = append(extra, "owner "+o)
		}
	}
	if a.Deadline != nil {
		if d := clean(*a.Deadline); notes.ValidTaskDue(d) {
			attrs["due"] = d
		} else if d != "" {
			extra = append(extra, "deadline "+d)
		}
	}
	if a.Review != nil {
		extra = append(extra, "needs review: "+clean(*a.Review))
	}
	if src := sourceCell(a.Evidence, t); src != "" {
		extra = append(extra, "source "+src)
	}
	if len(extra) > 0 {
		text += " (" + strings.Join(extra, "; ") + ")"
	}
	return map[string]any{"type": "taskItem", "attrs": attrs, "content": []any{paragraphNode(text)}}
}

var kindLabel = map[string]string{"decision": "Decision", "conditional": "Conditional", "rejected": "Rejected", "proposal": "Proposal (not accepted)", "open": "Open"}

// conclusionText adds what a conditional agreement depends on and what an outcome replaces.
func conclusionText(c Conclusion) string {
	text := c.Text
	if c.Condition != nil {
		text += " — on condition: " + *c.Condition
	}
	if c.Replaces != nil {
		text += " (replaces: " + *c.Replaces + ")"
	}
	return text
}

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
		if len(m.Glance) > 0 {
			lines := []string{}
			for _, p := range m.Glance {
				lines = append(lines, p.Text)
			}
			content = append(content, headingNode(2, "At a glance"), bulletList(lines))
		}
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
		if len(m.Speakers) > 0 {
			content = append(content, headingNode(2, "By speaker"))
			inferred := false
			for _, sp := range m.Speakers {
				inferred = inferred || sp.Inferred
			}
			if inferred {
				content = append(content, paragraphNode("Speakers marked (inferred) were told apart from the conversation itself, not from voice; check them against the transcript."))
			}
			for _, sp := range m.Speakers {
				name := sp.Speaker
				if sp.Inferred {
					name += " (inferred)"
				}
				lines := []string{}
				for _, p := range sp.Points {
					lines = append(lines, p.Text+" ("+sourceCell(p.Evidence, t)+")")
				}
				content = append(content, headingNode(3, name), bulletList(lines))
			}
		}
		content = append(content, headingNode(2, "Action items"))
		if len(m.ActionItems) == 0 {
			content = append(content, paragraphNode("None found."))
		} else {
			items := []any{}
			for _, a := range m.ActionItems {
				items = append(items, actionTaskItem(a, t))
			}
			content = append(content, map[string]any{"type": "taskList", "attrs": map[string]any{"id": notes.NewID()}, "content": items})
		}
		content = append(content, headingNode(2, "Conclusions"))
		if len(m.Conclusions) == 0 {
			content = append(content, paragraphNode("None found."))
		} else {
			rows := [][]string{}
			for _, c := range m.Conclusions {
				rows = append(rows, []string{kindLabel[c.Kind], conclusionText(c), sourceCell(c.Evidence, t)})
			}
			content = append(content, tableNode([]string{"Type", "Conclusion", "Source"}, rows))
		}
	}
	// The raw transcript folds away under a toggle; the minutes above stay in view (review, 30 November 2026).
	if len(t.Segments) == 0 {
		content = append(content, headingNode(2, "Transcript"), paragraphNode("None found."))
	} else {
		prefix := ""
		if t.Timing == timingEstimated {
			prefix = "~"
		}
		speakers := false
		for _, s := range t.Segments {
			speakers = speakers || s.Speaker != ""
		}
		rows := make([][]string, 0, len(t.Segments))
		for _, s := range t.Segments {
			if speakers {
				rows = append(rows, []string{prefix + clockText(s.Start), s.Speaker, s.Text})
			} else {
				rows = append(rows, []string{prefix + clockText(s.Start), s.Text})
			}
		}
		var table map[string]any
		if speakers {
			table = tableNode([]string{"Time", "Speaker", "Text"}, rows)
		} else {
			table = tableNode([]string{"Time", "Text"}, rows)
		}
		content = append(content, toggleNode(fmt.Sprintf("Transcript · %d lines", len(t.Segments)), table))
	}
	raw, err := json.Marshal(map[string]any{"type": "doc", "content": content})
	return title, raw, err
}
