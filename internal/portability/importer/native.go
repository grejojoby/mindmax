package importer

// Restoring a Mindmax complete archive (export format mindmax-native, see docs/export-contract.md).
// It runs on the same durable manifest as a Markdown import: one item per note, created empty in a
// first pass so every note has a new ID, then filled in a second pass. Notes, meetings and files get
// new IDs (an archive may be restored into the account it came from), links and meeting blocks are
// rewritten to them, and each note's saved history is replayed as revisions before its current content.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/portability/archive"
	"github.com/grejojoby/mindmax/internal/portability/export"
	"github.com/grejojoby/mindmax/internal/portability/markdown"
)

// maxNativeNoteBytes bounds one note file: the current document plus its kept history.
const maxNativeNoteBytes = 64 << 20

var errNotNative = errors.New("not a complete archive")

type nativeArchive struct {
	root     string
	manifest export.NativeManifest
	files    map[string]archive.File
	bad      map[string]bool // entries whose checksum does not match
}

// findNative reports whether the archive is a complete archive: mindmax-native.json at the root,
// or inside one shared top-level folder.
func findNative(arc *archive.Archive) (*nativeArchive, error) {
	files := make(map[string]archive.File, len(arc.Files))
	root := ""
	for _, f := range arc.Files {
		files[f.Path] = f
		if f.Path == export.NativeManifestName {
			root = "."
		} else if dir, name := path.Split(f.Path); name == export.NativeManifestName && strings.Count(dir, "/") == 1 && root == "" {
			root = strings.TrimSuffix(dir, "/")
		}
	}
	if root == "" {
		return nil, errNotNative
	}
	at := func(p string) string {
		if root == "." {
			return p
		}
		return root + "/" + p
	}
	data, err := files[at(export.NativeManifestName)].Read(16 << 20)
	if err != nil {
		return nil, err
	}
	n := &nativeArchive{root: root, files: map[string]archive.File{}, bad: map[string]bool{}}
	if json.Unmarshal(data, &n.manifest) != nil || n.manifest.Format != "mindmax-native" || n.manifest.Version != 1 {
		return nil, errors.New("this complete archive is from an unsupported version")
	}
	for _, e := range n.manifest.Entries {
		if f, ok := files[at(e.Path)]; ok {
			n.files[e.Path] = f
		}
	}
	return n, nil
}

