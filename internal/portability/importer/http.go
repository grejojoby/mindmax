package importer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/portability/archive"
	"github.com/grejojoby/mindmax/internal/portability/markdown"
	"github.com/jackc/pgx/v5"
)

const (
	queueSize  = 8
	runTimeout = 30 * time.Minute
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Handler is the HTTP surface for imports. Uploads are validated, kept on disk under the data
// directory until the import finishes (so a restart or failure can resume without a re-upload),
// and processed by one background worker so only one runner ever owns an import.
type Handler struct {
	im  *Importer
	dir string

	queue  chan job
	mu     sync.Mutex
	active map[string]bool
	limits archive.Limits
}

type job struct {
	p  identity.Principal
	id string
}

// NewHandler prepares <dataDir>/imports (private, not a symlink).
func NewHandler(im *Importer, dataDir string) (*Handler, error) {
	dir := filepath.Join(dataDir, "imports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errors.New("initialize import directory")
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid import directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, errors.New("secure import directory")
	}
	return &Handler{im: im, dir: dir, queue: make(chan job, queueSize), active: map[string]bool{}, limits: archive.DefaultLimits()}, nil
}

func (h *Handler) zipPath(id string) string { return filepath.Join(h.dir, id+".zip") }

func (h *Handler) Routes(session, fileSession func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	with := func(f func(http.ResponseWriter, *http.Request, identity.Principal)) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			p, ok := identity.PrincipalFromContext(r.Context())
			if !ok {
				fail(w, 401, "unauthorized", "Sign in to continue.")
				return
			}
			f(w, r, p)
		})
	}
	mux.Handle("GET /api/v1/imports", session(with(h.list)))
	mux.Handle("PUT /api/v1/imports/{id}", fileSession(with(h.upload)))
	mux.Handle("GET /api/v1/imports/{id}", session(with(h.status)))
	mux.Handle("POST /api/v1/imports/{id}/resume", session(with(h.resume)))
	mux.Handle("POST /api/v1/imports/{id}/rollback", session(with(h.rollback)))
	mux.HandleFunc("/api/v1/imports", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "method_not_allowed", "")
	})
	mux.HandleFunc("/api/v1/imports/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "not_found", "") })
	return mux
}

var messages = map[string]string{
	"unauthorized":       "Sign in to continue.",
	"not_found":          "Import not found.",
	"method_not_allowed": "That method is not allowed here.",
	"bad_request":        "The request is not valid.",
	"unavailable":        "Imports are unavailable. Try again shortly.",
}

