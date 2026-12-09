package export

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
	"golang.org/x/text/unicode/norm"
)

// ManifestName is the archive entry that lists every note and file with its checksum.
const ManifestName = "mindmax-export.json"

type ManifestNote struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Title     string `json:"title"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updatedAt"`
	SHA256    string `json:"sha256"`
}
type ManifestFile struct {
	ID        string `json:"id"`
	NoteID    string `json:"noteId"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}
type Manifest struct {
	Format     string         `json:"format"`
	Version    int            `json:"version"`
	ExportedAt string         `json:"exportedAt"`
	Project    *ProjectInfo   `json:"project,omitempty"` // set for one project's export (P7.6)
	Notes      []ManifestNote `json:"notes"`
	Files      []ManifestFile `json:"files"`
	Problems   []string       `json:"problems"`
}

// Exporter reads one account's notes. Blob opens a stored attachment by its storage key.
type Exporter struct {
	Pool *database.DB
	Blob func(key string) (io.ReadCloser, error)
	Now  func() time.Time
}

type row struct {
	id, title string
	parent    *string
	revision  int64
	updated   time.Time
	dir, path string // dir holds the note's children and attachments, path is its .md file
}

type attachment struct {
	id, noteID, name, media, key string
	size                         int64
	hash                         []byte
}

const maxName = 120

func cleanName(s string) string {
	s = norm.NFC.String(s)
	var sb strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			sb.WriteRune(' ')
		} else {
			sb.WriteRune(r)
		}
	}
	name := strings.Trim(strings.Join(strings.Fields(sb.String()), " "), ". ")
	for utf8.RuneCountInString(name) > maxName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" {
		name = "Untitled"
	}
	return name
}

// uniqueName keeps names distinct inside one folder, ignoring case (as the importer does).
func uniqueName(used map[string]bool, name string) string {
	candidate := name
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)", name, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// rel is the URL-escaped path from the folder fromDir (empty or ending in "/") to the file at `to`.
func rel(fromDir, to string) string {
	var from []string
	if fromDir != "" {
		from = strings.Split(strings.TrimSuffix(fromDir, "/"), "/")
	}
	target := strings.Split(to, "/")
	i := 0
	for i < len(from) && i < len(target)-1 && from[i] == target[i] {
		i++
	}
	var parts []string
	for range from[i:] {
		parts = append(parts, "..")
	}
	for _, seg := range target[i:] {
		parts = append(parts, url.PathEscape(seg))
	}
	return strings.Join(parts, "/")
}

func dirOf(p string) string {
	if d := path.Dir(p); d != "." {
		return d + "/"
	}
	return ""
}

func cleanTitle(t string) string {
	if t = strings.Join(strings.Fields(t), " "); t != "" {
		return t
	}
	return "Untitled"
}

// Write streams the archive for one account. A missing or altered file is left out and listed under
// problems in the manifest; the rest of the archive is still written.
func (e *Exporter) Write(ctx context.Context, userID, workspaceID string, out io.Writer) (Manifest, error) {
	return e.WriteIn(ctx, userID, workspaceID, "", out)
}

// WriteIn is Write limited to one project when project is set (P7.6).
func (e *Exporter) WriteIn(ctx context.Context, userID, workspaceID, project string, out io.Writer) (Manifest, error) {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	m := Manifest{Format: "mindmax-markdown-export", Version: 1, ExportedAt: now().UTC().Format(time.RFC3339), Notes: []ManifestNote{}, Files: []ManifestFile{}, Problems: []string{}}
	var scope any
	if project != "" {
		scope = project
		name, err := e.ProjectName(ctx, userID, workspaceID, project)
		if err != nil {
			return m, err
		}
		m.Project = &ProjectInfo{ID: project, Name: name}
	}

	// One read snapshot, so the archive is consistent across every table it reads.
	tx, err := e.Pool.BeginRead(ctx)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()

	rs, err := tx.Query(ctx, `SELECT id,parent_id,title,revision,updated_at FROM mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND deleted_at IS NULL AND ($3 IS NULL OR project_id=$3) AND EXISTS(SELECT 1 FROM mindmax_memberships ms WHERE ms.user_id=$1 AND ms.workspace_id=$2) ORDER BY lower(title), id`, userID, workspaceID, scope)
	if err != nil {
		return m, err
	}
	byID := map[string]*row{}
	var order []*row
	for rs.Next() {
		r := &row{}
		var ts database.Time
		if err := rs.Scan(&r.id, &r.parent, &r.title, &r.revision, &ts); err != nil {
			rs.Close()
			return m, err
		}
		r.updated = ts.Time
		byID[r.id] = r
		order = append(order, r)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return m, err
	}

	atts := map[string][]attachment{}
	ars, err := tx.Query(ctx, `SELECT a.id,a.note_id,a.name,a.media_type,a.size,a.storage_key,a.content_hash FROM mindmax_attachments a JOIN mindmax_notes n ON n.id=a.note_id AND n.owner_id=a.owner_id AND n.workspace_id=a.workspace_id WHERE a.owner_id=$1 AND a.workspace_id=$2 AND n.deleted_at IS NULL AND ($3 IS NULL OR n.project_id=$3) ORDER BY a.created_at, a.id`, userID, workspaceID, scope)
	if err != nil {
		return m, err
	}
	for ars.Next() {
		var a attachment
		if err := ars.Scan(&a.id, &a.noteID, &a.name, &a.media, &a.size, &a.key, &a.hash); err != nil {
			ars.Close()
			return m, err
		}
		atts[a.noteID] = append(atts[a.noteID], a)
	}
	ars.Close()
	if err := ars.Err(); err != nil {
		return m, err
	}

	type meet struct{ title, minutes string }
	meets := map[string]meet{}
	mrs, err := tx.Query(ctx, `SELECT id,title,coalesce(minutes_note_id,'') FROM mindmax_meetings WHERE owner_id=$1 AND workspace_id=$2`, userID, workspaceID)
	if err != nil {
		return m, err
	}
	for mrs.Next() {
		var id string
		var mt meet
		if err := mrs.Scan(&id, &mt.title, &mt.minutes); err != nil {
			mrs.Close()
			return m, err
		}
		meets[id] = mt
	}
	mrs.Close()
	if err := mrs.Err(); err != nil {
		return m, err
	}

	// Layout: a note with children gets a folder of its own name beside its file, as the importer reads it.
	// A note whose parent is not in the export (for example in the trash) becomes top level.
	kidsOf := map[string][]*row{}
	var top []*row
	for _, r := range order {
		if r.parent != nil && byID[*r.parent] != nil {
			kidsOf[*r.parent] = append(kidsOf[*r.parent], r)
		} else {
			top = append(top, r)
		}
	}
	var layout func(list []*row, dir string, reserve bool)
	layout = func(list []*row, dir string, reserve bool) {
		used := map[string]bool{}
		if reserve {
			used["_attachments"] = true // keep the files folder free of a child note of that name
		}
		for _, r := range list {
			name := uniqueName(used, cleanName(r.title))
			r.path, r.dir = dir+name+".md", dir+name+"/"
			layout(kidsOf[r.id], r.dir, len(atts[r.id]) > 0)
		}
	}
	layout(top, "", false)

	zw := zip.NewWriter(out)
	put := func(name string, modified time.Time) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified})
	}
	meeting := func(id string) (string, string, bool) {
		mt, ok := meets[id]
		if !ok {
			return "", "", false
		}
		if byID[mt.minutes] == nil {
			return mt.title, "", true
		}
		return mt.title, mt.minutes, true
	}

	for _, r := range order {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT content FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, r.id, userID, workspaceID).Scan(&raw); err != nil {
			m.Problems = append(m.Problems, "Could not read note "+r.id)
			continue
		}
		var doc node
		if json.Unmarshal(raw, &doc) != nil {
			m.Problems = append(m.Problems, "Could not read the content of note "+r.id)
			continue
		}
		from := dirOf(r.path)
		link := func(id string) string {
			if t := byID[id]; t != nil && t.path != "" {
				return rel(from, t.path)
			}
			return ""
		}
		var sb strings.Builder
		sb.WriteString("# " + escape(cleanTitle(r.title)) + "\n\n")
		if body := Markdown(doc, link, meeting); strings.TrimSpace(body) != "" {
			sb.WriteString(body + "\n")
		}
		var files []ManifestFile
		used := map[string]bool{}
		for _, a := range atts[r.id] {
			files = append(files, ManifestFile{ID: a.id, NoteID: r.id, Name: a.name, MediaType: a.media, Size: a.size,
				SHA256: hex.EncodeToString(a.hash), Path: r.dir + "_attachments/" + uniqueName(used, cleanName(a.name))})
		}
		if len(files) > 0 {
			sb.WriteString("\n## Attachments\n\n")
			for _, f := range files {
				sb.WriteString("- [" + label(f.Name) + "](<" + rel(from, f.Path) + ">)\n")
			}
		}
		content := sb.String()
		w, err := put(r.path, r.updated)
		if err != nil {
			return m, err
		}
		if _, err := io.WriteString(w, content); err != nil {
			return m, err
		}
		sum := sha256.Sum256([]byte(content))
		m.Notes = append(m.Notes, ManifestNote{ID: r.id, Path: r.path, Title: r.title, Revision: r.revision, UpdatedAt: r.updated.UTC().Format(time.RFC3339), SHA256: hex.EncodeToString(sum[:])})

		for i, a := range atts[r.id] {
			ok, err := e.copyBlob(put, a, files[i].Path, r.updated)
			if err != nil {
				return m, err
			}
			if !ok {
				m.Problems = append(m.Problems, "The file "+a.name+" of note "+r.id+" is missing or changed and was left out")
				continue
			}
			m.Files = append(m.Files, files[i])
		}
	}
	sort.Slice(m.Notes, func(i, j int) bool { return m.Notes[i].Path < m.Notes[j].Path })
	w, err := put(ManifestName, now())
	if err != nil {
		return m, err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return m, err
	}
	return m, zw.Close()
}

// copyBlob writes an attachment only if its bytes match the stored checksum. The bytes are held in
// memory first (the limit is 25 MiB) so a corrupt file never reaches the archive.
func (e *Exporter) copyBlob(put func(string, time.Time) (io.Writer, error), a attachment, name string, modified time.Time) (bool, error) {
	rc, err := e.Blob(a.key)
	if err != nil {
		return false, nil
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, a.size+1))
	if err != nil || int64(len(data)) != a.size {
		return false, nil
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hex.EncodeToString(a.hash) {
		return false, nil
	}
	w, err := put(name, modified)
	if err != nil {
		return false, err
	}
	_, err = w.Write(data)
	return err == nil, err
}

// label escapes only what could end a link label early; file names keep their dots and dashes readable.
func label(s string) string {
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "<", "&lt;", ">", "&gt;").Replace(s)
}
