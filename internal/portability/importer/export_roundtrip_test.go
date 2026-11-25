package importer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/portability/archive"
	"github.com/grejojoby/mindmax/internal/portability/export"
)

const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82"

func TestExportRoundTripIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	owner := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	other := identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	att := attachments.New(pool, files)

	para := func(parts ...any) map[string]any {
		return map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": parts}
	}
	text := func(s string, marks ...any) map[string]any {
		n := map[string]any{"type": "text", "text": s}
		if len(marks) > 0 {
			n["marks"] = marks
		}
		return n
	}
	doc := func(blocks ...any) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": blocks})
		return b
	}
	create := func(p identity.Principal, parent, title string, content json.RawMessage) string {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, parent, title, content)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// Alpha is created first so Projects can link to it; it is then moved under Projects.
	projects := create(owner, "", "Projects", doc(para(text("All projects."))))
	alpha := create(owner, projects, "Alpha", doc(
		para(text("Back to "), text("Projects", map[string]any{"type": "link", "attrs": map[string]any{"href": "#note=" + projects}}), text(" and "), text("bold", map[string]any{"type": "bold"}), text(".")),
		map[string]any{"type": "taskList", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{
			map[string]any{"type": "taskItem", "attrs": map[string]any{"id": notes.NewID(), "checked": true, "owner": "Sam", "due": "2026-12-01"}, "content": []any{para(text("Ship it"))}},
		}},
	))
	create(owner, "", "Same", doc(para(text("one"))))
	create(owner, "", "Same", doc(para(text("two"))))
	gone := create(owner, "", "Deleted note", doc(para(text("trash me"))))
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=now() WHERE id=$1`, gone); err != nil {
		t.Fatal(err)
	}
	create(other, "", "Secret", doc(para(text("not yours"))))
	if _, err := att.Ingest(ctx, owner, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", alpha, "logo.png", strings.NewReader(png)); err != nil {
		t.Fatal(err)
	}

	ex := &export.Exporter{Pool: pool, Blob: func(key string) (io.ReadCloser, error) { return att.OpenBlob(key) }}
	read := func(p identity.Principal) (map[string][]byte, export.Manifest) {
		t.Helper()
		var buf bytes.Buffer
		m, err := ex.Write(ctx, p.UserID, p.WorkspaceID, &buf)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]byte{}
		for _, f := range zr.File {
			rc, _ := f.Open()
			out[f.Name], _ = io.ReadAll(rc)
			rc.Close()
		}
		return out, m
	}

	got, m := read(owner)
	for _, want := range []string{"Projects.md", "Projects/Alpha.md", "Projects/Alpha/_attachments/logo.png", "Same.md", "Same (2).md", export.ManifestName} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing %q in %v", want, keys(got))
		}
	}
	for name := range got {
		if strings.Contains(name, "Secret") || strings.Contains(name, "Deleted") {
			t.Fatalf("export leaked or kept %q", name)
		}
	}
	if len(m.Problems) != 0 || len(m.Notes) != 4 || len(m.Files) != 1 {
		t.Fatalf("manifest %+v", m)
	}
	// Checksums in the manifest match the archive.
	for _, n := range m.Notes {
		sum := sha256.Sum256(got[n.Path])
		if hex.EncodeToString(sum[:]) != n.SHA256 {
			t.Fatalf("note checksum %s", n.Path)
		}
	}
	for _, f := range m.Files {
		sum := sha256.Sum256(got[f.Path])
		if hex.EncodeToString(sum[:]) != f.SHA256 || f.Size != int64(len(png)) {
			t.Fatalf("file checksum %s", f.Path)
		}
	}
	md := string(got["Projects/Alpha.md"])
	for _, want := range []string{"# Alpha", "[Projects](<../Projects.md>)", "**bold**", "- [x] Ship it (owner: Sam, due: 2026-12-01)", "[logo.png](<Alpha/_attachments/logo.png>)"} {
		if !strings.Contains(md, want) {
			t.Fatalf("Alpha.md lacks %q:\n%s", want, md)
		}
	}
	// Another account exports only its own note.
	theirs, tm := read(other)
	if _, ok := theirs["Secret.md"]; !ok || len(tm.Notes) != 1 || len(tm.Files) != 0 {
		t.Fatalf("other account export %v %+v", keys(theirs), tm)
	}

	// Native archive: history, meetings and files, all checksummed, nothing from another account or the trash.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var alphaRev int64
	if err := tx.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1`, alpha).Scan(&alphaRev); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := notes.ReplaceIfRevision(ctx, tx, owner.UserID, owner.WorkspaceID, alpha, alphaRev, "Alpha", doc(para(text("Second draft")))); err != nil || !ok {
		t.Fatalf("edit Alpha: %v %v", ok, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	const meetingID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,transcript,minutes) VALUES($1,'user0','workspace0','Weekly sync','upload',$2,'{"segments":[{"text":"hello"}]}','{"summary":"short"}')`, meetingID, projects); err != nil {
		t.Fatal(err)
	}
	native := func(p identity.Principal) (map[string][]byte, export.NativeManifest) {
		t.Helper()
		var buf bytes.Buffer
		nm, err := ex.WriteNative(ctx, p.UserID, p.WorkspaceID, &buf)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]byte{}
		for _, f := range zr.File {
			rc, _ := f.Open()
			out[f.Name], _ = io.ReadAll(rc)
			rc.Close()
		}
		return out, nm
	}
	nz, nm := native(owner)
	kinds := map[string]int{}
	for _, e := range nm.Entries {
		kinds[e.Kind]++
		sum := sha256.Sum256(nz[e.Path])
		if hex.EncodeToString(sum[:]) != e.SHA256 {
			t.Fatalf("native checksum %s", e.Path)
		}
	}
	if kinds["note"] != 4 || kinds["meeting"] != 1 || kinds["file"] != 1 || len(nm.Problems) != 0 {
		t.Fatalf("native manifest %+v", nm)
	}
	if _, ok := nz["notes/"+gone+".json"]; ok {
		t.Fatal("a trashed note must not be in the native archive")
	}
	var an export.NativeNote
	if err := json.Unmarshal(nz["notes/"+alpha+".json"], &an); err != nil || an.ParentID == nil || *an.ParentID != projects || an.Revision != alphaRev+1 || !strings.Contains(string(an.Content), "Second draft") {
		t.Fatalf("native Alpha %+v %v", an, err)
	}
	if len(an.Versions) == 0 || !strings.Contains(string(an.Versions[len(an.Versions)-1].Content), "Ship it") {
		t.Fatalf("native Alpha must keep the earlier revision in its history: %+v", an.Versions)
	}
	var mt export.NativeMeeting
	if err := json.Unmarshal(nz["meetings/"+meetingID+".json"], &mt); err != nil || mt.Title != "Weekly sync" || !strings.Contains(string(mt.Transcript), "hello") || !strings.Contains(string(mt.Minutes), "short") {
		t.Fatalf("native meeting %+v %v", mt, err)
	}
	if string(nz["files/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"]) != png {
		t.Fatal("native file bytes must match")
	}
	_, om := native(other)
	if len(om.Entries) != 1 || om.Entries[0].Kind != "note" {
		t.Fatalf("other account native export %+v", om)
	}

	// Round trip: import the archive into the other account and compare.
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	for name, data := range got {
		w, _ := zw.Create("export/" + name)
		_, _ = w.Write(data)
	}
	_ = zw.Close()
	arc, err := archive.Open(bytes.NewReader(zbuf.Bytes()), int64(zbuf.Len()), archive.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	im := &Importer{Pool: pool, Attachments: att}
	rep, err := im.Run(ctx, other, "22222222-2222-4222-8222-222222222222", "export.zip", arc)
	if err != nil || rep.State != "done" {
		t.Fatalf("import %+v %v", rep, err)
	}
	var importedAlpha, parent string
	if err := pool.QueryRow(ctx, `SELECT a.id::text, p.title FROM public.mindmax_notes a JOIN public.mindmax_notes p ON p.id=a.parent_id WHERE a.owner_id='user1' AND a.title='Alpha'`).Scan(&importedAlpha, &parent); err != nil || parent != "Projects" {
		t.Fatalf("Alpha must nest under Projects: %q %v", parent, err)
	}
	var content string
	var hash []byte
	if err := pool.QueryRow(ctx, `SELECT content::text FROM public.mindmax_notes WHERE id=$1`, importedAlpha).Scan(&content); err != nil || !strings.Contains(content, "Ship it") {
		t.Fatalf("imported Alpha content: %v %s", err, content)
	}
	sum := sha256.Sum256([]byte(png))
	if err := pool.QueryRow(ctx, `SELECT content_hash FROM public.mindmax_attachments WHERE note_id=$1 AND name='logo.png'`, importedAlpha).Scan(&hash); err != nil || !bytes.Equal(hash, sum[:]) {
		t.Fatalf("the attachment must survive the round trip with the same checksum: %v", err)
	}
	if !strings.Contains(content, "#note=") {
		t.Fatalf("the link to Projects must resolve on import: %s", content)
	}

	// Restore the complete archive, into the other account and then into the account it came from
	// (new IDs, so nothing collides), and check notes, history, meeting, file and links.
	restore := func(p identity.Principal, importID string) map[string]string {
		t.Helper()
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for name, data := range nz {
			w, _ := zw.Create("mindmax-archive/" + name)
			_, _ = w.Write(data)
		}
		_ = zw.Close()
		arc, err := archive.Open(bytes.NewReader(b.Bytes()), int64(b.Len()), archive.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		rep, err := im.Run(ctx, p, importID, "mindmax-archive.zip", arc)
		if err != nil || rep.State != "done" || rep.Notes != 4 || rep.Counts["history-restored"] == 0 || rep.Counts["meeting-restored"] != 1 || rep.NeedsReview != 0 {
			t.Fatalf("restore %+v %v", rep, err)
		}
		ids := map[string]string{}
		rows, err := pool.Query(ctx, `SELECT n.title, n.id::text FROM public.mindmax_import_items i JOIN public.mindmax_notes n ON n.id=i.note_id WHERE i.import_id=$1`, importID)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var title, id string
			_ = rows.Scan(&title, &id)
			ids[title] = id
		}
		rows.Close()
		return ids
	}
	for i, p := range []identity.Principal{other, owner} {
		importID := []string{"33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"}[i]
		ids := restore(p, importID)
		ra, rp := ids["Alpha"], ids["Projects"]
		if ra == "" || rp == "" || ra == alpha || rp == projects {
			t.Fatalf("restored notes need new IDs: %v", ids)
		}
		var parentID, body string
		if err := pool.QueryRow(ctx, `SELECT parent_id::text, content::text FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2`, ra, p.UserID).Scan(&parentID, &body); err != nil || parentID != rp || !strings.Contains(body, "Second draft") {
			t.Fatalf("restored Alpha: parent %q (want %q) %v %s", parentID, rp, err, body)
		}
		var history int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_note_versions WHERE note_id=$1 AND content::text LIKE '%Ship it%' AND content::text LIKE '%#note=`+rp+`%'`, ra).Scan(&history); err != nil || history == 0 {
			t.Fatalf("restored history must hold the earlier version with its link remapped: %d %v", history, err)
		}
		var mTitle, mTranscript string
		var mNote *string
		if err := pool.QueryRow(ctx, `SELECT title, transcript::text, note_id::text FROM public.mindmax_meetings WHERE owner_id=$1 AND id<>$2 AND title='Weekly sync'`, p.UserID, meetingID).Scan(&mTitle, &mTranscript, &mNote); err != nil || mNote == nil || *mNote != rp || !strings.Contains(mTranscript, "hello") {
			t.Fatalf("restored meeting: %v %v", mNote, err)
		}
		var fileHash []byte
		if err := pool.QueryRow(ctx, `SELECT content_hash FROM public.mindmax_attachments WHERE note_id=$1 AND name='logo.png'`, ra).Scan(&fileHash); err != nil || !bytes.Equal(fileHash, sum[:]) {
			t.Fatalf("restored file: %v", err)
		}
	}
	// The original notes are untouched by restoring into their own account.
	var still string
	if err := pool.QueryRow(ctx, `SELECT content::text FROM public.mindmax_notes WHERE id=$1 AND deleted_at IS NULL`, alpha).Scan(&still); err != nil || !strings.Contains(still, "Second draft") {
		t.Fatalf("original Alpha changed: %v", err)
	}
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
