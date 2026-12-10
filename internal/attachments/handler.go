package attachments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

// All Handler instances share the process upload budget.
var uploads = make(chan struct{}, 2)

type Handler struct {
	db         *database.DB
	store      *Store
	folderFile func(string) (*os.File, error)
}

func New(db *database.DB, store *Store) *Handler { return &Handler{db: db, store: store} }

func (h *Handler) WithFolderFiles(open func(string) (*os.File, error)) *Handler {
	h.folderFile = open
	return h
}

type Attachment struct {
	ID        string    `json:"id"`
	NoteID    string    `json:"noteId"`
	Name      string    `json:"name"`
	MediaType string    `json:"mediaType"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}
type Limits struct {
	MaxFileBytes    int64 `json:"maxFileBytes"`
	MaxNoteFiles    int   `json:"maxNoteFiles"`
	MaxAccountFiles int   `json:"maxAccountFiles"`
	MaxAccountBytes int64 `json:"maxAccountBytes"`
}
type Usage struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}
type ListResponse struct {
	Attachments []Attachment `json:"attachments"`
	Limits      Limits       `json:"limits"`
	Usage       Usage        `json:"usage"`
}
type AttachmentResponse struct {
	Attachment Attachment `json:"attachment"`
}
type stored struct {
	Attachment
	owner, workspace, key string
	hash                  []byte
}

const columns = `id,note_id,name,media_type,size,created_at,owner_id,workspace_id,storage_key,content_hash`

func scan(row interface{ Scan(...any) error }) (s stored, err error) {
	var created database.Time
	err = row.Scan(&s.ID, &s.NoteID, &s.Name, &s.MediaType, &s.Size, &created, &s.owner, &s.workspace, &s.key, &s.hash)
	s.CreatedAt = created.Time.UTC()
	return
}
func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int) {
	messages := map[int]string{400: "Invalid attachment request.", 401: "Sign in to continue.", 404: "Attachment or note not found.", 409: "This attachment identifier was already used for different content.", 413: "Attachment size or account limit exceeded.", 415: "Send application/octet-stream.", 422: "Unsupported or mismatched file content.", 429: "Two files are already uploading. Try again shortly.", 503: "Attachments are unavailable. Try again shortly.", 405: "Method not allowed."}
	reply(w, status, map[string]string{"error": messages[status]})
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401)
		return
	}
	base := r.URL.Path == "/api/v1/attachments"
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/attachments/")
	if !base && (!strings.HasPrefix(r.URL.Path, "/api/v1/attachments/") || !validUUID(id)) {
		fail(w, 400)
		return
	}
	id = strings.ToLower(id)
	if (base && r.Method != "GET") || (!base && r.Method != "GET" && r.Method != "HEAD" && r.Method != "PUT") {
		w.Header().Set("Allow", "GET, HEAD, PUT")
		fail(w, 405)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, 400)
		return
	}
	note := ""
	if base || r.Method == "PUT" {
		if len(query) != 1 || len(query["noteId"]) != 1 || !validUUID(query.Get("noteId")) {
			fail(w, 400)
			return
		}
		note = strings.ToLower(query.Get("noteId"))
	} else if len(query) != 0 {
		fail(w, 400)
		return
	}
	if h.db == nil || h.store == nil {
		fail(w, 503)
		return
	}
	if base {
		h.list(w, r, p, note)
		return
	}
	if r.Method == "PUT" {
		h.upload(w, r, p, id, note)
		return
	}
	h.download(w, r, p, id)
}
func (h *Handler) authorized(ctx context.Context, p identity.Principal, note string) (bool, error) {
	var yes bool
	err := h.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_notes n JOIN mindmax_memberships m ON m.user_id=n.owner_id AND m.workspace_id=n.workspace_id WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL)`, note, p.UserID, p.WorkspaceID).Scan(&yes)
	return yes, err
}
func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal, note string) {
	yes, err := h.authorized(r.Context(), p, note)
	if err != nil {
		fail(w, 503)
		return
	}
	if !yes {
		fail(w, 404)
		return
	}
	result := ListResponse{Attachments: make([]Attachment, 0), Limits: Limits{MaxFileBytes, MaxNoteFiles, MaxAccountFiles, MaxAccountBytes}}
	rows, err := h.db.Query(r.Context(), `SELECT `+columns+` FROM mindmax_attachments a WHERE owner_id=$1 AND workspace_id=$2 AND note_id=$3 AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2) AND EXISTS(SELECT 1 FROM mindmax_notes n WHERE n.id=a.note_id AND n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NULL) ORDER BY id LIMIT 100`, p.UserID, p.WorkspaceID, note)
	if err != nil {
		fail(w, 503)
		return
	}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			rows.Close()
			fail(w, 503)
			return
		}
		result.Attachments = append(result.Attachments, item.Attachment)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		fail(w, 503)
		return
	}
	err = h.db.QueryRow(r.Context(), `SELECT COALESCE(sum(size),0),count(*) FROM mindmax_attachments WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&result.Usage.Bytes, &result.Usage.Files)
	if err != nil {
		fail(w, 503)
		return
	}
	reply(w, 200, result)
}
func (h *Handler) upload(w http.ResponseWriter, r *http.Request, p identity.Principal, id, note string) {
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/octet-stream" || len(params) != 0 {
		fail(w, 415)
		return
	}
	names := r.Header.Values("X-Filename")
	if len(names) != 1 {
		fail(w, 400)
		return
	}
	name, err := url.PathUnescape(names[0])
	if err != nil || !validName(name) {
		fail(w, 400)
		return
	}
	select {
	case uploads <- struct{}{}:
		defer func() { <-uploads }()
	default:
		fail(w, 429)
		return
	}
	yes, err := h.authorized(r.Context(), p, note)
	if err != nil {
		fail(w, 503)
		return
	}
	if !yes {
		fail(w, 404)
		return
	}
	prior, err := scan(h.db.QueryRow(r.Context(), `SELECT `+columns+` FROM mindmax_attachments WHERE id=$1`, id))
	if err != nil && !errors.Is(err, database.ErrNoRows) {
		fail(w, 503)
		return
	}
	if err == nil {
		if prior.owner != p.UserID || prior.workspace != p.WorkspaceID {
			fail(w, 404)
			return
		}
		if prior.NoteID != note || prior.Name != name {
			fail(w, 409)
			return
		}
	}
	if r.ContentLength > MaxFileBytes {
		fail(w, 413)
		return
	}
	item, err := h.store.receive(r.Body)
	if err != nil {
		switch {
		case errors.Is(err, errTooLarge):
			fail(w, 413)
		case errors.Is(err, errContent):
			fail(w, 422)
		default:
			fail(w, 503)
		}
		return
	}
	defer h.store.remove(item.key)
	f, err := h.store.open(item.key)
	if err != nil {
		fail(w, 503)
		return
	}
	media, err = validateContent(f, name, item.size)
	closeErr := f.Close()
	if err != nil {
		if errors.Is(err, errContent) {
			fail(w, 422)
		} else {
			fail(w, 503)
		}
		return
	}
	if closeErr != nil {
		fail(w, 503)
		return
	}
	accepted, status := h.finalize(r.Context(), p, id, note, name, media, item)
	if status != 200 {
		fail(w, status)
		return
	}
	reply(w, 200, AttachmentResponse{accepted})
}

func rollback(tx *database.Tx) {
	_ = tx.Rollback()
}

// finalize returns generic HTTP status codes; private database/filesystem errors
// never cross the API boundary. The membership row serializes authoritative quotas.
func (h *Handler) finalize(ctx context.Context, p identity.Principal, id, note, name, media string, item received) (Attachment, int) {
	var empty Attachment
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return empty, 503
	}
	defer rollback(tx)
	var member string
	err = tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member)
	if errors.Is(err, database.ErrNoRows) {
		return empty, 404
	}
	if err != nil {
		return empty, 503
	}
	var authorized string
	err = tx.QueryRow(ctx, `SELECT id FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, note, p.UserID, p.WorkspaceID).Scan(&authorized)
	if errors.Is(err, database.ErrNoRows) {
		return empty, 404
	}
	if err != nil {
		return empty, 503
	}
	prior, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM mindmax_attachments WHERE id=$1`, id))
	if err == nil {
		if prior.owner != p.UserID || prior.workspace != p.WorkspaceID {
			return empty, 404
		}
		if prior.NoteID != note || prior.Name != name || prior.Size != item.size || !bytes.Equal(prior.hash, item.hash) {
			return empty, 409
		}
		return prior.Attachment, 200
	}
	if !errors.Is(err, database.ErrNoRows) {
		return empty, 503
	}
	var total int64
	var files, noteFiles int
	err = tx.QueryRow(ctx, `SELECT COALESCE(sum(size),0),count(*),count(*) FILTER (WHERE note_id=$3) FROM mindmax_attachments WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID, note).Scan(&total, &files, &noteFiles)
	if err != nil {
		return empty, 503
	}
	if total+item.size > MaxAccountBytes || files >= MaxAccountFiles || noteFiles >= MaxNoteFiles {
		return empty, 413
	}
	// Safe without a lock: finalize and CollectGarbage are both write transactions on the single writer, so they cannot interleave.
	key, err := h.store.publish(item.key)
	if err != nil {
		if key != "" {
			h.store.remove(key)
		}
		return empty, 503
	}
	// Every failure before Commit is known uncommitted. A Commit error may mean
	// the server committed but its acknowledgement was lost: retain that original.
	commitAttempted := false
	defer func() {
		if !commitAttempted {
			h.store.remove(key)
		}
	}()
	accepted, err := scan(tx.QueryRow(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(id) DO NOTHING RETURNING `+columns, id, p.UserID, p.WorkspaceID, note, name, media, item.size, key, item.hash))
	if errors.Is(err, database.ErrNoRows) {
		return empty, 404
	}
	if err != nil {
		return empty, 503
	}
	commitAttempted = true
	if err = tx.Commit(); err != nil {
		return empty, 503
	}
	return accepted.Attachment, 200
}
func (h *Handler) download(w http.ResponseWriter, r *http.Request, p identity.Principal, id string) {
	item, err := scan(h.db.QueryRow(r.Context(), `SELECT `+columns+` FROM mindmax_attachments a WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$2 AND m.workspace_id=$3) AND EXISTS(SELECT 1 FROM mindmax_notes n WHERE n.id=a.note_id AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL)`, id, p.UserID, p.WorkspaceID))
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404)
		return
	}
	if err != nil {
		fail(w, 503)
		return
	}
	f, err := h.OpenBlob(item.key)
	if err != nil {
		fail(w, 503)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() != item.Size {
		fail(w, 503)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.Name}))
	w.Header().Set("Content-Length", fmt.Sprint(item.Size))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	if r.Method != "HEAD" {
		_, _ = io.CopyBuffer(w, f, make([]byte, 32<<10))
	}
}

// OpenBlob opens a stored file by its storage key for a trusted in-process reader (the exporter);
// callers must have already authorized the attachment row the key came from.
func (h *Handler) OpenBlob(key string) (*os.File, error) {
	if h.folderFile != nil {
		if f, err := h.folderFile(key); !errors.Is(err, database.ErrNoRows) {
			return f, err
		}
	}
	return h.store.open(key)
}
