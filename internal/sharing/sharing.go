// Package sharing implements sharing of a note (P2.4) with a named account or through a secret
// link, with or without its sub-notes. Shares are read-only, except that a person share may allow editing the
// shared notes' title and content (L3 stage 1, decision 0010). Every read goes through one access check: the share is live, its
// owner is active, and the note is the shared one or (when sub-notes are included) one of its live
// descendants. Shares expose a note's current content and files only: never its history, trash or exports.
package sharing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

type Handler struct {
	Pool *database.DB
	Blob func(key string) (*os.File, error)
}

// LinkHeader carries a link share's secret; it never appears in a URL the server sees.
const LinkHeader = "X-Mindmax-Share"

type share struct {
	id, owner, workspace, note, ownerName string
	recipient                             *string
	include, canEdit                      bool
	// project is set for a project grant (P7.4): every live note of the project is visible, note is empty.
	project string
}

type Share struct {
	ID              string        `json:"id"`
	NoteID          string        `json:"noteId"`
	NoteTitle       string        `json:"noteTitle"`
	Kind            string        `json:"kind"` // person or link
	RecipientID     string        `json:"recipientId,omitempty"`
	RecipientName   string        `json:"recipientName,omitempty"`
	RecipientEmail  string        `json:"recipientEmail,omitempty"`
	OwnerName       string        `json:"ownerName,omitempty"`
	IncludeChildren bool          `json:"includeChildren"`
	CanEdit         bool          `json:"canEdit"`
	CreatedAt       database.Time `json:"createdAt"`
	// A project grant (kind "project", P7.4) names its project instead of a note.
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
}

type NoteView struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	SchemaVersion int             `json:"schemaVersion"`
	UpdatedAt     database.Time   `json:"updatedAt"`
	Content       json.RawMessage `json:"content"`
	Children      []Item          `json:"children"`
	Files         []File          `json:"files"`
	RootID        string          `json:"rootId"`
	ParentID      string          `json:"parentId,omitempty"` // only when the parent is visible in this share
	Revision      int64           `json:"revision"`
	CanEdit       bool            `json:"canEdit"`
}
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Files int    `json:"files,omitempty"`
}
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func linkHash(token string) []byte {
	sum := sha256.Sum256([]byte("mindmax-share\x00" + token))
	return sum[:]
}

