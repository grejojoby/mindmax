// Package decisions is a derived, read-only index over the decisions in a member's notes: every `decision` block
// and the structured conclusions stored on meeting minutes. A decision lives where it was written; nothing here is a
// second copy and there is no table. Design: docs/design/decisions-callouts-storyboard.md, contract: docs/decisions-contract.md.
package decisions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

const (
	maxDecisions = 2000
	maxTextRune  = 500
)

var kinds = []string{"decision", "conditional", "rejected", "proposal", "open"}

func validKind(k string) bool { return slices.Contains(kinds, k) }

type Handler struct{ db *database.DB }

func New(db *database.DB) *Handler { return &Handler{db: db} }

// Source says where a decision lives: a note, or a meeting (then noteId is the minutes note, or the host note).
type Source struct {
	Type         string `json:"type"`
	NoteID       string `json:"noteId"`
	NoteTitle    string `json:"noteTitle"`
	MeetingID    string `json:"meetingId,omitempty"`
	MeetingTitle string `json:"meetingTitle,omitempty"`
}

// Link points at the later decision that replaced this one.
type Link struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Date string `json:"date"`
}

type Decision struct {
	ID            string  `json:"id"`
	Kind          string  `json:"kind"`
	Text          string  `json:"text"`
	Condition     *string `json:"condition"`
	Replaces      *string `json:"replaces"`
	Date          string  `json:"date"`
	Source        Source  `json:"source"`
	ReplacedBy    *Link   `json:"replacedBy"`
	AlsoInMinutes bool    `json:"alsoInMinutes"`
}

type node = map[string]any

func children(n node) []any { c, _ := n["content"].([]any); return c }
func attrs(n node) node     { a, _ := n["attrs"].(node); return a }
func str(v any) string      { s, _ := v.(string); return s }

func textOf(n node, sb *strings.Builder) {
	switch n["type"] {
	case "text":
		sb.WriteString(str(n["text"]))
		return
	case "hardBreak":
		sb.WriteByte(' ')
		return
	}
	for _, c := range children(n) {
		if cn, ok := c.(node); ok {
			textOf(cn, sb)
		}
	}
}

// walk calls fn for every decision block in document order.
func walk(n node, fn func(d node)) {
	if n["type"] == "decision" {
		fn(n)
		return
	}
	for _, c := range children(n) {
		if cn, ok := c.(node); ok {
			walk(cn, fn)
		}
	}
}

// clean collapses whitespace and limits the text to 500 characters.
func clean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxTextRune {
		s = string(r[:maxTextRune]) + "…"
	}
	return s
}

// norm is the identity used for duplicates and chains: trimmed, whitespace collapsed, case ignored.
func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func optional(s string) *string {
	if s = clean(s); s == "" {
		return nil
	}
	return &s
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return len(s) == 10 && err == nil
}

// blockRows are the decisions written in one note. A block without a date takes the note's created date
// (the first stored revision, as the notes table keeps no created_at).
func blockRows(noteID, title string, created time.Time, doc node) []Decision {
	var out []Decision
	walk(doc, func(d node) {
		a := attrs(d)
		kind := str(a["kind"])
		if !validKind(kind) {
			return
		}
		var sb strings.Builder
		textOf(d, &sb)
		date := str(a["date"])
		if !validDate(date) {
			date = created.UTC().Format("2006-01-02")
		}
		out = append(out, Decision{
			ID: "note:" + noteID + ":" + str(a["id"]), Kind: kind, Text: clean(sb.String()),
			Condition: optional(str(a["condition"])), Replaces: optional(str(a["replaces"])), Date: date,
			Source: Source{Type: "note", NoteID: noteID, NoteTitle: title},
		})
	})
	return out
}

type conclusion struct {
	Kind      string  `json:"kind"`
	Text      string  `json:"text"`
	Condition *string `json:"condition"`
	Replaces  *string `json:"replaces"`
}

// meeting is one stored meeting with minutes. NoteID/NoteTitle is the note a row opens (the minutes note, else the host).
type meeting struct {
	ID, Title, Timezone   string
	Created               time.Time
	HostNote, MinutesNote string
	NoteID, NoteTitle     string
	Conclusions           []conclusion
}

// meetingDate is the meeting's day in its own time zone (UTC when the zone is unknown).
func meetingDate(created time.Time, timezone string) string {
	loc := time.UTC
	if l, err := time.LoadLocation(timezone); err == nil && timezone != "" {
		loc = l
	}
	return created.In(loc).Format("2006-01-02")
}

