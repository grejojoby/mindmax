// Package projects serves personal projects (P7.1, docs/projects-contract.md): named groups of top-level notes whose
// sub-notes (and so their meetings) follow them. Every row is scoped by the signed-in person and workspace.
package projects

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

const (
	maxNameChars   = 200
	maxProjects    = 500
	previewTitles  = 5
	requestTimeout = 30 * time.Second
)

// Handler serves /api/v1/projects.
type Handler struct {
	Pool *database.DB
}

// Project is one project as the API returns it.
type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Revision  int64  `json:"revision"`
	Archived  bool   `json:"archived"`
	NoteCount int    `json:"noteCount"`
	// ParentID is the project this one sits in, or null at the top level (nested projects, 30 November 2026).
	ParentID  *string   `json:"parentId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Routes serves /api/v1/projects behind session (which checks the session, origin and JSON requests).
func (h *Handler) Routes(session func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, f func(context.Context, http.ResponseWriter, *http.Request, identity.Principal)) {
		mux.Handle(pattern, session(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			p, ok := identity.PrincipalFromContext(r.Context())
			if !ok {
				fail(w, 401, "unauthorized", "Sign in to continue.")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
			defer cancel()
			f(ctx, w, r, p)
		})))
	}
	route("GET /api/v1/projects", h.list)
	route("POST /api/v1/projects", h.create)
	route("POST /api/v1/projects/assign", h.assign)
	route("PUT /api/v1/projects/order", h.order)
	route("PATCH /api/v1/projects/{id}", h.update)
	route("GET /api/v1/projects/{id}/delete-preview", h.deletePreview)
	route("POST /api/v1/projects/{id}/delete", h.delete)
	route("GET /api/v1/projects/assign-preview", h.assignPreview)
	route("GET /api/v1/projects/note-map", h.noteMap)
	route("GET /api/v1/projects/{id}/shares", h.listGrants)
	route("POST /api/v1/projects/{id}/shares", h.grant)
	route("DELETE /api/v1/projects/{id}/shares/{share}", h.revokeGrant)
	mux.HandleFunc("/api/v1/projects/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "not_found", "Not found.") })
	return mux
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}

func unavailable(w http.ResponseWriter) {
	fail(w, 503, "unavailable", "Projects are unavailable right now. Try again.")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		fail(w, 400, "invalid", "Invalid request.")
		return false
	}
	return true
}

func validID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f'):
			return false
		}
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(r.PathValue("id"))
	if !validID(id) {
		fail(w, 404, "not_found", "Not found.")
		return "", false
	}
	return id, true
}

// cleanName trims a project name and checks its length and characters.
func cleanName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if !utf8.ValidString(s) || n < 1 || n > maxNameChars {
		return "", false
	}
	for _, c := range s {
		if unicode.IsControl(c) {
			return "", false
		}
	}
	return s, true
}

const projectColumns = `p.id,p.name,p.revision,p.archived_at IS NOT NULL,
	(SELECT count(*) FROM mindmax_notes n WHERE n.project_id=p.id AND n.owner_id=p.owner_id AND n.workspace_id=p.workspace_id AND n.deleted_at IS NULL),
	p.created_at,p.updated_at,p.parent_id`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var pr Project
	var created, updated database.Time
	err := row.Scan(&pr.ID, &pr.Name, &pr.Revision, &pr.Archived, &pr.NoteCount, &created, &updated, &pr.ParentID)
	pr.CreatedAt, pr.UpdatedAt = created.Time.UTC(), updated.Time.UTC()
	return pr, err
}

func load(ctx context.Context, q *database.Tx, p identity.Principal, id string) (Project, error) {
	sql := `SELECT ` + projectColumns + ` FROM mindmax_projects p WHERE p.id=$1 AND p.owner_id=$2 AND p.workspace_id=$3`
	return scanProject(q.QueryRow(ctx, sql, id, p.UserID, p.WorkspaceID))
}

func (h *Handler) list(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rows, err := h.Pool.Query(ctx, `SELECT `+projectColumns+` FROM mindmax_projects p WHERE p.owner_id=$1 AND p.workspace_id=$2 ORDER BY p.position NULLS LAST, lower(p.name), p.created_at, p.id`, p.UserID, p.WorkspaceID)
	if err != nil {
		unavailable(w)
		return
	}
	list, err := database.Collect(rows, func(r *sql.Rows) (Project, error) { return scanProject(r) })
	if err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"projects": list})
}

// create is idempotent on the client-chosen id: repeating the same request returns the project it made.
func (h *Handler) create(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		ID       string  `json:"id"`
		Name     string  `json:"name"`
		ParentID *string `json:"parentId"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.ID = strings.ToLower(in.ID)
	name, ok := cleanName(in.Name)
	if !validID(in.ID) || !ok {
		fail(w, 400, "invalid", "Give the project a name of up to 200 characters.")
		return
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var member string
	if err = tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member); err != nil {
		unavailable(w)
		return
	}
	if existing, err := load(ctx, tx, p, in.ID); err == nil {
		if existing.Name != name {
			fail(w, 409, "conflict", "A different project already uses this id.")
			return
		}
		reply(w, 200, existing)
		return
	} else if !errors.Is(err, database.ErrNoRows) {
		unavailable(w)
		return
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM mindmax_projects WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&count); err != nil {
		unavailable(w)
		return
	}
	if count >= maxProjects {
		fail(w, 409, "limit", "You have reached the limit of 500 projects. Delete one first.")
		return
	}
	if in.ParentID != nil {
		parent := strings.ToLower(*in.ParentID)
		in.ParentID = &parent
		if code, msg := placeable(ctx, tx, p, "", parent); code != 0 {
			fail(w, code, "invalid_parent", msg)
			return
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO mindmax_projects(id,owner_id,workspace_id,name,parent_id) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO NOTHING`, in.ID, p.UserID, p.WorkspaceID, name, in.ParentID)
	if err != nil {
		unavailable(w)
		return
	}
	if n, _ := tag.RowsAffected(); n == 0 { // the id belongs to someone else
		fail(w, 409, "conflict", "A different project already uses this id.")
		return
	}
	pr, err := load(ctx, tx, p, in.ID)
	if err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, pr) // 200 like the first save of a note; a repeat returns the same project
}

func changed(w http.ResponseWriter, current Project) {
	reply(w, 409, map[string]any{"code": "changed", "error": "This project changed elsewhere. Reload and try again.", "project": current})
}

// update renames, archives or restores a project when it is still at expectedRevision.
func (h *Handler) update(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ExpectedRevision int64   `json:"expectedRevision"`
		Name             *string `json:"name"`
		Archived         *bool   `json:"archived"`
		// Parent moves the project: a project ID, or null for the top level. Absent leaves it where it is.
		Parent json.RawMessage `json:"parentId"`
	}
	if !decode(w, r, &in) {
		return
	}
	var name string
	if in.Name != nil {
		if name, ok = cleanName(*in.Name); !ok {
			fail(w, 400, "invalid", "Give the project a name of up to 200 characters.")
			return
		}
	}
	moving, toParent := len(in.Parent) > 0, (*string)(nil)
	if moving && string(in.Parent) != "null" {
		var s string
		if json.Unmarshal(in.Parent, &s) != nil || !validID(strings.ToLower(s)) {
			fail(w, 400, "invalid", "Invalid request.")
			return
		}
		s = strings.ToLower(s)
		toParent = &s
	}
	if in.ExpectedRevision < 1 || (in.Name == nil && in.Archived == nil && !moving) {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	current, err := load(ctx, tx, p, id)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This project no longer exists.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if current.Revision != in.ExpectedRevision {
		changed(w, current)
		return
	}
	if moving && !sameParent(current.ParentID, toParent) {
		if toParent != nil {
			if code, msg := placeable(ctx, tx, p, id, *toParent); code != 0 {
				fail(w, code, "invalid_parent", msg)
				return
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE mindmax_projects SET parent_id=$2, position=NULL, revision=revision+1, updated_at=mm_now() WHERE id=$1`, id, toParent); err != nil {
			unavailable(w)
			return
		}
		current.Revision++
	}
	if (in.Name == nil || name == current.Name) && (in.Archived == nil || *in.Archived == current.Archived) {
		if moving {
			pr, err := load(ctx, tx, p, id)
			if err != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			reply(w, 200, pr)
			return
		}
		reply(w, 200, current)
		return
	}
	if in.Name == nil {
		name = current.Name
	}
	archived := current.Archived
	if in.Archived != nil {
		archived = *in.Archived
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_projects SET name=$2, archived_at=CASE WHEN $3 THEN coalesce(archived_at,mm_now()) END,
			revision=revision+1, updated_at=mm_now() WHERE id=$1`, id, name, archived); err != nil {
		unavailable(w)
		return
	}
	// Archiving or restoring a parent does the same to its whole branch (rule 3).
	if in.Archived != nil && archived != current.Archived {
		if _, err = tx.Exec(ctx, `UPDATE mindmax_projects SET archived_at=CASE WHEN $2 THEN coalesce(archived_at,mm_now()) END,
				revision=revision+1, updated_at=mm_now()
			WHERE id IN (`+projectBranch("$1")+`) AND id<>$1 AND (archived_at IS NOT NULL)<>$2`, id, archived); err != nil {
			unavailable(w)
			return
		}
	}
	pr, err := load(ctx, tx, p, id)
	if err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, pr)
}

// Preview is what deleting a project would affect.
type Preview struct {
	Project      Project  `json:"project"`
	MeetingNotes int      `json:"meetingNotes"`
	Titles       []string `json:"titles"`
}

func (h *Handler) deletePreview(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tx, err := h.Pool.BeginRead(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	pr, err := load(ctx, tx, p, id)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This project no longer exists.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	out := Preview{Project: pr, Titles: []string{}}
	if err = tx.QueryRow(ctx, `SELECT count(DISTINCT m.note_id) FROM mindmax_meetings m JOIN mindmax_notes n ON n.id=m.note_id AND n.owner_id=m.owner_id AND n.workspace_id=m.workspace_id
			WHERE n.project_id=$1 AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL`, id, p.UserID, p.WorkspaceID).Scan(&out.MeetingNotes); err != nil {
		unavailable(w)
		return
	}
	rows, err := tx.Query(ctx, `SELECT title FROM mindmax_notes WHERE project_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL AND parent_id IS NULL
			ORDER BY updated_at DESC, id LIMIT $4`, id, p.UserID, p.WorkspaceID, previewTitles)
	if err != nil {
		unavailable(w)
		return
	}
	if out.Titles, err = database.Collect(rows, func(r *sql.Rows) (string, error) { var v string; return v, r.Scan(&v) }); err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, out)
}

// delete removes a project after moving its notes to No project ("unassign") or to the Trash ("trash", deepest
// first so each note can be restored on its own). Notes already in the Trash simply leave the project.
func (h *Handler) delete(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ExpectedRevision int64  `json:"expectedRevision"`
		Contents         string `json:"contents"`
		// Subprojects is required when the project has sub-projects (rule 4): "lift" moves them up a level, "delete"
		// deletes the whole branch with the same contents choice.
		Subprojects string `json:"subprojects"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ExpectedRevision < 1 || (in.Contents != "unassign" && in.Contents != "trash") || (in.Subprojects != "" && in.Subprojects != "lift" && in.Subprojects != "delete") {
		fail(w, 400, "invalid", "Choose whether to keep the notes or move them to the Trash.")
		return
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	current, err := load(ctx, tx, p, id)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This project no longer exists.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if current.Revision != in.ExpectedRevision {
		changed(w, current)
		return
	}
	var children int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM mindmax_projects WHERE parent_id=$1`, id).Scan(&children); err != nil {
		unavailable(w)
		return
	}
	if children > 0 && in.Subprojects == "" {
		fail(w, 409, "has_subprojects", "Choose whether to move this project's sub-projects up a level or delete them too.")
		return
	}
	// Deleting the branch: deepest projects first, each with the same choice for its notes.
	targets := []string{id}
	if children > 0 && in.Subprojects == "delete" {
		rows, err := tx.Query(ctx, `WITH RECURSIVE b(id, depth) AS (SELECT $1, 0 UNION ALL SELECT c.id, b.depth+1 FROM mindmax_projects c JOIN b ON c.parent_id=b.id WHERE b.depth < 16)
			SELECT id FROM b ORDER BY depth DESC, id`, id)
		if err != nil {
			unavailable(w)
			return
		}
		if targets, err = database.Collect(rows, func(r *sql.Rows) (string, error) { var v string; return v, r.Scan(&v) }); err != nil {
			unavailable(w)
			return
		}
	} else if children > 0 {
		if _, err = tx.Exec(ctx, `UPDATE mindmax_projects SET parent_id=$2, position=NULL, revision=revision+1, updated_at=mm_now() WHERE parent_id=$1`, id, current.ParentID); err != nil {
			unavailable(w)
			return
		}
	}
	affected := 0
	for _, target := range targets {
		n, err := h.emptyProject(ctx, tx, p, target, in.Contents)
		if err != nil {
			unavailable(w)
			return
		}
		affected += n
		if _, err = tx.Exec(ctx, `DELETE FROM mindmax_projects WHERE id=$1`, target); err != nil {
			unavailable(w)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"deleted": id, "contents": in.Contents, "notes": affected, "projects": len(targets)})
}

// emptyProject moves a project's notes to No project ("unassign") or to the Trash ("trash", deepest first so each
// note can be restored on its own) and reports how many notes changed.
func (h *Handler) emptyProject(ctx context.Context, tx *database.Tx, p identity.Principal, id, contents string) (int, error) {
	affected := 0
	if contents == "trash" {
		// Each top-level note goes to the trash with its sub-notes (notes.Trash takes the branch), so restoring one
		// brings its sub-notes back in place. The count below includes the sub-notes.
		var total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mindmax_notes WHERE project_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, p.UserID, p.WorkspaceID).Scan(&total); err != nil {
			return 0, err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM mindmax_notes WHERE project_id=$1 AND owner_id=$2 AND workspace_id=$3 AND parent_id IS NULL AND deleted_at IS NULL ORDER BY id`, id, p.UserID, p.WorkspaceID)
		if err != nil {
			return 0, err
		}
		ids, err := database.Collect(rows, func(r *sql.Rows) (string, error) { var v string; return v, r.Scan(&v) })
		if err != nil {
			return 0, err
		}
		for _, noteID := range ids {
			hash := sha256.Sum256([]byte("project-delete\x00" + id + "\x00" + noteID))
			if _, _, err = notes.Trash(ctx, tx, p.UserID, p.WorkspaceID, noteID, notes.NewID(), hash[:]); err != nil {
				return 0, err
			}
		}
		affected = total
	} else {
		tag, err := tx.Exec(ctx, `UPDATE mindmax_notes SET project_id=NULL WHERE project_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, p.UserID, p.WorkspaceID)
		if err != nil {
			return 0, err
		}
		n, _ := tag.RowsAffected()
		affected = int(n)
	}
	// Notes already in the Trash simply leave the project, as before.
	if _, err := tx.Exec(ctx, `UPDATE mindmax_notes SET project_id=NULL WHERE project_id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID); err != nil {
		return 0, err
	}
	return affected, nil
}