// read returns an entry's bytes after checking them against the manifest; ok is false when the entry is
// missing or altered.
func (n *nativeArchive) read(e export.NativeEntry, limit int64) ([]byte, bool) {
	f, ok := n.files[e.Path]
	if !ok {
		return nil, false
	}
	data, err := f.Read(limit)
	if err != nil {
		return nil, false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != e.SHA256 {
		n.bad[e.Path] = true
		return nil, false
	}
	return data, true
}

// stableID derives the restored ID of an archived object, so resuming never creates a second copy.
func stableID(importID, kind, oldID string) string { return attachmentID(importID, kind, oldID) }

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (im *Importer) runNative(ctx context.Context, p identity.Principal, importID, sourceName string, n *nativeArchive, arc *archive.Archive) (rep *Report, err error) {
	// Read every note's identity and parent to plan the tree (parents first).
	type planned struct {
		entry  export.NativeEntry
		id     string
		parent string
		title  string
	}
	byOld := map[string]*planned{}
	var all []*planned
	for _, e := range n.manifest.Entries {
		if e.Kind != "note" || !uuidRe.MatchString(e.ID) || e.Path != "notes/"+e.ID+".json" {
			continue
		}
		data, ok := n.read(e, maxNativeNoteBytes)
		if !ok {
			continue // reported below as a missing or altered note
		}
		var head struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parentId"`
			Title    string  `json:"title"`
		}
		if json.Unmarshal(data, &head) != nil || head.ID != e.ID {
			n.bad[e.Path] = true
			continue
		}
		x := &planned{entry: e, id: e.ID, title: head.Title}
		if head.ParentID != nil {
			x.parent = *head.ParentID
		}
		byOld[x.id] = x
		all = append(all, x)
	}
	if len(all) == 0 {
		return nil, errors.New("the complete archive contains no readable notes")
	}
	sort.Slice(all, func(i, j int) bool { return all[i].id < all[j].id })
	// Parents before children; a parent that is not in the archive (or a cycle) makes a note top level.
	var order []*planned
	index := map[string]int{}
	var visit func(x *planned, depth int)
	visit = func(x *planned, depth int) {
		if _, done := index[x.id]; done {
			return
		}
		if pp := byOld[x.parent]; pp != nil && depth < 64 {
			visit(pp, depth+1)
		}
		index[x.id] = len(order)
		order = append(order, x)
	}
	for _, x := range all {
		visit(x, 0)
	}
	plan := &markdown.Plan{}
	for _, x := range order {
		parent := -1
		if pi, ok := index[x.parent]; ok && pi < index[x.id] {
			parent = pi
		}
		plan.Items = append(plan.Items, markdown.Item{Path: x.entry.Path, Source: x.entry.Path, Name: path.Base(x.entry.Path), Parent: parent})
	}

	if err := im.beginKind(ctx, p, importID, sourceName, plan, "native"); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil && ctx.Err() == nil {
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5e9)
			defer cancel()
			_, _ = im.Pool.Exec(bg, `UPDATE mindmax_imports SET state='failed',updated_at=mm_now() WHERE id=$1 AND state='running'`, importID)
		}
	}()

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
		id, err := im.create(ctx, p, importID, items[i], parent, titleOf(items[i]))
		if err != nil {
			return nil, err
		}
		items[i].noteID = id
	}
	newNote := map[string]string{}
	for i, x := range order {
		newNote[x.id] = items[i].noteID
	}

	// Meetings: restored with derived IDs, attached to the restored notes. Audio is never in an archive.
	newMeeting := map[string]string{}
	meetingWarns := map[string][]markdown.Warning{} // by old note ID
	for _, e := range n.manifest.Entries {
		if e.Kind != "meeting" || !uuidRe.MatchString(e.ID) {
			continue
		}
		data, ok := n.read(e, 16<<20)
		var mt export.NativeMeeting
		if !ok || json.Unmarshal(data, &mt) != nil || mt.ID != e.ID {
			meetingWarns[""] = append(meetingWarns[""], markdown.Warning{Kind: "meeting-unreadable", Detail: e.Path})
			continue
		}
		id := stableID(importID, "meeting", mt.ID)
		newMeeting[mt.ID] = id
		var noteID, minutesID any
		owner := ""
		if mt.NoteID != nil && newNote[*mt.NoteID] != "" {
			noteID, owner = newNote[*mt.NoteID], *mt.NoteID
		}
		if mt.MinutesNoteID != nil && newNote[*mt.MinutesNoteID] != "" {
			minutesID = newNote[*mt.MinutesNoteID]
		}
		source := mt.Source
		if source != "recording" && source != "upload" && source != "native" {
			source = "upload"
		}
		title := strings.TrimSpace(mt.Title)
		if title == "" {
			title = "Meeting"
		}
		if r := []rune(title); len(r) > 300 {
			title = string(r[:300])
		}
		tz := mt.Timezone
		if tz == "" || len(tz) > 64 {
			tz = "UTC"
		}
		if _, err := im.Pool.Exec(ctx, `INSERT INTO mindmax_meetings(id,owner_id,workspace_id,title,source,timezone,note_id,minutes_note_id,created_at,updated_at,duration_seconds,transcript,minutes)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT(id) DO NOTHING`,
			id, p.UserID, p.WorkspaceID, title, source, tz, noteID, minutesID, stampText(mt.CreatedAt), stampText(mt.UpdatedAt), mt.DurationSeconds, nullJSON(mt.Transcript), nullJSON(mt.Minutes)); err != nil {
			return nil, err
		}
		meetingWarns[owner] = append(meetingWarns[owner], markdown.Warning{Kind: "meeting-restored", Detail: title + " (audio is not in archives)"})
	}

	filesOf := map[string][]export.NativeEntry{}
	for _, e := range n.manifest.Entries {
		if e.Kind == "file" {
			filesOf[e.NoteID] = append(filesOf[e.NoteID], e)
		}
	}

	// Findings that belong to no restored note are reported on the first one.
	var orphan []markdown.Warning
	orphan = append(orphan, meetingWarns[""]...)
	for _, e := range n.manifest.Entries {
		if e.Kind == "note" && byOld[e.ID] == nil {
			orphan = append(orphan, markdown.Warning{Kind: "archive-entry-lost", Detail: e.Path})
		}
	}

	for i, x := range order {
		it := items[i]
		if it.done {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		warns := append([]markdown.Warning{}, meetingWarns[x.id]...)
		if i == 0 {
			warns = append(warns, orphan...)
		}
		data, ok := n.read(x.entry, maxNativeNoteBytes)
		var nn export.NativeNote
		if !ok || json.Unmarshal(data, &nn) != nil {
			if err := im.mark(ctx, importID, it.idx, append(warns, markdown.Warning{Kind: "checksum-mismatch", Detail: "The note file is missing or altered; the note was left empty."})); err != nil {
				return nil, err
			}
			continue
		}
		for _, f := range filesOf[x.id] {
			fileData, ok := n.read(f, 26<<20)
			if !ok {
				warns = append(warns, markdown.Warning{Kind: "checksum-mismatch", Detail: f.Name})
				continue
			}
			if kind := im.ingest(ctx, p, attachmentID(importID, it.noteID, f.ID), it.noteID, f.Name, fileData); kind != "" {
				warns = append(warns, markdown.Warning{Kind: kind, Detail: f.Name})
			}
		}
		unresolved := 0
		rewrite := func(doc json.RawMessage) (json.RawMessage, bool) {
			var v any
			if json.Unmarshal(doc, &v) != nil {
				return nil, false
			}
			unresolved += remap(v, newNote, newMeeting)
			out, err := json.Marshal(v)
			return out, err == nil
		}
		// History first (oldest to newest), then the current document, in one transaction: a crash
		// leaves the note untouched and the resume replays it from the start.
		tx, err := im.Pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		rev := int64(1)
		replayed, skipped := 0, 0
		apply := func(title string, doc json.RawMessage) (bool, error) {
			body, ok := rewrite(doc)
			if !ok {
				return false, nil
			}
			next, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, it.noteID, rev, title, body)
			if err != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					return false, err
				}
				return false, nil // content this server does not accept: reported, not fatal
			}
			if ok {
				rev = next
			}
			return ok, nil
		}
		for _, v := range nn.Versions {
			ok, err := apply(v.Title, v.Content)
			if err != nil {
				tx.Rollback()
				return nil, err
			}
			if ok {
				replayed++
			} else {
				skipped++
			}
		}
		ok, err = apply(nn.Title, nn.Content)
		if err != nil {
			tx.Rollback()
			return nil, err
		}
		if !ok {
			warns = append(warns, markdown.Warning{Kind: "not-converted", Detail: "The note's content was not accepted; the note was left empty."})
		}
		if replayed > 0 {
			warns = append(warns, markdown.Warning{Kind: "history-restored", Detail: plural(replayed, "earlier version", "earlier versions")})
		}
		if skipped > 0 {
			warns = append(warns, markdown.Warning{Kind: "history-skipped", Detail: plural(skipped, "earlier version", "earlier versions")})
		}
		if unresolved > 0 {
			warns = append(warns, markdown.Warning{Kind: "unresolved-link", Detail: plural(unresolved, "link", "links") + " to notes not in the archive"})
		}
		raw, _ := json.Marshal(warns)
		if _, err = tx.Exec(ctx, `UPDATE mindmax_import_items SET converted=true,warnings=$3 WHERE import_id=$1 AND idx=$2`, importID, it.idx, string(raw)); err != nil {
			tx.Rollback()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	rep, err = im.finish(ctx, p, importID, arc)
	if err != nil {
		return nil, err
	}
	return rep, nil
}