// filter limits the list; empty fields match everything. From and To are inclusive YYYY-MM-DD days.
type filter struct {
	Kinds    map[string]bool
	From, To string
}

func (f filter) keeps(d Decision) bool {
	return (len(f.Kinds) == 0 || f.Kinds[d.Kind]) && (f.From == "" || d.Date >= f.From) && (f.To == "" || d.Date <= f.To)
}

// assemble merges hand-written decisions and meeting conclusions, filters, sorts newest first, caps and links chains.
func assemble(hand []Decision, meetings []meeting, f filter) ([]Decision, bool) {
	// A block in the meeting's minutes note or host note with the same normalised text is the same decision written
	// twice: the hand-written row wins and says so.
	byNote := map[string]map[string]int{}
	for i, d := range hand {
		m := byNote[d.Source.NoteID]
		if m == nil {
			m = map[string]int{}
			byNote[d.Source.NoteID] = m
		}
		if _, ok := m[norm(d.Text)]; !ok {
			m[norm(d.Text)] = i
		}
	}
	rows := append([]Decision(nil), hand...)
	var extra []Decision
	for _, m := range meetings {
		date := meetingDate(m.Created, m.Timezone)
		for i, c := range m.Conclusions {
			text := clean(c.Text)
			if !validKind(c.Kind) || text == "" {
				continue
			}
			dup := false
			for _, note := range []string{m.MinutesNote, m.HostNote} {
				if at, ok := byNote[note][norm(text)]; ok && note != "" {
					rows[at].AlsoInMinutes = true
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			cond, rep := (*string)(nil), (*string)(nil)
			if c.Condition != nil {
				cond = optional(*c.Condition)
			}
			if c.Replaces != nil {
				rep = optional(*c.Replaces)
			}
			extra = append(extra, Decision{
				ID: fmt.Sprintf("meeting:%s:%d", m.ID, i), Kind: c.Kind, Text: text, Condition: cond, Replaces: rep, Date: date,
				Source: Source{Type: "meeting", NoteID: m.NoteID, NoteTitle: m.NoteTitle, MeetingID: m.ID, MeetingTitle: m.Title},
			})
		}
	}
	rows = append(rows, extra...)
	// Chains are drawn over every row, so a decision stays replaced when the filters hide the one that replaced it.
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date > rows[j].Date })
	link(rows)
	kept := rows[:0:0]
	for _, d := range rows {
		if f.keeps(d) {
			kept = append(kept, d)
		}
	}
	truncated := len(kept) > maxDecisions
	if truncated {
		kept = kept[:maxDecisions]
	}
	return kept, truncated
}

// link marks a decision replaced when a newer decision's `replaces` equals its text exactly (normalised). Rows are
// newest first, so the first replacer found is the newest; a cycle resolves because only an older row can be replaced.
func link(rows []Decision) {
	byText := map[string][]int{}
	for i, d := range rows {
		byText[norm(d.Text)] = append(byText[norm(d.Text)], i)
	}
	for i, d := range rows {
		if d.Replaces == nil || norm(*d.Replaces) == "" {
			continue
		}
		for _, j := range byText[norm(*d.Replaces)] {
			if j > i && rows[j].ReplacedBy == nil {
				rows[j].ReplacedBy = &Link{ID: d.ID, Text: d.Text, Date: d.Date}
			}
		}
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'):
			return false
		}
	}
	return true
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		failure(w, 401, "unauthorized", "Sign in to continue.")
		return
	}
	if strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/decisions"), "/") != "" {
		failure(w, 404, "not_found", "Not found.")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		failure(w, 405, "method", "Method not allowed.")
		return
	}
	h.list(w, r, p)
}

// projectCond keeps rows whose project column is in scope; the whole branch of a project counts (as search does).
func projectCond(col, project string, args *[]any) string {
	switch project {
	case "":
		return "true"
	case "none":
		return col + " IS NULL"
	}
	*args = append(*args, strings.ToLower(project))
	return fmt.Sprintf("%s IN (WITH RECURSIVE branch(id, depth) AS (SELECT $%d, 0 UNION ALL SELECT p.id, b.depth + 1 FROM mindmax_projects p JOIN branch b ON p.parent_id = b.id WHERE b.depth < 16) SELECT id FROM branch)", col, len(*args))
}