// visible reports whether noteID can be read through s.
func (h *Handler) visible(ctx context.Context, s share, noteID string) (bool, error) {
	var ok bool
	if s.project != "" {
		err := h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL AND project_id IN (`+projectBranch("$4")+`))`, noteID, s.owner, s.workspace, s.project).Scan(&ok)
		return ok, err
	}
	err := h.Pool.QueryRow(ctx, `WITH RECURSIVE up(id,parent_id,depth) AS (
		SELECT id,parent_id,0 FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
		UNION ALL
		SELECT n.id,n.parent_id,up.depth+1 FROM mindmax_notes n JOIN up ON n.id=up.parent_id
		WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND up.depth<64)
		SELECT EXISTS(SELECT 1 FROM up WHERE id=$4 AND (depth=0 OR $5))`, noteID, s.owner, s.workspace, s.note, s.include).Scan(&ok)
	return ok, err
}

const shareColumns = `s.id,s.owner_id,s.workspace_id,s.note_id,s.recipient_id,s.include_children,u.name,s.can_edit`
const liveShare = ` FROM mindmax_shares s JOIN mindmax_users u ON u.id=s.owner_id
	JOIN mindmax_notes n ON n.id=s.note_id AND n.owner_id=s.owner_id AND n.workspace_id=s.workspace_id
	WHERE s.revoked_at IS NULL AND u.disabled_at IS NULL AND n.deleted_at IS NULL`

func scanShare(row *sql.Row) (share, error) {
	var s share
	err := row.Scan(&s.id, &s.owner, &s.workspace, &s.note, &s.recipient, &s.include, &s.ownerName, &s.canEdit)
	return s, err
}

// ServeHTTP handles the owner and recipient APIs; wrap it with the session middleware.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401, "unauthorized", "Sign in to continue.")
		return
	}
	path := r.URL.Path
	switch {
	case path == "/api/v1/shares" && r.Method == http.MethodGet:
		h.listForNote(w, r, p)
	case path == "/api/v1/shares" && r.Method == http.MethodPost:
		h.create(w, r, p)
	case path == "/api/v1/shares/preview" && r.Method == http.MethodGet:
		h.preview(w, r, p)
	case strings.HasPrefix(path, "/api/v1/shares/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/api/v1/shares/")
		if !validUUID(id) {
			fail(w, 404, "not_found", "That share was not found.")
			return
		}
		tag, err := h.Pool.Exec(r.Context(), `UPDATE mindmax_shares SET revoked_at=mm_now() WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND revoked_at IS NULL`, id, p.UserID, p.WorkspaceID)
		if err != nil {
			fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
			return
		}
		if n, _ := tag.RowsAffected(); n == 0 {
			fail(w, 404, "not_found", "That share was not found.")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	case path == "/api/v1/shared" && r.Method == http.MethodGet:
		h.sharedWithMe(w, r, p)
	case strings.HasPrefix(path, "/api/v1/shared/") && strings.HasSuffix(path, "/project") && r.Method == http.MethodGet:
		h.sharedProject(w, r, p, strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/shared/"), "/project"))
	case strings.HasPrefix(path, "/api/v1/shared/") && r.Method == http.MethodGet:
		parts := strings.Split(strings.TrimPrefix(path, "/api/v1/shared/"), "/")
		if len(parts) != 3 || !validUUID(parts[0]) || !validUUID(parts[2]) || (parts[1] != "notes" && parts[1] != "files") {
			fail(w, 404, "not_found", "Not found.")
			return
		}
		s, err := scanShare(h.Pool.QueryRow(r.Context(), `SELECT `+shareColumns+liveShare+` AND s.id=$1 AND s.recipient_id=$2`, parts[0], p.UserID))
		if errors.Is(err, database.ErrNoRows) {
			s, err = h.projectGrant(r.Context(), parts[0], p.UserID)
		}
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404, "not_found", "This note is no longer shared with you.")
			return
		}
		if err != nil {
			fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
			return
		}
		h.read(w, r, s, parts[1], parts[2])
	case strings.HasPrefix(path, "/api/v1/shared/") && r.Method == http.MethodPost:
		parts := strings.Split(strings.TrimPrefix(path, "/api/v1/shared/"), "/")
		if len(parts) != 3 || !validUUID(parts[0]) || parts[1] != "notes" || !validUUID(parts[2]) {
			fail(w, 404, "not_found", "Not found.")
			return
		}
		h.save(w, r, p, parts[0], strings.ToLower(parts[2]))
	case path == "/api/v1/shares" || path == "/api/v1/shared" || path == "/api/v1/shares/preview":
		fail(w, 405, "method", "Method not allowed.")
	default:
		fail(w, 404, "not_found", "Not found.")
	}
}

// Links serves /api/v1/links/... without a session: the share's secret is in LinkHeader.
func (h *Handler) Links(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(w, 405, "method", "Method not allowed.")
		return
	}
	token := r.Header.Get(LinkHeader)
	if len(token) != 43 {
		fail(w, 404, "not_found", "This link does not work. It may have been turned off.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	s, err := scanShare(h.Pool.QueryRow(ctx, `SELECT `+shareColumns+liveShare+` AND s.link_hash=$1`, linkHash(token)))
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This link does not work. It may have been turned off.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/links/")
	if rest == "share" {
		var title string
		_ = h.Pool.QueryRow(ctx, `SELECT title FROM mindmax_notes WHERE id=$1`, s.note).Scan(&title)
		reply(w, 200, map[string]any{"rootId": s.note, "title": title, "ownerName": s.ownerName, "includeChildren": s.include})
		return
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || !validUUID(parts[1]) || (parts[0] != "notes" && parts[0] != "files") {
		fail(w, 404, "not_found", "Not found.")
		return
	}
	h.read(w, r.WithContext(ctx), s, parts[0], parts[1])
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request, s share, kind, id string) {
	ctx := r.Context()
	if kind == "files" {
		var noteID, name, media, key string
		var size int64
		err := h.Pool.QueryRow(ctx, `SELECT note_id,name,media_type,storage_key,size FROM mindmax_attachments WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, s.owner, s.workspace).Scan(&noteID, &name, &media, &key, &size)
		if err == nil {
			var ok bool
			if ok, err = h.visible(ctx, s, noteID); err == nil && !ok {
				err = database.ErrNoRows
			}
		}
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404, "not_found", "That file is not shared.")
			return
		}
		if err != nil {
			fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
			return
		}
		f, err := h.Blob(key)
		if err != nil {
			fail(w, 503, "unavailable", "The file is unavailable.")
			return
		}
		defer f.Close()
		if info, err := f.Stat(); err != nil || info.Size() != size {
			fail(w, 503, "unavailable", "The file is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Content-Length", fmt.Sprint(size))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		if r.Method != http.MethodHead {
			_, _ = io.CopyBuffer(w, f, make([]byte, 32<<10))
		}
		return
	}
	ok, err := h.visible(ctx, s, id)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	if !ok {
		fail(w, 404, "not_found", "That note is not shared.")
		return
	}
	v := NoteView{RootID: s.note, Children: []Item{}, Files: []File{}, CanEdit: s.canEdit}
	var parent *string
	var content []byte
	if err := h.Pool.QueryRow(ctx, `SELECT id,title,schema_version,updated_at,content,parent_id,revision FROM mindmax_notes WHERE id=$1`, id).Scan(&v.ID, &v.Title, &v.SchemaVersion, &v.UpdatedAt, &content, &parent, &v.Revision); err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	v.Content = content
	if parent != nil && id != s.note {
		v.ParentID = *parent
	}
	if s.include {
		rows, err := h.Pool.Query(ctx, `SELECT id,title FROM mindmax_notes WHERE parent_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL ORDER BY lower(title),id LIMIT 500`, id, s.owner, s.workspace)
		if err == nil {
			for rows.Next() {
				var it Item
				if rows.Scan(&it.ID, &it.Title) == nil {
					v.Children = append(v.Children, it)
				}
			}
			rows.Close()
		}
	}
	rows, err := h.Pool.Query(ctx, `SELECT id,name,media_type,size FROM mindmax_attachments WHERE note_id=$1 AND owner_id=$2 AND workspace_id=$3 ORDER BY created_at,id`, id, s.owner, s.workspace)
	if err == nil {
		for rows.Next() {
			var f File
			if rows.Scan(&f.ID, &f.Name, &f.MediaType, &f.Size) == nil {
				v.Files = append(v.Files, f)
			}
		}
		rows.Close()
	}
	reply(w, 200, map[string]any{"note": v, "ownerName": s.ownerName})
}