func fail(w http.ResponseWriter, status int, code, message string) {
	if message == "" {
		message = messages[code]
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message, "code": code})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Status is what a client polls.
type Status struct {
	ID         string          `json:"id"`
	SourceName string          `json:"sourceName"`
	State      string          `json:"state"` // running, done, failed, rolled-back
	Queued     bool            `json:"queued"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
	Total      int             `json:"total"`     // notes planned (0 until the run begins)
	Created    int             `json:"created"`   // notes created so far
	Converted  int             `json:"converted"` // notes filled in so far
	Report     json.RawMessage `json:"report,omitempty"`
	ProjectID  *string         `json:"projectId"` // the project its notes go into (P7.6)
}

const statusColumns = `i.id::text,i.source_name,i.state,i.created_at,i.updated_at,i.report,
	(SELECT count(*) FROM public.mindmax_import_items x WHERE x.import_id=i.id),
	(SELECT count(*) FROM public.mindmax_import_items x WHERE x.import_id=i.id AND x.note_id IS NOT NULL),
	(SELECT count(*) FROM public.mindmax_import_items x WHERE x.import_id=i.id AND x.converted),i.project_id::text`

func (h *Handler) scanStatus(row pgx.Row) (Status, error) {
	var s Status
	var report []byte
	err := row.Scan(&s.ID, &s.SourceName, &s.State, &s.CreatedAt, &s.UpdatedAt, &report, &s.Total, &s.Created, &s.Converted, &s.ProjectID)
	s.CreatedAt, s.UpdatedAt = s.CreatedAt.UTC(), s.UpdatedAt.UTC()
	if s.State == "done" && len(report) > 2 {
		s.Report = report
	}
	h.mu.Lock()
	s.Queued = h.active[s.ID]
	h.mu.Unlock()
	return s, err
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id := strings.ToLower(r.PathValue("id"))
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "bad_request", "")
		return
	}
	s, err := h.scanStatus(h.im.Pool.QueryRow(r.Context(), `SELECT `+statusColumns+` FROM public.mindmax_imports i WHERE i.id=$1 AND i.owner_id=$2 AND i.workspace_id=$3`, id, p.UserID, p.WorkspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 200, s)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	rows, err := h.im.Pool.Query(r.Context(), `SELECT `+statusColumns+` FROM public.mindmax_imports i WHERE i.owner_id=$1 AND i.workspace_id=$2 ORDER BY i.created_at DESC,i.id LIMIT 20`, p.UserID, p.WorkspaceID)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer rows.Close()
	out := []Status{}
	for rows.Next() {
		s, err := h.scanStatus(rows)
		if err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
		s.Report = nil // the list stays small; fetch one import for its report
		out = append(out, s)
	}
	if rows.Err() != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 200, map[string]any{"imports": out})
}

// upload accepts a zip as application/octet-stream. The ID is chosen by the client, so a lost
// response can be retried: a repeat returns the existing import and never stores a second copy.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id := strings.ToLower(r.PathValue("id"))
	names := r.Header.Values("X-Filename")
	if !uuidPattern.MatchString(id) || len(names) != 1 {
		fail(w, 400, "bad_request", "")
		return
	}
	// P7.6: ?project=<id> imports into one of the person's active projects; ?newProject=<name> into a new one.
	q := r.URL.Query()
	projectID, newProject := strings.ToLower(q.Get("project")), strings.Join(strings.Fields(q.Get("newProject")), " ")
	for key, values := range q {
		if (key != "project" && key != "newProject") || len(values) != 1 {
			fail(w, 400, "bad_request", "")
			return
		}
	}
	if (projectID != "" && newProject != "") || (projectID != "" && !uuidPattern.MatchString(projectID)) || len([]rune(newProject)) > 200 || strings.ContainsFunc(newProject, unicode.IsControl) {
		fail(w, 400, "bad_request", "")
		return
	}
	if projectID != "" {
		var active bool
		if err := h.im.Pool.QueryRow(r.Context(), `SELECT archived_at IS NULL FROM public.mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, projectID, p.UserID, p.WorkspaceID).Scan(&active); err != nil || !active {
			fail(w, 404, "project_not_found", "That project was not found or is archived.")
			return
		}
	}
	name, err := url.PathUnescape(names[0])
	if err != nil {
		fail(w, 400, "bad_request", "")
		return
	}
	if r.ContentLength > h.limits.MaxArchiveBytes {
		fail(w, 413, "too_large", "The zip is larger than the upload limit.")
		return
	}
	var owner, workspace string
	err = h.im.Pool.QueryRow(r.Context(), `SELECT owner_id,workspace_id FROM public.mindmax_imports WHERE id=$1`, id).Scan(&owner, &workspace)
	switch {
	case err == nil && (owner != p.UserID || workspace != p.WorkspaceID):
		fail(w, 404, "not_found", "")
		return
	case err == nil:
		h.status(w, r, p) // already received
		return
	case !errors.Is(err, pgx.ErrNoRows):
		fail(w, 503, "unavailable", "")
		return
	}
	if len(h.queue) >= cap(h.queue) {
		fail(w, 429, "busy", "Other imports are still running. Try again in a few minutes.")
		return
	}

	tmp, err := os.CreateTemp(h.dir, "upload-*")
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename below
	n, err := io.Copy(tmp, io.LimitReader(r.Body, h.limits.MaxArchiveBytes+1))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if n > h.limits.MaxArchiveBytes {
		fail(w, 413, "too_large", "The zip is larger than the upload limit.")
		return
	}
	f, err := os.Open(tmp.Name())
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	// Notion wraps large exports in a zip holding one zip; import the inner one in its place.
	if size, unwrapped, uerr := h.unwrap(f, n, tmp.Name()); uerr != nil {
		f.Close()
		fail(w, 422, "archive_rejected", "This zip cannot be imported: "+uerr.Error())
		return
	} else if unwrapped {
		f.Close()
		n = size
		if f, err = os.Open(tmp.Name()); err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	arc, err := archive.Open(f, n, h.limits)
	// The archive reads its entries from f, so f stays open until the checks below have read the manifest.
	defer f.Close()
	var rej *archive.Rejected
	if errors.As(err, &rej) {
		reason := rej.Reason
		if rej.Path != "" {
			reason += " (" + rej.Path + ")"
		}
		fail(w, 422, "archive_rejected", "This zip cannot be imported: "+reason)
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	paths := make([]string, len(arc.Files))
	for i, af := range arc.Files {
		paths[i] = af.Path
	}
	native, nativeErr := findNative(arc)
	// A new project for a complete archive of one project takes that project's name (P7.6).
	if newProject != "" && nativeErr == nil && native.manifest.Project != nil {
		if name := strings.Join(strings.Fields(native.manifest.Project.Name), " "); name != "" && len([]rune(name)) <= 200 && !strings.ContainsFunc(name, unicode.IsControl) {
			newProject = name
		}
	}
	if nativeErr != nil && !errors.Is(nativeErr, errNotNative) {
		fail(w, 422, "archive_rejected", "This complete archive cannot be restored: "+nativeErr.Error()+".")
		return
	} else if nativeErr != nil && len(markdown.NewPlan(paths).Items) == 0 {
		fail(w, 422, "no_markdown", "The zip contains no Markdown files and is not a Mindmax complete archive.")
		return
	}
	f.Close()
	if err = os.Rename(tmp.Name(), h.zipPath(id)); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if err = h.record(r.Context(), p, id, cleanName(name), projectID, newProject); err != nil {
		os.Remove(h.zipPath(id))
		fail(w, 503, "unavailable", "")
		return
	}
	if !h.enqueue(job{p, id}) {
		// Nothing has run yet, so forget the upload and let the client retry.
		_, _ = h.im.Pool.Exec(r.Context(), `DELETE FROM public.mindmax_imports WHERE id=$1 AND state='running'`, id)
		os.Remove(h.zipPath(id))
		fail(w, 429, "busy", "Other imports are still running. Try again in a few minutes.")
		return
	}
	s, err := h.scanStatus(h.im.Pool.QueryRow(r.Context(), `SELECT `+statusColumns+` FROM public.mindmax_imports i WHERE i.id=$1`, id))
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 202, s)
}

