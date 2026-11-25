// Package tasks is a derived index over the to-do items in a member's notes. A task lives in
// its note (a taskItem); this package lists them together and changes one item at a time
// through the same revision-checked writes notes use. Nothing here is a second copy.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxTasks    = 2000
	maxTextRune = 500
	sharedTitle = "Tasks"
)

type Handler struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Task is one to-do item and where it lives.
type Task struct {
	NoteID       string  `json:"noteId"`
	NoteTitle    string  `json:"noteTitle"`
	NoteRevision int64   `json:"noteRevision"`
	ItemID       string  `json:"itemId"`
	Text         string  `json:"text"`
	Checked      bool    `json:"checked"`
	Owner        *string `json:"owner"`
	Due          *string `json:"due"`
}

type node = map[string]any

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}
func unavailable(w http.ResponseWriter) {
	failure(w, 503, "unavailable", "Tasks are unavailable. Try again shortly.")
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

func children(n node) []any { c, _ := n["content"].([]any); return c }
func attrs(n node) node     { a, _ := n["attrs"].(node); return a }
func str(v any) string      { s, _ := v.(string); return s }

func textOf(n node, sb *strings.Builder) {
	if n["type"] == "text" {
		sb.WriteString(str(n["text"]))
		return
	}
	if n["type"] == "hardBreak" {
		sb.WriteByte(' ')
		return
	}
	for _, c := range children(n) {
		if cn, ok := c.(node); ok {
			textOf(cn, sb)
		}
	}
}

// walk calls fn for every taskItem in document order.
func walk(n node, fn func(item node)) {
	if n["type"] == "taskItem" {
		fn(n)
	}
	for _, c := range children(n) {
		if cn, ok := c.(node); ok {
			walk(cn, fn)
		}
	}
}

func taskOf(noteID, title string, revision int64, item node) Task {
	var sb strings.Builder
	textOf(item, &sb)
	text := strings.Join(strings.Fields(sb.String()), " ")
	if r := []rune(text); len(r) > maxTextRune {
		text = string(r[:maxTextRune]) + "…"
	}
	a := attrs(item)
	t := Task{NoteID: noteID, NoteTitle: title, NoteRevision: revision, ItemID: str(a["id"]), Text: text}
	t.Checked, _ = a["checked"].(bool)
	if s, ok := a["owner"].(string); ok {
		t.Owner = &s
	}
	if s, ok := a["due"].(string); ok {
		t.Due = &s
	}
	return t
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		failure(w, 401, "unauthorized", "Sign in to continue.")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/tasks"), "/")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		h.list(w, r, p)
	case rest == "" && r.Method == http.MethodPost:
		h.add(w, r, p)
	case rest == "":
		w.Header().Set("Allow", "GET, POST")
		failure(w, 405, "method", "Method not allowed.")
	default:
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || !validUUID(parts[0]) || !validUUID(parts[1]) {
			failure(w, 400, "invalid", "Invalid task.")
			return
		}
		if r.Method != http.MethodPatch {
			w.Header().Set("Allow", "PATCH")
			failure(w, 405, "method", "Method not allowed.")
			return
		}
		h.update(w, r, p, strings.ToLower(parts[0]), strings.ToLower(parts[1]))
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,title,revision,content FROM public.mindmax_notes WHERE deleted_at IS NULL AND owner_id=$1 AND workspace_id=$2 AND content::text LIKE '%taskItem%' AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2) ORDER BY updated_at DESC, id`, p.UserID, p.WorkspaceID)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	out := make([]Task, 0, 64)
	truncated := false
	for rows.Next() {
		var id, title string
		var rev int64
		var raw []byte
		if rows.Scan(&id, &title, &rev, &raw) != nil {
			unavailable(w)
			return
		}
		var doc node
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		walk(doc, func(item node) {
			if len(out) >= maxTasks {
				truncated = true
				return
			}
			out = append(out, taskOf(id, title, rev, item))
		})
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"tasks": out, "truncated": truncated})
}

type patch struct {
	Revision int64           `json:"revision"`
	Checked  *bool           `json:"checked"`
	Owner    json.RawMessage `json:"owner"`
	Due      json.RawMessage `json:"due"`
}

// setOptional applies an owner/due change: absent leaves it, null clears it, a string sets it.
func setOptional(a node, key string, raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	if string(raw) == "null" {
		a[key] = nil
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return errors.New("invalid")
	}
	a[key] = s
	return nil
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request, p identity.Principal, noteID, itemID string) {
	var in patch
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || in.Revision < 1 || (in.Checked == nil && in.Owner == nil && in.Due == nil) {
		failure(w, 400, "invalid", "Send the note revision and what to change.")
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback(ctx)
	var title string
	var rev int64
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT title,revision,content FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, noteID, p.UserID, p.WorkspaceID).Scan(&title, &rev, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		failure(w, 404, "not_found", "Task not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if rev != in.Revision {
		failure(w, 409, "conflict", "This note changed. Review it before changing this task.")
		return
	}
	var doc node
	if json.Unmarshal(raw, &doc) != nil {
		unavailable(w)
		return
	}
	var found *node
	var bad bool
	walk(doc, func(item node) {
		if found != nil || strings.ToLower(str(attrs(item)["id"])) != itemID {
			return
		}
		found = &item
		a := attrs(item)
		if in.Checked != nil {
			a["checked"] = *in.Checked
		}
		if setOptional(a, "owner", in.Owner) != nil || setOptional(a, "due", in.Due) != nil {
			bad = true
		}
	})
	if found == nil {
		failure(w, 404, "not_found", "Task not found.")
		return
	}
	if bad {
		failure(w, 422, "invalid", "That owner or date is not valid.")
		return
	}
	content, _ := json.Marshal(doc)
	newRev, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, noteID, in.Revision, title, content)
	if err != nil {
		failure(w, 422, "invalid", "That owner or date is not valid.")
		return
	}
	if !ok {
		failure(w, 409, "conflict", "This note changed. Review it before changing this task.")
		return
	}
	if tx.Commit(ctx) != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"task": taskOf(noteID, title, newRev, *found)})
}

type addInput struct {
	Text        string `json:"text"`
	Destination string `json:"destination"` // "shared" (default) or "today"
	Date        string `json:"date"`        // YYYY-MM-DD, the person's local day, for "today"
	ID          string `json:"id"`          // optional client-chosen item id: a replayed add returns the task it already made
}

func cleanText(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || utf8.RuneCountInString(s) > maxTextRune || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", false
	}
	return s, true
}

func newItem(text, id string) node {
	if id == "" {
		id = notes.NewID()
	}
	return node{"type": "taskItem", "attrs": node{"id": id, "checked": false}, "content": []any{
		node{"type": "paragraph", "attrs": node{"id": notes.NewID()}, "content": []any{node{"type": "text", "text": text}}},
	}}
}

// appendItem adds an item to the last task list of doc, or starts a new list at its end.
func appendItem(doc node, item node) {
	blocks := children(doc)
	if n := len(blocks); n > 0 {
		if last, ok := blocks[n-1].(node); ok && last["type"] == "taskList" {
			last["content"] = append(children(last), item)
			return
		}
	}
	list := node{"type": "taskList", "attrs": node{"id": notes.NewID()}, "content": []any{item}}
	doc["content"] = append(blocks, list)
}

func (h *Handler) add(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in addInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		failure(w, 400, "invalid", "Send the task text.")
		return
	}
	text, ok := cleanText(in.Text)
	if !ok {
		failure(w, 422, "invalid", "A task needs 1 to 500 characters of text.")
		return
	}
	if in.ID != "" {
		in.ID = strings.ToLower(in.ID)
		if !validUUID(in.ID) {
			failure(w, 422, "invalid", "The task id is not valid.")
			return
		}
		if t, found, err := h.existing(r.Context(), p, in.ID); err != nil {
			unavailable(w)
			return
		} else if found {
			reply(w, 200, map[string]any{"task": t})
			return
		}
	}
	title := sharedTitle
	parentTitle := ""
	switch in.Destination {
	case "", "shared":
	case "today":
		day, err := time.Parse("2006-01-02", in.Date)
		if err != nil {
			failure(w, 422, "invalid", "Send today's date as YYYY-MM-DD.")
			return
		}
		parentTitle, title = sharedTitle, sharedTitle+" · "+day.Format("2 Jan 2006")
	default:
		failure(w, 422, "invalid", "Unknown destination.")
		return
	}
	ctx := r.Context()
	var task Task
	for attempt := 0; attempt < 3; attempt++ {
		t, done, err := h.addOnce(ctx, p, parentTitle, title, newItem(text, in.ID))
		if err != nil {
			unavailable(w)
			return
		}
		if done {
			task = t
			reply(w, 201, map[string]any{"task": task})
			return
		}
	}
	failure(w, 409, "conflict", "The Tasks note changed while adding. Try again.")
}

// existing finds a live task item with this id, so a retried add after a lost reply changes nothing.
func (h *Handler) existing(ctx context.Context, p identity.Principal, itemID string) (Task, bool, error) {
	rows, err := h.pool.Query(ctx, `SELECT id::text,title,revision,content FROM public.mindmax_notes WHERE deleted_at IS NULL AND owner_id=$1 AND workspace_id=$2 AND content::text LIKE '%'||$3||'%'`, p.UserID, p.WorkspaceID, itemID)
	if err != nil {
		return Task{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		var rev int64
		var raw []byte
		if err := rows.Scan(&id, &title, &rev, &raw); err != nil {
			return Task{}, false, err
		}
		var doc node
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		var found *Task
		walk(doc, func(item node) {
			if str(attrs(item)["id"]) == itemID {
				t := taskOf(id, title, rev, item)
				found = &t
			}
		})
		if found != nil {
			return *found, true, nil
		}
	}
	return Task{}, false, rows.Err()
}

// findOrCreate returns the live note with this title under parent (top level when parent is ""),
// creating it with an empty body when missing.
func (h *Handler) findNote(ctx context.Context, tx pgx.Tx, p identity.Principal, parentID, title string) (id string, rev int64, raw []byte, err error) {
	var parent any
	if parentID != "" {
		parent = parentID
	}
	err = tx.QueryRow(ctx, `SELECT id::text,revision,content FROM public.mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND deleted_at IS NULL AND title=$3 AND parent_id IS NOT DISTINCT FROM $4::uuid ORDER BY id LIMIT 1`, p.UserID, p.WorkspaceID, title, parent).Scan(&id, &rev, &raw)
	return
}

func (h *Handler) addOnce(ctx context.Context, p identity.Principal, parentTitle, title string, item node) (Task, bool, error) {
	var zero Task
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return zero, false, err
	}
	defer tx.Rollback(ctx)
	// One add at a time per account: two first-ever adds (say, two devices flushing offline queues) would
	// otherwise both find no Tasks note and each create one. The lock is released at commit or rollback.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mindmax-tasks-add:'||$1::text||':'||$2::text, 0))`, p.UserID, p.WorkspaceID); err != nil {
		return zero, false, err
	}
	parentID := ""
	if parentTitle != "" || title == sharedTitle {
		// The shared note: find it, or create it holding the new item.
		id, rev, raw, err := h.findNote(ctx, tx, p, "", sharedTitle)
		if errors.Is(err, pgx.ErrNoRows) {
			if parentTitle != "" { // a day note needs the shared note first
				empty, _ := json.Marshal(node{"type": "doc", "content": []any{node{"type": "paragraph", "attrs": node{"id": notes.NewID()}}}})
				if parentID, _, err = notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, "", sharedTitle, empty); err != nil {
					return zero, false, err
				}
			} else {
				doc := node{"type": "doc", "content": []any{}}
				appendItem(doc, item)
				body, _ := json.Marshal(doc)
				nid, nrev, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, "", sharedTitle, body)
				if err != nil {
					return zero, false, err
				}
				return commit(ctx, tx, taskOf(nid, sharedTitle, nrev, item))
			}
		} else if err != nil {
			return zero, false, err
		} else if parentTitle == "" {
			return h.appendTo(ctx, tx, p, id, sharedTitle, rev, raw, item)
		} else {
			parentID = id
		}
	}
	id, rev, raw, err := h.findNote(ctx, tx, p, parentID, title)
	if errors.Is(err, pgx.ErrNoRows) {
		doc := node{"type": "doc", "content": []any{}}
		appendItem(doc, item)
		body, _ := json.Marshal(doc)
		nid, nrev, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, parentID, title, body)
		if err != nil {
			return zero, false, err
		}
		return commit(ctx, tx, taskOf(nid, title, nrev, item))
	}
	if err != nil {
		return zero, false, err
	}
	return h.appendTo(ctx, tx, p, id, title, rev, raw, item)
}

func (h *Handler) appendTo(ctx context.Context, tx pgx.Tx, p identity.Principal, id, title string, rev int64, raw []byte, item node) (Task, bool, error) {
	var zero Task
	var doc node
	if err := json.Unmarshal(raw, &doc); err != nil {
		return zero, false, err
	}
	appendItem(doc, item)
	body, _ := json.Marshal(doc)
	newRev, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, id, rev, title, body)
	if err != nil || !ok {
		return zero, false, err
	}
	return commit(ctx, tx, taskOf(id, title, newRev, item))
}

func commit(ctx context.Context, tx pgx.Tx, t Task) (Task, bool, error) {
	if err := tx.Commit(ctx); err != nil {
		return Task{}, false, err
	}
	return t, true, nil
}
