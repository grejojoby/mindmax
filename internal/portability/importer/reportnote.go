package importer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/notes"
)

// The conversion report is an ordinary note of tables, so it can be read, searched and kept
// like any other note. It lists what needed attention and never repeats note content.

const maxReportRows = 200

// kindMeaning explains each finding in words a person can act on.
var kindMeaning = map[string]string{
	"unresolved-link":      "A link to a note or file that is not in the import; kept as text.",
	"unresolved-image":     "An image that is not in the import.",
	"unresolved-embed":     "An embedded file or note that is not in the import.",
	"heading-link":         "A link to a heading in the same note; kept as text.",
	"unsafe-link":          "A link with an unsupported or malformed address; kept as text.",
	"image-not-inline":     "Images are attached to the note instead of shown inline.",
	"file-link":            "Linked files are attached to the note instead of linked.",
	"embed":                "Embedded files are attached to the note instead of shown inline.",
	"note-embed":           "An embedded note became a link.",
	"remote-image":         "Remote images are never fetched; they stay as links.",
	"front-matter":         "Front matter Mindmax does not use is kept at the end of the note.",
	"asset-missing":        "A referenced file was not in the zip.",
	"asset-rejected":       "A file type or name Mindmax does not accept as an attachment.",
	"asset-too-large":      "A file over the attachment size limit.",
	"asset-quota":          "The attachment limits for this account or note were reached.",
	"asset-unreadable":     "A file in the zip could not be read.",
	"asset-failed":         "A file could not be attached; try again later.",
	"file-too-large":       "A Markdown file too large to import as one note; the note was left empty.",
	"not-converted":        "A file whose content could not be converted; the note was left empty.",
	"missing-file":         "A planned file was not in the zip.",
	"edited-during-import": "The note changed while importing, so its content was not replaced.",
	"database-as-table":    "A Notion database became a table note; its rows' pages nest under it and the full CSV is attached. Views, filters, formulas and relations are not kept.",
	"database-truncated":   "A Notion database had more than 8 columns or 5,000 rows; the table shows the first ones and the attached CSV has everything.",
	"already-imported":     "A Notion page that an earlier import already brought in; this import made another copy.",
	"history-restored":     "Earlier versions of the note were restored into its history (with the time of the restore).",
	"history-skipped":      "Earlier versions this server does not accept were left out of the note's history.",
	"meeting-restored":     "A meeting's transcript and minutes were restored; its audio is not in archives.",
	"meeting-unreadable":   "A meeting in the archive could not be read.",
	"checksum-mismatch":    "A file in the archive is missing or does not match its checksum; it was left out.",
	"archive-entry-lost":   "A note in the archive is missing or altered and was not restored.",
}

func reportCell(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r == 0 {
			return -1
		}
		return r
	}, s)), " ")
	if utf8.RuneCountInString(s) > 500 {
		s = string([]rune(s)[:500]) + "…"
	}
	return s
}

func para(text string) map[string]any {
	n := map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}}
	if text = reportCell(text); text != "" {
		n["content"] = []any{map[string]any{"type": "text", "text": text}}
	}
	return n
}

func heading(text string) map[string]any {
	return map[string]any{"type": "heading", "attrs": map[string]any{"id": notes.NewID(), "level": 2}, "content": []any{map[string]any{"type": "text", "text": text}}}
}

func table(header []string, rows [][]string) map[string]any {
	cell := func(kind, text string) map[string]any {
		return map[string]any{"type": kind, "attrs": map[string]any{"colspan": 1, "rowspan": 1, "colwidth": nil}, "content": []any{para(text)}}
	}
	out := []any{}
	h := []any{}
	for _, t := range header {
		h = append(h, cell("tableHeader", t))
	}
	out = append(out, map[string]any{"type": "tableRow", "content": h})
	for _, r := range rows {
		cells := []any{}
		for _, t := range r {
			cells = append(cells, cell("tableCell", t))
		}
		out = append(out, map[string]any{"type": "tableRow", "content": cells})
	}
	return map[string]any{"type": "table", "content": out}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// informational findings describe how Mindmax represented content that converted as intended. They
// stay in the report but do not count as needing review.
var informational = map[string]bool{
	"image-not-inline": true, "file-link": true, "embed": true, "note-embed": true,
	"remote-image": true, "front-matter": true, "history-restored": true, "meeting-restored": true, "database-as-table": true,
}

// needsReview counts the occurrences a person may want to look at.
func needsReview(counts map[string]int) int {
	n := 0
	for k, c := range counts {
		if !informational[k] {
			n += c
		}
	}
	return n
}

// reportNote returns the title and document for a finished import.
func reportNote(sourceName string, rep *Report) (string, json.RawMessage, error) {
	needs := needsReview(rep.Counts)
	blocks := []any{
		para(fmt.Sprintf("%s imported from %s (%s, %s). %s.",
			plural(rep.Notes, "note", "notes"), sourceName, plural(rep.Folders, "folder", "folders"),
			plural(rep.Attached, "attached file", "attached files"), plural(needs, "item needs review", "items need review"))),
		para("Original files were not changed. To undo this import, use Undo import in Settings; it moves exactly these notes to Trash."),
	}
	for _, section := range []struct {
		title string
		info  bool
	}{{"What needs review", false}, {"Changed on import", true}} {
		kinds := []string{}
		for k := range rep.Counts {
			if informational[k] == section.info {
				kinds = append(kinds, k)
			}
		}
		if len(kinds) == 0 {
			continue
		}
		sort.Slice(kinds, func(i, j int) bool {
			if rep.Counts[kinds[i]] != rep.Counts[kinds[j]] {
				return rep.Counts[kinds[i]] > rep.Counts[kinds[j]]
			}
			return kinds[i] < kinds[j]
		})
		rows := [][]string{}
		for _, k := range kinds {
			meaning := kindMeaning[k]
			if meaning == "" {
				meaning = k
			}
			rows = append(rows, []string{meaning, fmt.Sprint(rep.Counts[k])})
		}
		blocks = append(blocks, heading(section.title), table([]string{"Finding", "Count"}, rows))
	}
	if len(rep.Entries) > 0 {
		rows := [][]string{}
		for i, e := range rep.Entries {
			if i == maxReportRows {
				break
			}
			rows = append(rows, []string{e.Path, e.Kind, e.Detail})
		}
		blocks = append(blocks, heading("Where"), table([]string{"File", "Finding", "Detail"}, rows))
		if len(rep.Entries) > maxReportRows || rep.Truncated {
			blocks = append(blocks, para("Only the first entries are listed; the counts above are complete."))
		}
	}
	if len(rep.Skipped) > 0 {
		counts := map[string]int{}
		for _, s := range rep.Skipped {
			counts[s.Reason]++
		}
		why := map[string]string{"system-file": "Operating-system files", "tool-folder": "Tool folders such as .obsidian or .git", "file-too-large": "Files over the attachment size limit"}
		reasons := make([]string, 0, len(counts))
		for r := range counts {
			reasons = append(reasons, r)
		}
		sort.Strings(reasons)
		rows := [][]string{}
		for _, r := range reasons {
			label := why[r]
			if label == "" {
				label = r
			}
			rows = append(rows, []string{label, fmt.Sprint(counts[r])})
		}
		blocks = append(blocks, heading("Skipped"), table([]string{"Kind", "Files"}, rows))
	}
	raw, err := json.Marshal(map[string]any{"type": "doc", "content": blocks})
	if err != nil {
		return "", nil, err
	}
	title := "Import report — " + reportCell(sourceName)
	if r := []rune(title); len(r) > 300 {
		title = string(r[:300])
	}
	return title, raw, nil
}