// assign moves a top-level note (with its sub-notes) into an active project, or out of every project (null).
func (h *Handler) assign(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		NoteID    string  `json:"noteId"`
		ProjectID *string `json:"projectId"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.NoteID = strings.ToLower(in.NoteID)
	if !validID(in.NoteID) {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	if in.ProjectID != nil {
		lower := strings.ToLower(*in.ProjectID)
		if !validID(lower) {
			fail(w, 400, "invalid", "Invalid request.")
			return
		}
		in.ProjectID = &lower
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	if in.ProjectID != nil {
		var archived bool
		err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, *in.ProjectID, p.UserID, p.WorkspaceID).Scan(&archived)
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404, "not_found", "This project no longer exists.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		if archived {
			fail(w, 409, "archived", "This project is archived. Restore it first.")
			return
		}
	}
	var parent *string
	err = tx.QueryRow(ctx, `SELECT parent_id FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, in.NoteID, p.UserID, p.WorkspaceID).Scan(&parent)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This note no longer exists.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if parent != nil {
		fail(w, 409, "sub_note", "A sub-note stays in its top-level note's project. Move it out of its parent first.")
		return
	}
	if _, err = notes.SetProject(ctx, tx, p.UserID, p.WorkspaceID, in.NoteID, in.ProjectID); err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"noteId": in.NoteID, "projectId": in.ProjectID})
}