func (h *Handler) ownedLive(ctx context.Context, p identity.Principal, noteID string) (string, error) {
	var title string
	err := h.Pool.QueryRow(ctx, `SELECT title FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, noteID, p.UserID, p.WorkspaceID).Scan(&title)
	return title, err
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		NoteID          string `json:"noteId"`
		RecipientID     string `json:"recipientId"`
		Link            bool   `json:"link"`
		IncludeChildren bool   `json:"includeChildren"`
		CanEdit         bool   `json:"canEdit"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || !validUUID(in.NoteID) || (in.Link == (in.RecipientID != "")) {
		fail(w, 400, "invalid", "Choose a note and either a person or a link.")
		return
	}
	if in.Link && in.CanEdit {
		fail(w, 400, "invalid", "Links are always read-only. Share with a person to let them edit.")
		return
	}
	ctx := r.Context()
	title, err := h.ownedLive(ctx, p, in.NoteID)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "That note was not found.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	out := Share{NoteID: in.NoteID, NoteTitle: title, IncludeChildren: in.IncludeChildren}
	if in.Link {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
			return
		}
		token := base64.RawURLEncoding.EncodeToString(raw)
		out.ID, out.Kind = notes.NewID(), "link"
		if err := h.Pool.Write(ctx, func(tx *database.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO mindmax_shares(id,owner_id,workspace_id,note_id,link_hash,include_children) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`, out.ID, p.UserID, p.WorkspaceID, in.NoteID, linkHash(token), in.IncludeChildren).Scan(&out.CreatedAt)
		}); err != nil {
			fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
			return
		}
		// The secret is shown once; only its hash is stored.
		reply(w, 201, map[string]any{"share": out, "linkToken": token})
		return
	}
	if in.RecipientID == p.UserID {
		fail(w, 422, "invalid", "You already own this note.")
		return
	}
	if err := h.Pool.QueryRow(ctx, `SELECT name,email FROM mindmax_users WHERE id=$1 AND disabled_at IS NULL`, in.RecipientID).Scan(&out.RecipientName, &out.RecipientEmail); err != nil {
		fail(w, 404, "not_found", "That person was not found.")
		return
	}
	out.Kind, out.RecipientID, out.CanEdit = "person", in.RecipientID, in.CanEdit
	// One live share per note and person: sharing again updates whether sub-notes are included and editing allowed.
	// The update and the insert run in one write transaction, so a concurrent share cannot slip between them.
	err = h.Pool.Write(ctx, func(tx *database.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE mindmax_shares SET include_children=$4,can_edit=$5 WHERE note_id=$1 AND owner_id=$2 AND recipient_id=$3 AND revoked_at IS NULL RETURNING id,created_at`, in.NoteID, p.UserID, in.RecipientID, in.IncludeChildren, in.CanEdit).Scan(&out.ID, &out.CreatedAt)
		if errors.Is(err, database.ErrNoRows) {
			out.ID = notes.NewID()
			err = tx.QueryRow(ctx, `INSERT INTO mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id,include_children,can_edit) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`, out.ID, p.UserID, p.WorkspaceID, in.NoteID, in.RecipientID, in.IncludeChildren, in.CanEdit).Scan(&out.CreatedAt)
		}
		return err
	})
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	reply(w, 201, map[string]any{"share": out})
}

