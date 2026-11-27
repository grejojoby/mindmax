// Command progress joins the backlog (tasks/todo.md) with tasks/progress-status.json and prints the progress
// dashboard's data as JSON: {rows, meta}. Every backlog item needs a status; an unknown or missing one is an error.
//
//	go run ./scripts/progress > progress.json
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

type status struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

type row struct {
	ID     string `json:"id"`
	Phase  string `json:"phase"`
	Order  int    `json:"order"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Note   string `json:"note"`
}

var (
	heading = regexp.MustCompile(`^## (.+)$`)
	item    = regexp.MustCompile(`^- \[( |x)\] (\S+(?: \d)?) — (.*)$`)
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "progress:", err)
		os.Exit(1)
	}
}

func run() error {
	raw, err := os.ReadFile("tasks/progress-status.json")
	if err != nil {
		return err
	}
	var statuses map[string]json.RawMessage
	if err := json.Unmarshal(raw, &statuses); err != nil {
		return err
	}
	f, err := os.Open("tasks/todo.md")
	if err != nil {
		return err
	}
	defer f.Close()
	valid := map[string]bool{"qualified": true, "built": true, "partial": true, "blocked": true, "todo": true, "deferred": true}
	var rows []row
	seen := map[string]bool{}
	phase := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := heading.FindStringSubmatch(line); m != nil {
			phase = m[1]
			continue
		}
		m := item.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		id := m[2]
		var st status
		if s, ok := statuses[id]; !ok || json.Unmarshal(s, &st) != nil || !valid[st.Status] {
			return fmt.Errorf("%s needs a valid status in tasks/progress-status.json", id)
		}
		if m[1] == "x" {
			st.Status = "qualified"
		} else if st.Status == "qualified" {
			return fmt.Errorf("%s is marked qualified but unchecked in tasks/todo.md", id)
		}
		seen[id] = true
		rows = append(rows, row{ID: id, Phase: phase, Order: len(rows) + 1, Title: title(m[3]), Status: st.Status, Note: st.Note})
	}
	if err := sc.Err(); err != nil {
		return err
	}
	for id := range statuses {
		if id != "_about" && !seen[id] {
			return fmt.Errorf("%s is in tasks/progress-status.json but not in tasks/todo.md", id)
		}
	}
	code, err := os.ReadFile("scripts/progress/main.go")
	if err != nil {
		return err
	}
	out := map[string]any{"rows": rows, "meta": []map[string]string{
		{"label": "Inputs", "value": "tasks/todo.md, tasks/progress-status.json"},
		{"label": "progress.go", "value": string(code), "type": "code", "lang": "go"},
	}}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

// title is the item's first sentence, without bold markers or links.
func title(text string) string {
	text = strings.ReplaceAll(text, "**", "")
	text = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`).ReplaceAllString(text, "$1")
	if i := strings.Index(text, ". "); i > 0 {
		text = text[:i]
	}
	text = strings.TrimSuffix(strings.TrimSpace(text), ".")
	if r := []rune(text); len(r) > 110 {
		text = string(r[:107]) + "…"
	}
	return text
}
