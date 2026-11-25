package export

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"time"
)

// NativeManifestName lists every entry of a native archive with its checksum.
const NativeManifestName = "mindmax-native.json"

// NativeVersion is one saved revision of a note, as kept by note history.
type NativeVersion struct {
	Revision      int64           `json:"revision"`
	Title         string          `json:"title"`
	SchemaVersion int             `json:"schemaVersion"`
	UpdatedAt     string          `json:"updatedAt"`
	Content       json.RawMessage `json:"content"`
}

// NativeNote is the complete stored form of one note: the current document and its history.
type NativeNote struct {
	ID            string          `json:"id"`
	ParentID      *string         `json:"parentId"`
	Title         string          `json:"title"`
	SchemaVersion int             `json:"schemaVersion"`
	Revision      int64           `json:"revision"`
	UpdatedAt     string          `json:"updatedAt"`
	Content       json.RawMessage `json:"content"`
	Versions      []NativeVersion `json:"versions"`
}

// NativeMeeting is a meeting's metadata and derived results. Audio is not included.
type NativeMeeting struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Source          string          `json:"source"`
	Timezone        string          `json:"timezone"`
	NoteID          *string         `json:"noteId"`
	MinutesNoteID   *string         `json:"minutesNoteId"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
	DurationSeconds *float64        `json:"durationSeconds"`
	Transcript      json.RawMessage `json:"transcript"`
	Minutes         json.RawMessage `json:"minutes"`
}

// NativeEntry names one archive entry and its checksum.
type NativeEntry struct {
	Kind   string `json:"kind"` // note, meeting or file
	ID     string `json:"id"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	// File entries only.
	NoteID    string `json:"noteId,omitempty"`
	Name      string `json:"name,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Size      int64  `json:"size,omitempty"`
}

type NativeManifest struct {
	Format     string        `json:"format"`
	Version    int           `json:"version"`
	ExportedAt string        `json:"exportedAt"`
	Entries    []NativeEntry `json:"entries"`
	Problems   []string      `json:"problems"`
}

const stamp = time.RFC3339Nano

// WriteNative streams the complete archive for one account: every live note with its revision history
// (notes/<id>.json), every meeting's metadata, transcript and minutes (meetings/<id>.json), and every
// attachment of a live note (files/<id>). Meeting audio is not included.
func (e *Exporter) WriteNative(ctx context.Context, userID, workspaceID string, out io.Writer) (NativeManifest, error) {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	m := NativeManifest{Format: "mindmax-native", Version: 1, ExportedAt: now().UTC().Format(time.RFC3339), Entries: []NativeEntry{}, Problems: []string{}}
	zw := zip.NewWriter(out)
	put := func(name string, modified time.Time) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified})
	}
	writeJSON := func(kind, id, name string, modified time.Time, v any) error {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		w, err := put(name, modified)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		m.Entries = append(m.Entries, NativeEntry{Kind: kind, ID: id, Path: name, SHA256: hex.EncodeToString(sum[:])})
		return nil
	}

	// IDs first, so each note's content and history are read one note at a time.
	rs, err := e.Pool.Query(ctx, `SELECT id::text FROM public.mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND deleted_at IS NULL AND EXISTS(SELECT 1 FROM public.mindmax_memberships ms WHERE ms.user_id=$1 AND ms.workspace_id=$2) ORDER BY id`, userID, workspaceID)
	if err != nil {
		return m, err
	}
	var ids []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			rs.Close()
			return m, err
		}
		ids = append(ids, id)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return m, err
	}
	for _, id := range ids {
		var n NativeNote
		var updated time.Time
		var content []byte
		err := e.Pool.QueryRow(ctx, `SELECT id::text,parent_id::text,title,schema_version,revision,updated_at,content FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, userID, workspaceID).
			Scan(&n.ID, &n.ParentID, &n.Title, &n.SchemaVersion, &n.Revision, &updated, &content)
		if err != nil {
			m.Problems = append(m.Problems, "Could not read note "+id)
			continue
		}
		n.UpdatedAt, n.Content, n.Versions = updated.UTC().Format(stamp), content, []NativeVersion{}
		vs, err := e.Pool.Query(ctx, `SELECT revision,title,schema_version,updated_at,content FROM public.mindmax_note_versions WHERE owner_id=$1 AND workspace_id=$2 AND note_id=$3 ORDER BY revision`, userID, workspaceID, id)
		if err != nil {
			return m, err
		}
		for vs.Next() {
			var v NativeVersion
			var at time.Time
			var body []byte
			if err := vs.Scan(&v.Revision, &v.Title, &v.SchemaVersion, &at, &body); err != nil {
				vs.Close()
				return m, err
			}
			v.UpdatedAt, v.Content = at.UTC().Format(stamp), body
			n.Versions = append(n.Versions, v)
		}
		vs.Close()
		if err := vs.Err(); err != nil {
			return m, err
		}
		if err := writeJSON("note", id, "notes/"+id+".json", updated, n); err != nil {
			return m, err
		}
	}

	ms, err := e.Pool.Query(ctx, `SELECT id::text,title,source,timezone,note_id::text,minutes_note_id::text,created_at,updated_at,duration_seconds,transcript,minutes FROM public.mindmax_meetings WHERE owner_id=$1 AND workspace_id=$2 ORDER BY created_at,id`, userID, workspaceID)
	if err != nil {
		return m, err
	}
	var meetings []NativeMeeting
	var meetingTimes []time.Time
	for ms.Next() {
		var mt NativeMeeting
		var created, updated time.Time
		var transcript, minutes []byte
		if err := ms.Scan(&mt.ID, &mt.Title, &mt.Source, &mt.Timezone, &mt.NoteID, &mt.MinutesNoteID, &created, &updated, &mt.DurationSeconds, &transcript, &minutes); err != nil {
			ms.Close()
			return m, err
		}
		mt.CreatedAt, mt.UpdatedAt = created.UTC().Format(stamp), updated.UTC().Format(stamp)
		mt.Transcript, mt.Minutes = orNull(transcript), orNull(minutes)
		meetings = append(meetings, mt)
		meetingTimes = append(meetingTimes, updated)
	}
	ms.Close()
	if err := ms.Err(); err != nil {
		return m, err
	}
	for i, mt := range meetings {
		if err := writeJSON("meeting", mt.ID, "meetings/"+mt.ID+".json", meetingTimes[i], mt); err != nil {
			return m, err
		}
	}

	ars, err := e.Pool.Query(ctx, `SELECT a.id::text,a.note_id::text,a.name,a.media_type,a.size,a.storage_key,a.content_hash,a.created_at FROM public.mindmax_attachments a JOIN public.mindmax_notes n ON n.id=a.note_id AND n.owner_id=a.owner_id AND n.workspace_id=a.workspace_id WHERE a.owner_id=$1 AND a.workspace_id=$2 AND n.deleted_at IS NULL ORDER BY a.created_at,a.id`, userID, workspaceID)
	if err != nil {
		return m, err
	}
	type file struct {
		a       attachment
		created time.Time
	}
	var files []file
	for ars.Next() {
		var f file
		if err := ars.Scan(&f.a.id, &f.a.noteID, &f.a.name, &f.a.media, &f.a.size, &f.a.key, &f.a.hash, &f.created); err != nil {
			ars.Close()
			return m, err
		}
		files = append(files, f)
	}
	ars.Close()
	if err := ars.Err(); err != nil {
		return m, err
	}
	for _, f := range files {
		name := "files/" + f.a.id
		ok, err := e.copyBlob(put, f.a, name, f.created)
		if err != nil {
			return m, err
		}
		if !ok {
			m.Problems = append(m.Problems, "The file "+f.a.name+" of note "+f.a.noteID+" is missing or changed and was left out")
			continue
		}
		m.Entries = append(m.Entries, NativeEntry{Kind: "file", ID: f.a.id, Path: name, SHA256: hex.EncodeToString(f.a.hash), NoteID: f.a.noteID, Name: f.a.name, MediaType: f.a.media, Size: f.a.size})
	}

	w, err := put(NativeManifestName, now())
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

func orNull(b []byte) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return b
}
