// Package importer turns a validated archive of Markdown files into notes. It keeps a durable
// manifest (db/migrations/0012) so a crashed import resumes without duplicating notes and a
// bad import is undone by trashing exactly the notes it created.
//
// Run is synchronous and expects one runner per import ID. The caller must supply the same
// archive again to resume; keeping uploads on the server for automatic resume belongs to the
// HTTP API increment.
package importer

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/portability/archive"
	"github.com/grejojoby/mindmax/internal/portability/markdown"
	"github.com/grejojoby/mindmax/internal/portability/notion"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxMarkdownBytes bounds one Markdown file; a note document is capped at notes.MaxContentBytes
// and conversion expands the text, so this stays well inside it.
const MaxMarkdownBytes = 1 << 20

// maxReportEntries bounds the per-file detail kept in the stored report.
const maxReportEntries = 500

var (
	ErrNotFound = errors.New("import not found")
	ErrFinished = errors.New("import is already finished or rolled back")
	ErrMismatch = errors.New("the archive does not match this import")
)

type Importer struct {
	Pool        *pgxpool.Pool
	Attachments *attachments.Handler
}

// Entry is one finding in the conversion report.
type Entry struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// Report summarises an import. Entries is capped; Counts is complete.
type Report struct {
	ImportID     string            `json:"importId"`
	ReportNoteID string            `json:"reportNoteId,omitempty"`
	FirstNoteID  string            `json:"firstNoteId,omitempty"` // first top-level imported note
	State        string            `json:"state"`
	Notes        int               `json:"notes"`   // notes created, folder notes included
	Folders      int               `json:"folders"` // of which folders
	Converted    int               `json:"converted"`
	Attached     int               `json:"attached"`
	Skipped      []archive.Skipped `json:"skipped,omitempty"`
	Counts       map[string]int    `json:"counts,omitempty"` // warning kind -> occurrences
	NeedsReview  int               `json:"needsReview"`      // occurrences that are not informational
	Entries      []Entry           `json:"entries,omitempty"`
	Truncated    bool              `json:"truncated,omitempty"`
	// SourceMap maps each Notion page ID to the note made from it (Notion imports only).
	SourceMap map[string]string `json:"sourceMap,omitempty"`
}

type item struct {
	idx    int
	it     markdown.Item
	noteID string
	done   bool
}