func parseFilter(r *http.Request) (f filter, project string, ok bool) {
	q := r.URL.Query()
	f.Kinds = map[string]bool{}
	for _, v := range q["kind"] {
		for k := range strings.SplitSeq(v, ",") {
			if k = strings.TrimSpace(k); k == "" {
				continue
			}
			if !validKind(k) {
				return f, "", false
			}
			f.Kinds[k] = true
		}
	}
	f.From, f.To = q.Get("from"), q.Get("to")
	if (f.From != "" && !validDate(f.From)) || (f.To != "" && !validDate(f.To)) {
		return f, "", false
	}
	project = q.Get("project")
	if project != "" && project != "none" && !validUUID(project) {
		return f, "", false
	}
	return f, project, true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	f, project, ok := parseFilter(r)
	if !ok {
		failure(w, 400, "invalid", "Check the kind, project and dates.")
		return
	}
	hand, meetings, err := h.load(r.Context(), p, project)
	if err != nil {
		failure(w, 503, "unavailable", "Decisions are unavailable. Try again shortly.")
		return
	}
	rows, truncated := assemble(hand, meetings, f)
	if rows == nil {
		rows = []Decision{}
	}
	reply(w, 200, map[string]any{"decisions": rows, "truncated": truncated})
}

const member = `EXISTS(SELECT 1 FROM mindmax_memberships s WHERE s.user_id=$1 AND s.workspace_id=$2)`

func (h *Handler) load(ctx context.Context, p identity.Principal, project string) ([]Decision, []meeting, error) {
	args := []any{p.UserID, p.WorkspaceID}
	cond := projectCond("n.project_id", project, &args)
	rows, err := h.db.Query(ctx, `SELECT n.id,n.title,
		COALESCE((SELECT min(v.updated_at) FROM mindmax_note_versions v WHERE v.owner_id=n.owner_id AND v.workspace_id=n.workspace_id AND v.note_id=n.id), n.updated_at),
		n.content
		FROM mindmax_notes n WHERE n.deleted_at IS NULL AND n.owner_id=$1 AND n.workspace_id=$2 AND n.content LIKE '%"decision"%' AND `+notes.OutsideTemplates("n.id")+` AND `+member+` AND `+cond+`
		ORDER BY n.updated_at DESC, n.id`, args...)
	if err != nil {
		return nil, nil, err
	}
	var hand []Decision
	for rows.Next() {
		var id, title string
		var created database.Time
		var raw []byte
		if err := rows.Scan(&id, &title, &created, &raw); err != nil {
			rows.Close()
			return nil, nil, err
		}
		var doc node
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		hand = append(hand, blockRows(id, title, created.Time, doc)...)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, nil, rows.Err()
	}

	// A meeting follows its host note: one whose host note is in the trash is left out and returns with it.
	args = []any{p.UserID, p.WorkspaceID}
	cond = projectCond("COALESCE(hn.project_id, mn.project_id)", project, &args)
	mrows, err := h.db.Query(ctx, `SELECT m.id,m.title,m.timezone,m.created_at,m.minutes,COALESCE(m.note_id,''),COALESCE(mn.id,''),
		COALESCE(mn.id,hn.id),COALESCE(mn.title,hn.title)
		FROM mindmax_meetings m
		LEFT JOIN mindmax_notes hn ON hn.id=m.note_id AND hn.owner_id=m.owner_id AND hn.workspace_id=m.workspace_id
		LEFT JOIN mindmax_notes mn ON mn.id=m.minutes_note_id AND mn.owner_id=m.owner_id AND mn.workspace_id=m.workspace_id AND mn.deleted_at IS NULL
		WHERE m.owner_id=$1 AND m.workspace_id=$2 AND m.minutes IS NOT NULL AND `+member+`
		AND (m.note_id IS NULL OR hn.deleted_at IS NULL) AND (mn.id IS NOT NULL OR hn.id IS NOT NULL) AND `+notes.OutsideTemplates("COALESCE(mn.id,hn.id)")+` AND `+cond+`
		ORDER BY m.created_at DESC, m.id`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer mrows.Close()
	var meetings []meeting
	for mrows.Next() {
		var m meeting
		var raw []byte
		var created database.Time
		if err := mrows.Scan(&m.ID, &m.Title, &m.Timezone, &created, &raw, &m.HostNote, &m.MinutesNote, &m.NoteID, &m.NoteTitle); err != nil {
			return nil, nil, err
		}
		m.Created = created.Time
		var minutes struct {
			Conclusions []conclusion `json:"conclusions"`
		}
		if json.Unmarshal(raw, &minutes) != nil || len(minutes.Conclusions) == 0 {
			continue
		}
		// Control characters never reach the page.
		for i := range minutes.Conclusions {
			minutes.Conclusions[i].Text = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, minutes.Conclusions[i].Text)
		}
		m.Conclusions = minutes.Conclusions
		meetings = append(meetings, m)
	}
	return hand, meetings, mrows.Err()
}
