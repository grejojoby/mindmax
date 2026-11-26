// Package notion adapts a Notion "Markdown & CSV" export to the Markdown import pipeline. Notion names
// every page and folder "<Title> <32-hex page ID>", pairs a page file with a folder of the same name for
// its sub-pages, and writes each database as "<Title> <ID>.csv" (plus "<Title> <ID>_all.csv") next to a
// folder holding one Markdown page per row.
package notion

import (
	"bytes"
	"encoding/csv"
	"path"
	"regexp"
	"strings"
)

var idSuffix = regexp.MustCompile(` ([0-9a-f]{32})$`)

func stem(name string) (string, string) {
	ext := path.Ext(name)
	if ext != ".md" && ext != ".csv" {
		ext = ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// PageID returns the Notion page ID at the end of a file or folder name, or "".
func PageID(name string) string {
	s, _ := stem(path.Base(name))
	s = strings.TrimSuffix(s, "_all")
	if m := idSuffix.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// CleanName removes the page ID from a file or folder name, keeping the extension.
func CleanName(name string) string {
	s, ext := stem(name)
	clean := strings.TrimSpace(idSuffix.ReplaceAllString(s, ""))
	if clean == "" {
		return name
	}
	return clean + ext
}

// Detect reports whether the paths look like a Notion export: at least one Markdown or CSV file, and
// most Markdown files, carry a page ID.
func Detect(paths []string) bool {
	md, tagged := 0, 0
	for _, p := range paths {
		_, ext := stem(path.Base(p))
		if ext == "" {
			continue
		}
		if ext == ".md" {
			md++
		}
		if PageID(p) != "" {
			tagged++
		}
	}
	return tagged > 0 && tagged*2 >= md
}

// Prepare adds a virtual "<db>.md" for every database CSV that has no page file of its own, so the
// database becomes a note (a table) whose rows' pages nest under it. It returns the paths to plan and,
// for each virtual page, the CSV to read. "_all.csv" is used only when the plain CSV is missing.
func Prepare(paths []string) ([]string, map[string]string) {
	have := map[string]bool{}
	for _, p := range paths {
		have[p] = true
	}
	out := append([]string(nil), paths...)
	csvFor := map[string]string{}
	for _, p := range paths {
		if path.Ext(p) != ".csv" {
			continue
		}
		base := strings.TrimSuffix(p, ".csv")
		if strings.HasSuffix(base, "_all") {
			plain := strings.TrimSuffix(base, "_all")
			if have[plain+".csv"] {
				continue
			}
			base = plain
		}
		page := base + ".md"
		if have[page] || csvFor[page] != "" {
			continue
		}
		csvFor[page] = p
		out = append(out, page)
	}
	return out, csvFor
}

// Table limits match the note schema (8 columns, 5000 rows).
const maxColumns, maxRows = 8, 5000

func cell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer(`\`, `\\`, "|", `\|`).Replace(s)
}

// CSVMarkdown renders a database CSV as a Markdown page: the title and a GFM table. truncated is true
// when columns or rows were cut to the note limits; the full CSV is kept as an attachment by the caller.
func CSVMarkdown(title string, data []byte) (md string, truncated bool, ok bool) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.LazyQuotes, r.FieldsPerRecord = true, -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return "", false, false
	}
	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}
	if width == 0 {
		return "", false, false
	}
	if width > maxColumns {
		width, truncated = maxColumns, true
	}
	if len(rows) > maxRows+1 {
		rows, truncated = rows[:maxRows+1], true
	}
	var sb strings.Builder
	sb.WriteString("# " + strings.NewReplacer("\n", " ", "\r", " ").Replace(title) + "\n\n")
	line := func(row []string) {
		sb.WriteString("|")
		for i := 0; i < width; i++ {
			v := ""
			if i < len(row) {
				v = cell(row[i])
			}
			if v == "" {
				v = " "
			}
			sb.WriteString(" " + v + " |")
		}
		sb.WriteString("\n")
	}
	line(rows[0])
	sb.WriteString("|" + strings.Repeat(" --- |", width) + "\n")
	for _, row := range rows[1:] {
		line(row)
	}
	return sb.String(), truncated, true
}