// Run creates or resumes an import. importID is chosen by the caller (a UUID); calling Run
// again with the same ID and archive continues where it stopped and never duplicates notes.
func (im *Importer) Run(ctx context.Context, p identity.Principal, importID, sourceName string, arc *archive.Archive) (rep *Report, err error) {
	// A Mindmax complete archive is restored with IDs, history, meetings and files; anything else is Markdown.
	if n, err := findNative(arc); err == nil {
		return im.runNative(ctx, p, importID, sourceName, n, arc)
	} else if !errors.Is(err, errNotNative) {
		return nil, err
	}
	paths := make([]string, len(arc.Files))
	files := make(map[string]archive.File, len(arc.Files))
	for i, f := range arc.Files {
		paths[i] = f.Path
		files[f.Path] = f
	}
	kind, planPaths := "markdown", paths
	var nr *notionRun
	if notion.Detect(paths) {
		kind = "notion"
		var csvFor map[string]string
		planPaths, csvFor = notion.Prepare(paths)
		nr = &notionRun{csvFor: csvFor}
	}
	plan := markdown.NewPlan(planPaths)
	if len(plan.Items) == 0 {
		return nil, errors.New("the archive contains no Markdown files")
	}
	// Source paths in the plan have the shared root folder removed; map them back to archive paths.
	archivePath := func(p string) string {
		if plan.Root != "" {
			return plan.Root + "/" + p
		}
		return p
	}

	if err := im.beginKind(ctx, p, importID, sourceName, plan, kind); err != nil {
		return nil, err
	}
	defer func() {
		// A stopping server leaves the import running so the next start continues it.
		if err != nil && ctx.Err() == nil {
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = im.Pool.Exec(bg, `UPDATE public.mindmax_imports SET state='failed',updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND state='running'`, importID)
		}
	}()

	// Pass 1: create every note empty, so each has an ID before any link is resolved.
	items, err := im.load(ctx, importID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].noteID != "" {
			continue
		}
		parent := ""
		if pi := items[i].it.Parent; pi >= 0 {
			parent = items[pi].noteID
		}
		title := titleOf(items[i])
		if nr != nil {
			title = notionTitle(title)
		}
		id, err := im.create(ctx, p, importID, items[i], parent, title)
		if err != nil {
			return nil, err
		}
		items[i].noteID = id
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].noteID
	}

	// Pass 2: convert content, attach referenced files and fill each note in.
	for _, x := range items {
		if x.done || x.it.Source == "" {
			if !x.done {
				if err := im.mark(ctx, importID, x.idx, nil); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := im.fill(ctx, p, importID, x, plan, ids, files, archivePath, nr); err != nil {
			return nil, err
		}
	}
	return im.finish(ctx, p, importID, arc)
}

func (im *Importer) begin(ctx context.Context, p identity.Principal, importID, sourceName string, plan *markdown.Plan) error {
	return im.beginKind(ctx, p, importID, sourceName, plan, "markdown")
}

func (im *Importer) beginKind(ctx context.Context, p identity.Principal, importID, sourceName string, plan *markdown.Plan, kind string) error {
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_imports(id,owner_id,workspace_id,source_name,kind,state) VALUES($1,$2,$3,$4,$5,'running') ON CONFLICT(id) DO NOTHING`, importID, p.UserID, p.WorkspaceID, cleanName(sourceName), kind); err != nil {
		return err
	}
	var owner, workspace, state, storedKind string
	err = tx.QueryRow(ctx, `SELECT owner_id,workspace_id,state,kind FROM public.mindmax_imports WHERE id=$1 FOR UPDATE`, importID).Scan(&owner, &workspace, &state, &storedKind)
	if err != nil || owner != p.UserID || workspace != p.WorkspaceID {
		return ErrNotFound
	}
	if state == "done" || state == "rolled-back" {
		return ErrFinished
	}
	var have int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_import_items WHERE import_id=$1`, importID).Scan(&have); err != nil {
		return err
	}
	if storedKind != kind {
		// An upload is recorded before its archive is read; until the first run plans it, it takes the kind its archive
		// turns out to be (Notion export or complete archive). A planned import never changes kind.
		if have != 0 {
			return ErrMismatch
		}
		if _, err = tx.Exec(ctx, `UPDATE public.mindmax_imports SET kind=$2 WHERE id=$1`, importID, kind); err != nil {
			return err
		}
	}
	if have == 0 {
		for i, it := range plan.Items {
			if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_import_items(import_id,idx,path,source,folder,parent_idx) VALUES($1,$2,$3,$4,$5,$6)`, importID, i, it.Path, it.Source, it.Folder, it.Parent); err != nil {
				return err
			}
		}
	} else {
		rows, err := tx.Query(ctx, `SELECT idx,path,source,folder,parent_idx FROM public.mindmax_import_items WHERE import_id=$1 ORDER BY idx`, importID)
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			var idx, parent int
			var path, source string
			var folder bool
			if err = rows.Scan(&idx, &path, &source, &folder, &parent); err != nil {
				rows.Close()
				return err
			}
			if idx >= len(plan.Items) || plan.Items[idx] != (markdown.Item{Path: path, Source: source, Name: plan.Items[idx].Name, Folder: folder, Parent: parent}) {
				rows.Close()
				return ErrMismatch
			}
			n++
		}
		rows.Close()
		if rows.Err() != nil {
			return rows.Err()
		}
		if n != len(plan.Items) {
			return ErrMismatch
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_imports SET state='running',updated_at=CURRENT_TIMESTAMP WHERE id=$1`, importID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (im *Importer) load(ctx context.Context, importID string) ([]item, error) {
	rows, err := im.Pool.Query(ctx, `SELECT idx,path,source,folder,parent_idx,COALESCE(note_id::text,''),converted FROM public.mindmax_import_items WHERE import_id=$1 ORDER BY idx`, importID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []item
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.idx, &x.it.Path, &x.it.Source, &x.it.Folder, &x.it.Parent, &x.noteID, &x.done); err != nil {
			return nil, err
		}
		x.it.Name = path.Base(x.it.Path)
		out = append(out, x)
	}
	return out, rows.Err()
}

func emptyDoc() json.RawMessage {
	return json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"` + notes.NewID() + `"}}]}`)
}

func (im *Importer) create(ctx context.Context, p identity.Principal, importID string, x item, parent, title string) (string, error) {
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var existing *string
	if err = tx.QueryRow(ctx, `SELECT note_id::text FROM public.mindmax_import_items WHERE import_id=$1 AND idx=$2 FOR UPDATE`, importID, x.idx).Scan(&existing); err != nil {
		return "", err
	}
	if existing != nil { // another runner got here first
		return *existing, nil
	}
	project, err := importProject(ctx, tx, importID)
	if err != nil {
		return "", err
	}
	id, _, err := notes.CreateChildIn(ctx, tx, p.UserID, p.WorkspaceID, parent, title, emptyDoc(), project)
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_import_items SET note_id=$3 WHERE import_id=$1 AND idx=$2`, importID, x.idx, id); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

