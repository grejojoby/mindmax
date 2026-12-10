package vault

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/meetings"
)

type meetingFile struct {
	Version                   int             `json:"version"`
	ID                        string          `json:"id"`
	NoteID                    string          `json:"noteId"`
	Title                     string          `json:"title"`
	Source                    string          `json:"source"`
	Created                   string          `json:"createdAt"`
	Timezone                  string          `json:"timezone"`
	Duration                  *float64        `json:"durationSeconds,omitempty"`
	Parts                     json.RawMessage `json:"parts,omitempty"`
	Transcript                json.RawMessage `json:"transcript,omitempty"`
	Original                  json.RawMessage `json:"originalTranscript,omitempty"`
	Minutes                   json.RawMessage `json:"minutes,omitempty"`
	MinutesNote               *string         `json:"minutesNoteId,omitempty"`
	Transcribed               *string         `json:"transcribedAt,omitempty"`
	Deleted                   *string         `json:"audioDeletedAt,omitempty"`
	Keep                      bool            `json:"keepAudio"`
	TranscriptRevision        int             `json:"transcriptRevision"`
	MinutesTranscriptRevision *int            `json:"minutesTranscriptRevision,omitempty"`
	Chunks                    []meetingChunk  `json:"chunks,omitempty"`
}

type meetingChunk struct {
	Part, Index int
	Size        int64
	Digest      []byte
}

func (c meetingChunk) name(id string) string { return fmt.Sprintf("c-%s-%d-%d", id, c.Part, c.Index) }

func (l *layout) placeMeetings() error {
	rows, err := l.tx.Query(l.ctx, `SELECT m.id,coalesce(m.note_id,''),coalesce(v.path,'') FROM mindmax_meetings m
		LEFT JOIN mindmax_vault_meetings v ON v.meeting_id=m.id WHERE m.owner_id=? AND m.workspace_id=? ORDER BY m.id`, l.owner, l.workspace)
	if err != nil {
		return err
	}
	type location struct{ id, note, path string }
	list, err := database.Collect(rows, func(row *sql.Rows) (location, error) {
		var a location
		err := row.Scan(&a.id, &a.note, &a.path)
		a.path = filepath.FromSlash(a.path)
		return a, err
	})
	if err != nil {
		return err
	}
	for _, loc := range list {
		n := l.notes[loc.note]
		if n == nil || n.path == "" {
			continue
		}
		dir := filepath.Join(filepath.Dir(n.path), "_attachments")
		_, changed := l.pending.meetings[loc.id]
		if !changed && loc.path != "" && inside(dir, loc.path) {
			continue
		}
		f, err := l.readMeeting(loc.id)
		if err != nil {
			return err
		}
		path := loc.path
		if path == "" || !inside(dir, path) {
			if err := l.j.mkdir(dir); err != nil {
				return err
			}
			date := strings.SplitN(f.Created, "T", 2)[0]
			title := f.Title + " " + date
			if path != "" {
				title = filepath.Base(path)
			}
			stem, err := l.j.v.Available(dir, title, "")
			if err != nil {
				return err
			}
			path = filepath.Join(dir, stem)
			if loc.path == "" {
				if err := l.j.createDirectory(path); err != nil {
					return err
				}
			} else if err := l.j.rename(loc.path, path); err != nil {
				return err
			}
			change := l.pending.notes[n.id]
			change.rewrite = true
			l.pending.notes[n.id] = change
		}
		if err := l.writeMeeting(path, f); err != nil {
			return err
		}
	}
	return nil
}

func (l *layout) readMeeting(id string) (meetingFile, error) {
	f := meetingFile{Version: 1, ID: id}
	var parts, transcript, original, minutes *string
	err := l.tx.QueryRow(l.ctx, `SELECT title,note_id,source,created_at,timezone,duration_seconds,parts,transcript,
		transcript_original,minutes,minutes_note_id,transcribed_at,audio_deleted_at,keep_audio,transcript_revision,minutes_transcript_revision
		FROM mindmax_meetings WHERE id=?`, id).Scan(&f.Title, &f.NoteID, &f.Source, &f.Created, &f.Timezone, &f.Duration,
		&parts, &transcript, &original, &minutes, &f.MinutesNote, &f.Transcribed, &f.Deleted, &f.Keep, &f.TranscriptRevision, &f.MinutesTranscriptRevision)
	if err != nil {
		return f, err
	}
	f.Parts, f.Transcript, f.Original, f.Minutes = rawJSON(parts), rawJSON(transcript), rawJSON(original), rawJSON(minutes)
	rows, err := l.tx.Query(l.ctx, `SELECT part,idx,size,sha256 FROM mindmax_meeting_chunks WHERE meeting_id=? ORDER BY part,idx`, id)
	if err != nil {
		return f, err
	}
	f.Chunks, err = database.Collect(rows, func(row *sql.Rows) (meetingChunk, error) {
		var c meetingChunk
		err := row.Scan(&c.Part, &c.Index, &c.Size, &c.Digest)
		return c, err
	})
	return f, err
}

func rawJSON(raw *string) json.RawMessage {
	if raw == nil {
		return nil
	}
	return json.RawMessage(*raw)
}

func optionalJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func (l *layout) writeMeeting(path string, f meetingFile) error {
	audio := filepath.Join(path, "audio")
	if f.Deleted != nil {
		if err := l.j.stash(audio); err != nil {
			return err
		}
	} else if err := l.j.mkdir(audio); err != nil {
		return err
	}
	for _, c := range f.Chunks {
		dest := filepath.Join(audio, c.name(f.ID))
		if _, err := l.j.v.root.Lstat(dest); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		root, err := os.OpenRoot(l.audioDir)
		if err != nil {
			return err
		}
		raw, err := readAsset(root, c.name(f.ID), c.Digest)
		root.Close()
		if err != nil {
			return err
		}
		if err := l.j.publishNew(dest, raw); err != nil {
			return err
		}
		l.legacyFiles = append(l.legacyFiles, filepath.Join(l.audioDir, c.name(f.ID)))
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	meta := filepath.Join(path, "meeting.json")
	var digest []byte
	err = l.tx.QueryRow(l.ctx, `SELECT digest FROM mindmax_vault_meetings WHERE meeting_id=?`, f.ID).Scan(&digest)
	var sum Digest
	switch {
	case errors.Is(err, database.ErrNoRows):
		sum = sha256.Sum256(raw)
		err = l.j.publishNew(meta, raw)
	case err == nil:
		old, readErr := l.j.v.root.ReadFile(meta)
		if readErr != nil {
			return readErr
		}
		expected := new(Digest)
		copy(expected[:], digest)
		sum, err = l.j.save(meta, expected, old, raw)
	}
	if err != nil {
		return err
	}
	_, err = l.tx.Exec(l.ctx, `INSERT INTO mindmax_vault_meetings(meeting_id,path,digest) VALUES(?,?,?)
		ON CONFLICT(meeting_id) DO UPDATE SET path=excluded.path,digest=excluded.digest`, f.ID, filepath.ToSlash(path), sum[:])
	return err
}

func (l *layout) meetingReferences(n *indexedNote) (map[string]string, error) {
	rows, err := l.tx.Query(l.ctx, `SELECT m.id,v.path FROM mindmax_meetings m JOIN mindmax_vault_meetings v ON v.meeting_id=m.id WHERE m.note_id=?`, n.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(filepath.Dir(n.path), filepath.FromSlash(path))
		if err != nil {
			return nil, err
		}
		out[id] = filepath.ToSlash(rel)
	}
	return out, rows.Err()
}

func (v *Vault) indexMeetings(ctx context.Context, tx *database.Tx, entries []Entry, owner, workspace string) error {
	known := map[string]bool{}
	for _, e := range entries {
		if !e.Project {
			known[e.ID] = true
		}
	}
	for _, e := range entries {
		if e.File == nil {
			continue
		}
		for id, rel := range e.File.MeetingReferences() {
			path, ok := attachmentPath(e.Path, rel)
			if !ok {
				continue
			}
			meta, err := openRegular(v.root, filepath.Join(path, "meeting.json"))
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange) {
				continue
			}
			if err != nil {
				return err
			}
			raw, err := io.ReadAll(io.LimitReader(meta, 8<<20))
			meta.Close()
			if err != nil {
				return err
			}
			var f meetingFile
			if json.Unmarshal(raw, &f) != nil || f.Version != 1 || f.ID != id || f.NoteID != e.ID {
				continue
			}
			if _, err := uuid.Parse(f.ID); err != nil {
				continue
			}
			if f.MinutesNote != nil && !known[*f.MinutesNote] {
				f.MinutesNote = nil
			}
			var audio int64
			for _, c := range f.Chunks {
				audio += c.Size
			}
			if audio < 0 || audio > meetings.MaxAudioBytes {
				continue
			}
			if err := v.insertMeeting(ctx, tx, owner, workspace, f, path, audio, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *Vault) insertMeeting(ctx context.Context, tx *database.Tx, owner, workspace string, f meetingFile, path string, audio int64, raw []byte) error {
	_, err := tx.Exec(ctx, `INSERT INTO mindmax_meetings(id,owner_id,workspace_id,title,source,created_at,note_id,timezone,duration_seconds,parts,transcript,
		transcript_original,minutes,minutes_note_id,transcribed_at,audio_deleted_at,keep_audio,transcript_revision,minutes_transcript_revision,audio_bytes)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, f.ID, owner, workspace, f.Title, f.Source, f.Created, f.NoteID, f.Timezone, f.Duration, optionalJSON(f.Parts),
		optionalJSON(f.Transcript), optionalJSON(f.Original), optionalJSON(f.Minutes), f.MinutesNote, f.Transcribed, f.Deleted, f.Keep, f.TranscriptRevision, f.MinutesTranscriptRevision, audio)
	if err != nil {
		return err
	}
	for _, c := range f.Chunks {
		if c.Part < 0 || c.Part > 49 || c.Index < 0 || c.Index > 19999 || c.Size < 1 || c.Size > meetings.MaxChunkBytes || len(c.Digest) != sha256.Size {
			return errors.New("invalid meeting audio manifest")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mindmax_meeting_chunks(meeting_id,part,idx,size,sha256) VALUES(?,?,?,?,?)`, f.ID, c.Part, c.Index, c.Size, c.Digest); err != nil {
			return err
		}
	}
	sum := sha256.Sum256(raw)
	_, err = tx.Exec(ctx, `INSERT INTO mindmax_vault_meetings(meeting_id,path,digest) VALUES(?,?,?)`, f.ID, filepath.ToSlash(path), sum[:])
	return err
}

func (s *Service) OpenMeetingAudio(ctx context.Context, db *database.DB, id string) (*os.Root, error) {
	var folder, path string
	err := db.QueryRow(ctx, `SELECT c.folder,v.path FROM mindmax_vault_meetings v JOIN mindmax_meetings m ON m.id=v.meeting_id
		JOIN mindmax_vault_config c ON c.owner_id=m.owner_id AND c.workspace_id=m.workspace_id WHERE m.id=?`, id).Scan(&folder, &path)
	if err != nil {
		return nil, err
	}
	v, err := Open(folder)
	if err != nil {
		return nil, err
	}
	defer v.Close()
	return v.root.OpenRoot(filepath.Join(filepath.FromSlash(path), "audio"))
}