// enqueue marks the import active and queues it; false if it is already active or the queue is full.
func (h *Handler) enqueue(j job) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[j.id] {
		return false
	}
	select {
	case h.queue <- j:
		h.active[j.id] = true
		return true
	default:
		return false
	}
}

func (h *Handler) isActive(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active[id]
}

// owned loads an import's state for this account; ok is false after it has written a response.
func (h *Handler) owned(w http.ResponseWriter, r *http.Request, p identity.Principal) (id, state string, ok bool) {
	id = strings.ToLower(r.PathValue("id"))
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "bad_request", "")
		return "", "", false
	}
	err := h.im.Pool.QueryRow(r.Context(), `SELECT state FROM public.mindmax_imports WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return "", "", false
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return "", "", false
	}
	return id, state, true
}

// resume restarts a failed import from its kept upload.
func (h *Handler) resume(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, state, ok := h.owned(w, r, p)
	if !ok {
		return
	}
	if state != "failed" && state != "running" {
		fail(w, 409, "finished", "This import is already finished or rolled back.")
		return
	}
	if _, err := os.Stat(h.zipPath(id)); err != nil {
		fail(w, 409, "upload_missing", "The uploaded zip is no longer on the server. Roll back, or upload it again as a new import.")
		return
	}
	if !h.enqueue(job{p, id}) {
		fail(w, 409, "busy", "This import is already running or waiting.")
		return
	}
	h.status(w, r, p)
}

func (h *Handler) rollback(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, _, ok := h.owned(w, r, p)
	if !ok {
		return
	}
	if h.isActive(id) {
		fail(w, 409, "busy", "This import is still running. Roll it back when it stops.")
		return
	}
	trashed, err := h.im.Rollback(r.Context(), p, id)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	os.Remove(h.zipPath(id))
	reply(w, 200, map[string]any{"id": id, "state": "rolled-back", "trashed": trashed})
}

// Run is the single background worker. Imports left running by a stopped server continue first.
func (h *Handler) Run(ctx context.Context) {
	rows, err := h.im.Pool.Query(ctx, `SELECT id::text,owner_id,workspace_id FROM public.mindmax_imports WHERE state='running' ORDER BY created_at`)
	if err == nil {
		for rows.Next() {
			var j job
			if rows.Scan(&j.id, &j.p.UserID, &j.p.WorkspaceID) == nil {
				h.enqueue(j)
			}
		}
		rows.Close()
	}
	h.sweep(ctx)
	tick := time.NewTicker(6 * time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.sweep(ctx)
		case j := <-h.queue:
			h.execute(ctx, j)
			h.mu.Lock()
			delete(h.active, j.id)
			h.mu.Unlock()
		}
	}
}

func (h *Handler) execute(ctx context.Context, j job) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	f, err := os.Open(h.zipPath(j.id))
	if err != nil {
		h.fail(j.id)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		h.fail(j.id)
		return
	}
	arc, err := archive.Open(f, info.Size(), h.limits)
	if err != nil {
		h.fail(j.id)
		return
	}
	var name string
	_ = h.im.Pool.QueryRow(ctx, `SELECT source_name FROM public.mindmax_imports WHERE id=$1`, j.id).Scan(&name)
	_, err = h.im.Run(ctx, j.p, j.id, name, arc)
	switch {
	case err == nil, errors.Is(err, ErrFinished):
		os.Remove(h.zipPath(j.id)) // done: the notes are the record now
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrMismatch):
		h.fail(j.id)
	}
	// Any other error already marked the import failed (Run's own handler); the zip stays for resume.
}

func (h *Handler) fail(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = h.im.Pool.Exec(ctx, `UPDATE public.mindmax_imports SET state='failed',updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND state='running'`, id)
}

// Kept uploads of failed imports and abandoned partial uploads expire, so they cannot fill the disk.
const (
	failedZipTTL = 14 * 24 * time.Hour
	partialUpTTL = 24 * time.Hour
)

// sweep removes expired files. A zip is kept while its import is running or queued.
func (h *Handler) sweep(ctx context.Context) {
	sweepDir(h.dir, time.Now(), func(id string) bool {
		if h.isActive(id) {
			return true
		}
		var state string
		err := h.im.Pool.QueryRow(ctx, `SELECT state FROM public.mindmax_imports WHERE id=$1`, id).Scan(&state)
		return err != nil && !errors.Is(err, pgx.ErrNoRows) || state == "running" // keep on doubt
	})
}

func sweepDir(dir string, now time.Time, keep func(id string) bool) (removed int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name, age := e.Name(), now.Sub(info.ModTime())
		switch {
		case strings.HasPrefix(name, "upload-") && age > partialUpTTL:
		case strings.HasSuffix(name, ".zip") && age > failedZipTTL && !keep(strings.TrimSuffix(name, ".zip")):
		default:
			continue
		}
		if os.Remove(filepath.Join(dir, name)) == nil {
			removed++
		}
	}
	return removed
}

// unwrap replaces the upload at dst with the zip inside it when that is the zip's only real entry
// (ignoring macOS metadata). The inner zip is then validated like any upload.
func (h *Handler) unwrap(f *os.File, size int64, dst string) (int64, bool, error) {
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return 0, false, nil // not a zip: archive.Open reports it
	}
	var only *zip.File
	for _, e := range zr.File {
		name := e.Name
		if strings.HasSuffix(name, "/") || strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		if only != nil {
			return 0, false, nil
		}
		only = e
	}
	if only == nil || !strings.EqualFold(path.Ext(only.Name), ".zip") {
		return 0, false, nil
	}
	if only.UncompressedSize64 > uint64(h.limits.MaxArchiveBytes) {
		return 0, false, errors.New("the zip inside the zip is larger than the upload limit")
	}
	rc, err := only.Open()
	if err != nil {
		return 0, false, errors.New("the zip inside the zip cannot be read")
	}
	defer rc.Close()
	tmp, err := os.CreateTemp(h.dir, "upload-inner-*")
	if err != nil {
		return 0, false, err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(rc, h.limits.MaxArchiveBytes+1))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || n > h.limits.MaxArchiveBytes {
		return 0, false, errors.New("the zip inside the zip cannot be read")
	}
	return n, true, os.Rename(tmp.Name(), dst)
}

// record stores a new import, and the project it goes into: an existing one, or a new one created with it in the same
// transaction under an id derived from the import, so a retried upload never creates two (P7.6).
func (h *Handler) record(ctx context.Context, p identity.Principal, id, source, projectID, newProject string) error {
	tx, err := h.im.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var project any
	created := false
	if projectID != "" {
		project = projectID
	} else if newProject != "" {
		pid := stableID(id, "project", "new")
		// A name already in use gets a number, so the restored project is told apart from the original.
		name := newProject
		for n := 2; ; n++ {
			var taken bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_projects WHERE owner_id=$1 AND workspace_id=$2 AND lower(name)=lower($3) AND id<>$4)`, p.UserID, p.WorkspaceID, name, pid).Scan(&taken); err != nil {
				return err
			}
			if !taken || n > 100 {
				break
			}
			suffix := fmt.Sprintf(" (%d)", n)
			base := []rune(newProject)
			if len(base)+len([]rune(suffix)) > 200 {
				base = base[:200-len([]rune(suffix))]
			}
			name = string(base) + suffix
		}
		if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES($1,$2,$3,$4) ON CONFLICT(id) DO NOTHING`, pid, p.UserID, p.WorkspaceID, name); err != nil {
			return err
		}
		project, created = pid, true
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_imports(id,owner_id,workspace_id,source_name,kind,state,project_id,created_project) VALUES($1,$2,$3,$4,'markdown','running',$5,$6) ON CONFLICT(id) DO NOTHING`,
		id, p.UserID, p.WorkspaceID, source, project, created); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