// stampText normalises an archive timestamp (RFC 3339, from PostgreSQL or SQLite exports) to the stored UTC text.
func stampText(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return database.TS(t)
	}
	return database.TS(time.Now())
}

func nullJSON(r json.RawMessage) any {
	if len(r) == 0 || string(r) == "null" {
		return nil
	}
	return string(r)
}

// remap rewrites `#note=<old>` links and meeting-block IDs in place and returns how many note links
// pointed outside the archive (those keep their text and lose the link).
func remap(v any, newNote, newMeeting map[string]string) (unresolved int) {
	switch n := v.(type) {
	case map[string]any:
		if n["type"] == "meetingBlock" {
			if a, ok := n["attrs"].(map[string]any); ok {
				if old, ok := a["meetingId"].(string); ok {
					if id, ok := newMeeting[old]; ok {
						a["meetingId"] = id
					} else {
						a["meetingId"] = nil
					}
				}
			}
		}
		if marks, ok := n["marks"].([]any); ok {
			kept := marks[:0]
			for _, m := range marks {
				mk, _ := m.(map[string]any)
				if mk != nil && mk["type"] == "link" {
					if a, ok := mk["attrs"].(map[string]any); ok {
						if h, ok := a["href"].(string); ok && strings.HasPrefix(h, "#note=") {
							if id, ok := newNote[strings.ToLower(strings.TrimPrefix(h, "#note="))]; ok {
								a["href"] = "#note=" + id
							} else {
								unresolved++
								continue
							}
						}
					}
				}
				kept = append(kept, m)
			}
			if len(kept) == 0 {
				delete(n, "marks")
			} else {
				n["marks"] = kept
			}
		}
		for _, c := range n {
			unresolved += remap(c, newNote, newMeeting)
		}
	case []any:
		for _, c := range n {
			unresolved += remap(c, newNote, newMeeting)
		}
	}
	return unresolved
}

// ingest attaches bytes already read from the archive; it returns "" or a finding kind.
func (im *Importer) ingest(ctx context.Context, p identity.Principal, id, noteID, name string, data []byte) string {
	_, err := im.Attachments.Ingest(ctx, p, id, noteID, name, bytes.NewReader(data))
	return ingestKind(err)
}