// titleOf is the placeholder title used until the file is converted.
func titleOf(x item) string {
	name := x.it.Name
	if !x.it.Folder {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	if name == "" {
		return "Untitled"
	}
	return name
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300])
	}
	if s == "" {
		return "import"
	}
	return s
}

// attachmentID is stable for an import, note and file, which makes re-attaching idempotent.
func attachmentID(importID, noteID, key string) string {
	sum := sha256.Sum256([]byte(importID + "\x00" + noteID + "\x00" + key))
	b := sum[:16]
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (im *Importer) fill(ctx context.Context, p identity.Principal, importID string, x item, plan *markdown.Plan, ids []string, files map[string]archive.File, archivePath func(string) string, nr *notionRun) error {
	var pre []markdown.Warning
	srcPath := archivePath(x.it.Source)
	csvPath := ""
	if nr != nil {
		csvPath = nr.csvFor[srcPath]
	}
	if csvPath != "" {
		srcPath = csvPath
	}
	src, ok := files[srcPath]
	if !ok {
		return im.mark(ctx, importID, x.idx, []markdown.Warning{{Kind: "missing-file", Detail: "The source file was not in the archive."}})
	}
	data, err := src.Read(MaxMarkdownBytes)
	if err == nil && csvPath != "" {
		// A Notion database: a table of its rows (its row pages nest under it); the full CSV is attached.
		md, truncated, ok := notion.CSVMarkdown(notionTitle(titleOf(x)), data)
		if !ok {
			return im.mark(ctx, importID, x.idx, []markdown.Warning{{Kind: "not-converted", Detail: "The database CSV could not be read; the note was left empty."}})
		}
		data = []byte(md)
		pre = append(pre, markdown.Warning{Kind: "database-as-table", Detail: path.Base(csvPath)})
		if truncated {
			pre = append(pre, markdown.Warning{Kind: "database-truncated", Detail: path.Base(csvPath)})
		}
		if kind := im.attach(ctx, p, importID, x.noteID, csvPath, src); kind != "" {
			pre = append(pre, markdown.Warning{Kind: kind, Detail: path.Base(csvPath)})
		}
	}
	if err != nil {
		if errors.Is(err, archive.ErrTooLarge) {
			return im.mark(ctx, importID, x.idx, []markdown.Warning{{Kind: "file-too-large", Detail: "The file is too large to import as one note; the note was left empty."}})
		}
		return err
	}
	name := path.Base(x.it.Source)
	if x.it.Folder {
		name = x.it.Name
	}
	if nr != nil {
		name = notion.CleanName(name)
	}
	res, err := markdown.Convert(data, markdown.Options{FileName: name, Resolver: plan.Resolver(x.idx, ids)})
	if err != nil {
		return im.mark(ctx, importID, x.idx, []markdown.Warning{{Kind: "not-converted", Detail: "The content could not be converted; the note was left empty."}})
	}
	warns := append(pre, res.Warnings...)
	for _, key := range res.Assets {
		f, ok := files[archivePath(key)]
		if !ok {
			warns = append(warns, markdown.Warning{Kind: "asset-missing", Detail: key})
			continue
		}
		if kind := im.attach(ctx, p, importID, x.noteID, key, f); kind != "" {
			warns = append(warns, markdown.Warning{Kind: kind, Detail: key})
		}
	}
	// Replace the content and record the item as converted in one transaction, so a crash
	// never leaves a filled note that looks unfilled.
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	_, ok, err = notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, x.noteID, 1, res.Title, res.Doc)
	if err != nil {
		return err
	}
	if !ok {
		warns = append(warns, markdown.Warning{Kind: "edited-during-import", Detail: "The note changed while importing, so its content was not replaced."})
	}
	raw, _ := json.Marshal(warns)
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_import_items SET converted=true,warnings=$3 WHERE import_id=$1 AND idx=$2`, importID, x.idx, raw); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// attach returns "" on success or a warning kind. Quota and content refusals are findings, not
// failures: the note still imports.
func (im *Importer) attach(ctx context.Context, p identity.Principal, importID, noteID, key string, f archive.File) string {
	rc, err := f.Open()
	if err != nil {
		return "asset-unreadable"
	}
	defer rc.Close()
	_, err = im.Attachments.Ingest(ctx, p, attachmentID(importID, noteID, key), noteID, path.Base(key), rc)
	return ingestKind(err)
}

// ingestKind names an attachment refusal as a finding ("" when it was attached).
func ingestKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, attachments.ErrIngestQuota):
		return "asset-quota"
	case errors.Is(err, attachments.ErrIngestTooLarge):
		return "asset-too-large"
	case errors.Is(err, attachments.ErrIngestContent), errors.Is(err, attachments.ErrIngestName):
		return "asset-rejected"
	}
	return "asset-failed"
}

func (im *Importer) mark(ctx context.Context, importID string, idx int, warns []markdown.Warning) error {
	if warns == nil {
		warns = []markdown.Warning{}
	}
	raw, _ := json.Marshal(warns)
	_, err := im.Pool.Exec(ctx, `UPDATE public.mindmax_import_items SET converted=true,warnings=$3 WHERE import_id=$1 AND idx=$2`, importID, idx, raw)
	return err
}

func (im *Importer) finish(ctx context.Context, p identity.Principal, importID string, arc *archive.Archive) (*Report, error) {
	rep := &Report{ImportID: importID, State: "done", Skipped: arc.Skipped, Counts: map[string]int{}}
	var kind string
	if err := im.Pool.QueryRow(ctx, `SELECT kind FROM public.mindmax_imports WHERE id=$1`, importID).Scan(&kind); err != nil {
		return nil, err
	}
	addEntry := func(p, kind, detail string) {
		rep.Counts[kind]++
		if len(rep.Entries) < maxReportEntries {
			rep.Entries = append(rep.Entries, Entry{p, kind, detail})
		} else {
			rep.Truncated = true
		}
	}
	rows, err := im.Pool.Query(ctx, `SELECT path,folder,warnings,parent_idx,COALESCE(note_id::text,'') FROM public.mindmax_import_items WHERE import_id=$1 ORDER BY idx`, importID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		var folder bool
		var raw []byte
		var parent int
		var noteID string
		if err := rows.Scan(&p, &folder, &raw, &parent, &noteID); err != nil {
			rows.Close()
			return nil, err
		}
		rep.Notes++
		if parent < 0 && rep.FirstNoteID == "" {
			rep.FirstNoteID = noteID
		}
		if folder {
			rep.Folders++
		}
		var warns []markdown.Warning
		_ = json.Unmarshal(raw, &warns)
		rep.Converted++
		for _, w := range warns {
			addEntry(p, w.Kind, w.Detail)
		}
		if kind == "notion" && noteID != "" {
			if id := notion.PageID(p); id != "" {
				if rep.SourceMap == nil {
					rep.SourceMap = map[string]string{}
				}
				rep.SourceMap[id] = noteID
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// A Notion page already brought in by an earlier import (not rolled back) is a likely duplicate.
	if kind == "notion" && len(rep.SourceMap) > 0 {
		prev, err := im.Pool.Query(ctx, `SELECT i.path FROM public.mindmax_import_items i JOIN public.mindmax_imports m ON m.id=i.import_id WHERE m.owner_id=$1 AND m.workspace_id=$2 AND m.kind='notion' AND m.state<>'rolled-back' AND m.id<>$3`, p.UserID, p.WorkspaceID, importID)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for prev.Next() {
			var path string
			if err := prev.Scan(&path); err != nil {
				prev.Close()
				return nil, err
			}
			if id := notion.PageID(path); id != "" && rep.SourceMap[id] != "" && !seen[id] {
				seen[id] = true
				addEntry(path, "already-imported", "This Notion page was imported before; this import made another copy.")
			}
		}
		prev.Close()
		if err := prev.Err(); err != nil {
			return nil, err
		}
	}
	rep.NeedsReview = needsReview(rep.Counts)
	if err := im.Pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments a WHERE a.note_id IN (SELECT note_id FROM public.mindmax_import_items WHERE import_id=$1 AND note_id IS NOT NULL)`, importID).Scan(&rep.Attached); err != nil {
		return nil, err
	}
	return rep, im.complete(ctx, p, importID, rep)
}