// maxMapped bounds the note-to-project map a device caches for offline use (P7.5).
const maxMapped = 50000

// noteMap returns {notes: {noteId: projectId}} for the person's live notes that are in a project, so a device can
// filter its saved notes by project while offline. "truncated" is true past maxMapped notes.
func (h *Handler) noteMap(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rows, err := h.Pool.Query(ctx, `SELECT id, project_id FROM mindmax_notes
		WHERE owner_id=$1 AND workspace_id=$2 AND deleted_at IS NULL AND project_id IS NOT NULL ORDER BY id LIMIT $3`, p.UserID, p.WorkspaceID, maxMapped+1)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	out := map[string]string{}
	truncated := false
	for rows.Next() {
		if len(out) == maxMapped {
			truncated = true
			break
		}
		var id, project string
		if err := rows.Scan(&id, &project); err != nil {
			unavailable(w)
			return
		}
		out[id] = project
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"notes": out, "truncated": truncated})
}

// maxOrdered bounds one reorder request.
const maxOrdered = 500

// order stores the owner's sidebar order: {ids:[...]} lists projects first to last. IDs the owner does not have are
// ignored; projects left out keep no position and follow the listed ones by name. It changes no project revision,
// since the order is not part of a project's content. Replaying the same list is harmless.
func (h *Handler) order(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > maxOrdered {
		fail(w, 400, "invalid", "List the projects in order.")
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(in.IDs))
	for _, id := range in.IDs {
		id = strings.ToLower(id)
		if !validID(id) || seen[id] {
			fail(w, 400, "invalid", "List each project once.")
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var member string
	if err = tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member); err != nil {
		unavailable(w)
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_projects AS p SET position=NULL WHERE p.owner_id=$1 AND p.workspace_id=$2 AND p.position IS NOT NULL AND p.id NOT IN (SELECT value FROM json_each($3))`, p.UserID, p.WorkspaceID, database.JSONList(ids)); err != nil {
		unavailable(w)
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_projects AS p SET position=o.key FROM json_each($3) AS o
		WHERE p.id=o.value AND p.owner_id=$1 AND p.workspace_id=$2`, p.UserID, p.WorkspaceID, database.JSONList(ids)); err != nil {
		unavailable(w)
		return
	}
	if err = tx.Commit(); err != nil {
		unavailable(w)
		return
	}
	h.list(ctx, w, r, p)
}

// maxDepth is how many levels of projects may nest (a top-level project is level 1).
const maxDepth = 6

func sameParent(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// placeable checks that project id (empty for a new project) may sit under parent: the parent is the owner's, is not
// archived, is not the project or inside its branch, and the branch stays within maxDepth. It returns an HTTP status
// and message, or 0.
func placeable(ctx context.Context, tx *database.Tx, p identity.Principal, id, parent string) (int, string) {
	if !validID(parent) {
		return 400, "Invalid parent project."
	}
	var archived bool
	err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, parent, p.UserID, p.WorkspaceID).Scan(&archived)
	if errors.Is(err, database.ErrNoRows) {
		return 404, "That parent project no longer exists."
	}
	if err != nil {
		return 503, "Projects are unavailable. Try again shortly."
	}
	if archived {
		return 409, "Restore the parent project before putting a project in it."
	}
	var depth, height int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM (`+projectLineage("$1")+`)`, parent).Scan(&depth); err != nil {
		return 503, "Projects are unavailable. Try again shortly."
	}
	height = 1
	if id != "" {
		var inside bool
		if err = tx.QueryRow(ctx, `SELECT $2 IN (`+projectBranch("$1")+`)`, id, parent).Scan(&inside); err != nil {
			return 503, "Projects are unavailable. Try again shortly."
		}
		if inside {
			return 409, "A project cannot move into itself or one of its own sub-projects."
		}
		if err = tx.QueryRow(ctx, `WITH RECURSIVE b(id, depth) AS (SELECT $1, 1 UNION ALL SELECT c.id, b.depth+1 FROM mindmax_projects c JOIN b ON c.parent_id=b.id WHERE b.depth < 16)
			SELECT max(depth) FROM b`, id).Scan(&height); err != nil {
			return 503, "Projects are unavailable. Try again shortly."
		}
	}
	if depth+height > maxDepth {
		return 409, "Projects can nest at most 6 levels deep."
	}
	return 0, ""
}

// projectBranch is a SELECT of the ids of the project root (a column or placeholder) and every project under it, to
// depth 16. It replaces the PostgreSQL function mindmax_project_branch (a copy of the helper in internal/sharing).
func projectBranch(root string) string {
	return `WITH RECURSIVE branch(id,depth) AS (SELECT ` + root + `,0
		UNION ALL SELECT p.id,b.depth+1 FROM mindmax_projects p JOIN branch b ON p.parent_id=b.id WHERE b.depth<16) SELECT id FROM branch`
}

// projectLineage is a SELECT of the ids of the project leaf and every project above it, to depth 16. It replaces
// mindmax_project_lineage (a copy of the helper in internal/sharing).
func projectLineage(leaf string) string {
	return `WITH RECURSIVE lineage(id,depth) AS (SELECT ` + leaf + `,0
		UNION ALL SELECT p.parent_id,l.depth+1 FROM mindmax_projects p JOIN lineage l ON p.id=l.id WHERE p.parent_id IS NOT NULL AND l.depth<16) SELECT id FROM lineage`
}
