// Package navigation manages owner-scoped hierarchy and personal note metadata.
package navigation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

type Item struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
	ParentID  *string   `json:"parentId"`
	Favorite  bool      `json:"favorite"`
	ProjectID *string   `json:"projectId"`
	// Icon is an optional emoji chosen for the note (UI refresh 7); null when none.
	Icon *string `json:"icon"`
	// Templates is true for the member's Templates note (D4): its direct children are the note templates.
	Templates bool `json:"templates"`
	// HasChildren is set by list views (UI refresh 4): whether the note has sub-notes outside Trash.
	HasChildren *bool `json:"hasChildren,omitempty"`
}
type detail struct {
	Item      Item   `json:"item"`
	Ancestors []Item `json:"ancestors"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}
func unavailable(w http.ResponseWriter) {
	fail(w, 503, "Navigation is unavailable. Try again shortly.")
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401, "Sign in to continue.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	if r.URL.Path == "/api/v1/navigation" {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			fail(w, 405, "Method not allowed.")
			return
		}
		query, err := parseQuery(r)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if h.pool == nil {
			unavailable(w)
			return
		}
		h.list(w, r, p, query)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/navigation/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/api/v1/navigation/") || len(parts) > 2 || !validID(parts[0]) {
		fail(w, 400, "Invalid note ID.")
		return
	}
	id := strings.ToLower(parts[0])
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}
	if action != "" && action != "favorite" && action != "icon" && action != "templates" && action != "view" && action != "move-preview" && action != "backlinks" {
		fail(w, 404, "Not found.")
		return
	}
	if action == "backlinks" {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			fail(w, 405, "Method not allowed.")
			return
		}
		if len(r.URL.Query()) != 0 {
			fail(w, 400, "Unexpected navigation query.")
			return
		}
		if h.pool == nil {
			unavailable(w)
			return
		}
		h.backlinks(w, r, p, id)
		return
	}
	if action == "move-preview" {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			fail(w, 405, "Method not allowed.")
			return
		}
		parent, ok := parsePreviewQuery(r)
		if !ok {
			fail(w, 400, "Invalid navigation query.")
			return
		}
		if h.pool == nil {
			unavailable(w)
			return
		}
		h.movePreview(w, r, p, id, parent)
		return
	}
	if len(r.URL.Query()) != 0 {
		fail(w, 400, "Unexpected navigation query.")
		return
	}
	if action == "" && r.Method == "GET" {
		if h.pool == nil {
			unavailable(w)
			return
		}
		result, err := loadDetail(ctx, h.pool, p, id)
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, 404, "Note not found.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		reply(w, 200, result)
		return
	}
	method := "PATCH"
	if action == "favorite" || action == "icon" || action == "templates" {
		method = "PUT"
	}
	if action == "view" {
		method = "POST"
	}
	if r.Method != method {
		allow := method
		if action == "" {
			allow = "GET, PATCH"
		}
		w.Header().Set("Allow", allow)
		fail(w, 405, "Method not allowed.")
		return
	}
	if action == "" {
		action = "move"
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		fail(w, 422, "Metadata requests must be at most 4 KiB.")
		return
	}
	in, err := parseInput(raw, action)
	if err != nil {
		fail(w, 422, "Check the navigation fields and try again.")
		return
	}
	if h.pool == nil {
		unavailable(w)
		return
	}
	h.mutate(w, r, p, id, action, in)
}

type listQuery struct {
	View     string
	ParentID *string
	Cursor   *string
	// Project limits top-level notes to one project ("none": notes in no project); empty lists every note (P7.1).
	Project string
}

func parseQuery(r *http.Request) (listQuery, error) {
	var query listQuery
	invalid := errors.New("Invalid navigation query.")
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return query, invalid
	}
	for key, values := range q {
		if len(values) != 1 || (key != "view" && key != "parentId" && key != "cursor" && key != "project") {
			return query, invalid
		}
	}
	query.View = q.Get("view")
	if project, ok := q["project"]; ok {
		if project[0] != "none" && !validID(project[0]) {
			return query, invalid
		}
		query.Project = strings.ToLower(project[0])
	}
	if query.View != "" && query.View != "favorites" && query.View != "recent" && query.View != "templates" {
		return query, invalid
	}
	if parent, ok := q["parentId"]; ok {
		if query.View != "" {
			return query, invalid
		}
		if parent[0] != "root" {
			if !validID(parent[0]) {
				return query, invalid
			}
			id := strings.ToLower(parent[0])
			query.ParentID = &id
		}
	}
	if values, ok := q["cursor"]; ok {
		if query.View == "recent" || !validID(values[0]) {
			return query, invalid
		}
		id := strings.ToLower(values[0])
		query.Cursor = &id
	}
	return query, nil
}

const columns = `n.id::text,n.title,n.revision,n.updated_at,n.parent_id::text,n.favorite,n.project_id::text,n.icon,n.is_templates`

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func scanItem(rows pgx.Rows, tail ...any) (Item, error) {
	var item Item
	args := []any{&item.ID, &item.Title, &item.Revision, &item.UpdatedAt, &item.ParentID, &item.Favorite, &item.ProjectID, &item.Icon, &item.Templates}
	args = append(args, tail...)
	err := rows.Scan(args...)
	item.UpdatedAt = item.UpdatedAt.UTC()
	return item, err
}
func loadDetail(ctx context.Context, q querier, p identity.Principal, id string) (detail, error) {
	rows, err := q.Query(ctx, `WITH RECURSIVE chain AS (
 SELECT n.id,n.title,n.revision,n.updated_at,n.parent_id,n.favorite,n.project_id,n.icon,n.is_templates,0 AS depth FROM public.mindmax_notes n
 WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$2 AND m.workspace_id=$3)
 UNION ALL SELECT n.id,n.title,n.revision,n.updated_at,n.parent_id,n.favorite,n.project_id,n.icon,n.is_templates,c.depth+1 FROM public.mindmax_notes n JOIN chain c ON n.id=c.parent_id
 WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND c.depth<32
 ) SELECT `+columns+`,n.depth FROM chain n ORDER BY n.depth DESC`, id, p.UserID, p.WorkspaceID)
	if err != nil {
		return detail{}, err
	}
	defer rows.Close()
	result := detail{Ancestors: make([]Item, 0)}
	found := false
	for rows.Next() {
		var depth int
		item, err := scanItem(rows, &depth)
		if err != nil {
			return detail{}, err
		}
		if depth > 31 {
			return detail{}, errors.New("invalid stored hierarchy depth")
		}
		if depth == 0 {
			result.Item = item
			found = true
		} else {
			result.Ancestors = append(result.Ancestors, item)
		}
	}
	if rows.Err() != nil {
		return detail{}, rows.Err()
	}
	if !found {
		return detail{}, pgx.ErrNoRows
	}
	return result, nil
}
func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal, query listQuery) {
	ctx := r.Context()
	if query.ParentID != nil {
		if _, err := loadDetail(ctx, h.pool, p, *query.ParentID); errors.Is(err, pgx.ErrNoRows) {
			fail(w, 404, "Note not found.")
			return
		} else if err != nil {
			unavailable(w)
			return
		}
	}
	where := `n.parent_id IS NOT DISTINCT FROM $3::uuid`
	order := `n.id`
	limit := 51
	if query.View == "favorites" {
		where = `n.favorite AND ($3::uuid IS NULL OR true)`
	}
	if query.View == "templates" {
		where = `n.is_templates AND ($3::uuid IS NULL OR true)`
	}
	if query.View == "recent" {
		where = `n.last_viewed_at IS NOT NULL AND ($3::uuid IS NULL OR true)`
		order = `n.last_viewed_at DESC,n.id`
		limit = 50
	}
	// Projects (P7.1) scope the top level of the tree; sub-notes follow their parent.
	if query.View == "" && query.ParentID == nil {
		switch query.Project {
		case "none":
			where += ` AND n.project_id IS NULL`
		case "":
		default:
			where += ` AND n.project_id='` + query.Project + `'::uuid` // validated UUID
		}
	}
	rows, err := h.pool.Query(ctx, `SELECT `+columns+`,EXISTS(SELECT 1 FROM public.mindmax_notes c WHERE c.owner_id=n.owner_id AND c.workspace_id=n.workspace_id AND c.parent_id=n.id AND c.deleted_at IS NULL) FROM public.mindmax_notes n WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NULL AND `+where+` AND ($4::uuid IS NULL OR n.id>$4::uuid) AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2) ORDER BY `+order+` LIMIT $5`, p.UserID, p.WorkspaceID, query.ParentID, query.Cursor, limit)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	items := make([]Item, 0, 50)
	for rows.Next() {
		var children bool
		item, err := scanItem(rows, &children)
		if err != nil {
			unavailable(w)
			return
		}
		item.HasChildren = &children
		items = append(items, item)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	var next *string
	if len(items) > 50 {
		items = items[:50]
		last := items[49].ID
		next = &last
	}
	reply(w, 200, map[string]any{"items": items, "nextCursor": next})
}

// backlinks lists the caller's notes, outside Trash, whose content links to this note with
// "#note=<id>" (UI refresh 10), most recently edited first, at most 50. Computed on request;
// there is no stored index.
func (h *Handler) backlinks(w http.ResponseWriter, r *http.Request, p identity.Principal, id string) {
	ctx := r.Context()
	if _, err := loadDetail(ctx, h.pool, p, id); errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Note not found.")
		return
	} else if err != nil {
		unavailable(w)
		return
	}
	rows, err := h.pool.Query(ctx, `SELECT `+columns+` FROM public.mindmax_notes n WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NULL AND n.id<>$3::uuid
		AND strpos(lower(n.content::text), '"#note='||$3||'"')>0
		AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2)
		ORDER BY n.updated_at DESC, n.id LIMIT 50`, p.UserID, p.WorkspaceID, id)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	items := make([]Item, 0)
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			unavailable(w)
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"items": items})
}
func (h *Handler) mutate(w http.ResponseWriter, r *http.Request, p identity.Principal, id, action string, in input) {
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback(ctx)
	var member string
	err = tx.QueryRow(ctx, `SELECT user_id FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2 FOR UPDATE`, p.UserID, p.WorkspaceID).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 401, "Your session has expired. Sign in again.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	current, err := loadDetail(ctx, tx, p, id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Note not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	switch action {
	case "move":
		// Membership serialization protects both endpoints and their whole subtree,
		// including opposite simultaneous moves, without acquiring note locks in a
		// cycle-prone order. Content writes acquire this same membership lock first.
		if sameParent(current.Item.ParentID, in.ParentID) {
			reply(w, 200, current)
			return
		}
		if !sameParent(current.Item.ParentID, in.ExpectedParentID) {
			fail(w, 409, "This note has moved. Refresh its location and try again.")
			return
		}
		if current.Item.Templates && in.ParentID != nil {
			fail(w, 422, "Templates must stay at the top level.")
			return
		}
		destinationDepth := 0
		if in.ParentID != nil {
			destination, err := loadDetail(ctx, tx, p, *in.ParentID)
			if errors.Is(err, pgx.ErrNoRows) {
				fail(w, 404, "Destination not found.")
				return
			}
			if err != nil {
				unavailable(w)
				return
			}
			if destination.Item.ID == id {
				fail(w, 422, "A note cannot contain itself.")
				return
			}
			for _, ancestor := range destination.Ancestors {
				if ancestor.ID == id {
					fail(w, 422, "A note cannot move inside its descendants.")
					return
				}
			}
			destinationDepth = len(destination.Ancestors) + 1
		}
		var height int
		err = tx.QueryRow(ctx, `WITH RECURSIVE subtree AS (SELECT id,1 AS depth FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL UNION ALL SELECT n.id,s.depth+1 FROM public.mindmax_notes n JOIN subtree s ON n.parent_id=s.id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND s.depth<=32) SELECT max(depth) FROM subtree`, id, p.UserID, p.WorkspaceID).Scan(&height)
		if err != nil {
			unavailable(w)
			return
		}
		if destinationDepth+height > 32 {
			fail(w, 422, "Notes can be nested at most 32 levels deep, including this note’s children.")
			return
		}
		_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=$4 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID, in.ParentID)
		if err == nil {
			err = notes.FollowParentProject(ctx, tx, p.UserID, p.WorkspaceID, id)
		}
	case "icon":
		_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET icon=$4 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID, in.Icon)
	case "templates":
		if current.Item.Revision != in.ExpectedRevision {
			fail(w, 409, "This note changed. Reload it and try again.")
			return
		}
		if in.Templates {
			if current.Item.ParentID != nil {
				fail(w, 422, "Templates must stay at the top level.")
				return
			}
			// One Templates note per member: choosing this one releases any other.
			_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET is_templates=false WHERE owner_id=$2 AND workspace_id=$3 AND is_templates AND id<>$1`, id, p.UserID, p.WorkspaceID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET is_templates=$4 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID, in.Templates)
		}
	case "favorite":
		_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET favorite=$4 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID, in.Favorite)
	case "view":
		_, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET last_viewed_at=clock_timestamp() WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID)
	}
	if err != nil {
		unavailable(w)
		return
	}
	if action == "view" {
		if tx.Commit(ctx) != nil {
			unavailable(w)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	result, err := loadDetail(ctx, tx, p, id)
	if err != nil || tx.Commit(ctx) != nil {
		unavailable(w)
		return
	}
	reply(w, 200, result)
}