// complete writes the report note and marks the import done in one transaction. It is safe to
// repeat: an existing report note is reused, never duplicated.
func (im *Importer) complete(ctx context.Context, p identity.Principal, importID string, rep *Report) error {
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var source string
	var existing *string
	if err = tx.QueryRow(ctx, `SELECT source_name,report_note_id::text FROM public.mindmax_imports WHERE id=$1 FOR UPDATE`, importID).Scan(&source, &existing); err != nil {
		return err
	}
	if existing != nil {
		rep.ReportNoteID = *existing
	} else {
		title, doc, err := reportNote(source, rep)
		if err != nil {
			return err
		}
		project, err := importProject(ctx, tx, importID)
		if err != nil {
			return err
		}
		id, _, err := notes.CreateChildIn(ctx, tx, p.UserID, p.WorkspaceID, "", title, doc, project)
		if err != nil {
			return err
		}
		rep.ReportNoteID = id
	}
	raw, _ := json.Marshal(rep)
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_imports SET state='done',updated_at=CURRENT_TIMESTAMP,report=$2,report_note_id=$3 WHERE id=$1`, importID, raw, rep.ReportNoteID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Rollback trashes every live note the import created, children first. Trash is reversible and
// leaves notes that the person created elsewhere untouched; children a person added under an
// imported note move to the top level, as with any trash. It is idempotent.
func (im *Importer) Rollback(ctx context.Context, p identity.Principal, importID string) (trashed int, err error) {
	tx, err := im.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var owner, workspace, state string
	err = tx.QueryRow(ctx, `SELECT owner_id,workspace_id,state FROM public.mindmax_imports WHERE id=$1 FOR UPDATE`, importID).Scan(&owner, &workspace, &state)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (owner != p.UserID || workspace != p.WorkspaceID)) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if state == "rolled-back" {
		return 0, nil
	}
	var member string
	if err = tx.QueryRow(ctx, `SELECT user_id FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2 FOR UPDATE`, p.UserID, p.WorkspaceID).Scan(&member); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT note_id::text FROM public.mindmax_import_items WHERE import_id=$1 AND note_id IS NOT NULL ORDER BY idx DESC`, importID)
	if err != nil {
		return 0, err
	}
	var noteIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		noteIDs = append(noteIDs, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	var reportNote *string
	if err = tx.QueryRow(ctx, `SELECT report_note_id::text FROM public.mindmax_imports WHERE id=$1`, importID).Scan(&reportNote); err != nil {
		return 0, err
	}
	if reportNote != nil {
		noteIDs = append([]string{*reportNote}, noteIDs...)
	}
	for _, id := range noteIDs {
		hash := sha256.Sum256([]byte("import-rollback\x00" + importID + "\x00" + id))
		if _, err = tx.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=NULL WHERE parent_id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID); err != nil {
			return 0, err
		}
		tag, err := tx.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=clock_timestamp(),parent_id=NULL,favorite=false,is_templates=false,last_viewed_at=NULL,revision=revision+1,updated_at=clock_timestamp(),latest_mutation_id=$4,latest_payload_hash=$5 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, p.UserID, p.WorkspaceID, notes.NewID(), hash[:])
		if err != nil {
			return 0, err
		}
		trashed += int(tag.RowsAffected())
	}
	// A project this import created goes too, once it holds no live notes (P7.6); its grants end with it.
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_projects p USING public.mindmax_imports i
		WHERE i.id=$1 AND i.created_project AND p.id=i.project_id AND p.owner_id=$2 AND p.workspace_id=$3
		AND NOT EXISTS(SELECT 1 FROM public.mindmax_notes n WHERE n.project_id=p.id AND n.deleted_at IS NULL)`, importID, p.UserID, p.WorkspaceID); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_imports SET state='rolled-back',updated_at=CURRENT_TIMESTAMP WHERE id=$1`, importID); err != nil {
		return 0, err
	}
	return trashed, tx.Commit(ctx)
}

// notionRun carries what a Notion export adds to a Markdown import: database CSVs read as pages.
type notionRun struct{ csvFor map[string]string }

// notionTitle removes a Notion page ID from a placeholder title.
func notionTitle(title string) string {
	if t := notion.CleanName(title); t != "" {
		return t
	}
	return title
}

// importProject is the project an import's top-level notes go into (P7.6), or nil.
func importProject(ctx context.Context, tx pgx.Tx, importID string) (*string, error) {
	var project *string
	err := tx.QueryRow(ctx, `SELECT project_id::text FROM public.mindmax_imports WHERE id=$1`, importID).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return project, err
}