func (h *Handler) listForNote(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	noteID := r.URL.Query().Get("noteId")
	if !validUUID(noteID) {
		fail(w, 400, "invalid", "Choose a note.")
		return
	}
	rows, err := h.Pool.Query(r.Context(), `SELECT s.id,s.note_id,n.title,s.recipient_id,coalesce(u.name,''),coalesce(u.email,''),s.include_children,s.created_at,s.can_edit
		FROM mindmax_shares s JOIN mindmax_notes n ON n.id=s.note_id LEFT JOIN mindmax_users u ON u.id=s.recipient_id
		WHERE s.note_id=$1 AND s.owner_id=$2 AND s.workspace_id=$3 AND s.revoked_at IS NULL AND (u.id IS NULL OR u.disabled_at IS NULL) ORDER BY s.created_at,s.id`, noteID, p.UserID, p.WorkspaceID)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		var s Share
		var recipient *string
		if rows.Scan(&s.ID, &s.NoteID, &s.NoteTitle, &recipient, &s.RecipientName, &s.RecipientEmail, &s.IncludeChildren, &s.CreatedAt, &s.CanEdit) == nil {
			s.Kind = "link"
			if recipient != nil {
				s.Kind, s.RecipientID = "person", *recipient
			}
			out = append(out, s)
		}
	}
	inherited, err := h.inheritedGrants(r.Context(), p, noteID)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	reply(w, 200, map[string]any{"shares": out, "project": inherited})
}

// preview lists exactly what a share would expose: the note, and with sub-notes every live descendant.
func (h *Handler) preview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	noteID := r.URL.Query().Get("noteId")
	include := r.URL.Query().Get("includeChildren") == "true"
	if !validUUID(noteID) {
		fail(w, 400, "invalid", "Choose a note.")
		return
	}
	rows, err := h.Pool.Query(r.Context(), `WITH RECURSIVE down(id,depth) AS (
		SELECT id,0 FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
		UNION ALL
		SELECT n.id,down.depth+1 FROM mindmax_notes n JOIN down ON n.parent_id=down.id
		WHERE $4 AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND down.depth<64)
		SELECT n.id,n.title,(SELECT count(*) FROM mindmax_attachments a WHERE a.note_id=n.id)
		FROM down JOIN mindmax_notes n ON n.id=down.id ORDER BY down.depth,lower(n.title),n.id LIMIT 501`, noteID, p.UserID, p.WorkspaceID, include)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		if rows.Scan(&it.ID, &it.Title, &it.Files) == nil {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		fail(w, 404, "not_found", "That note was not found.")
		return
	}
	truncated := len(out) > 500
	if truncated {
		out = out[:500]
	}
	reply(w, 200, map[string]any{"notes": out, "truncated": truncated})
}

func (h *Handler) sharedWithMe(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rows, err := h.Pool.Query(r.Context(), `SELECT s.id,s.note_id,n.title,u.name,s.include_children,s.created_at,s.can_edit`+liveShare+` AND s.recipient_id=$1 ORDER BY s.created_at DESC,s.id LIMIT 500`, p.UserID)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		s := Share{Kind: "person"}
		if rows.Scan(&s.ID, &s.NoteID, &s.NoteTitle, &s.OwnerName, &s.IncludeChildren, &s.CreatedAt, &s.CanEdit) == nil {
			out = append(out, s)
		}
	}
	rows.Close()
	projects, err := h.Pool.Query(r.Context(), `SELECT s.id,s.project_id,pr.name,u.name,s.created_at`+liveProjectGrant+` AND s.recipient_id=$1 ORDER BY s.created_at DESC,s.id LIMIT 500`, p.UserID)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	defer projects.Close()
	for projects.Next() {
		s := Share{Kind: "project", IncludeChildren: true}
		if projects.Scan(&s.ID, &s.ProjectID, &s.ProjectName, &s.OwnerName, &s.CreatedAt) == nil {
			out = append(out, s)
		}
	}
	reply(w, 200, map[string]any{"shares": out})
}
