package notes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
)

// SharedSave is one save of a shared note by a person with edit access (L3 stage 1, decision 0010). It is the
// owner's save without a project: the same fields, validation, revision check and idempotent receipt.
type SharedSave struct {
	MutationID       string          `json:"mutationId"`
	ExpectedRevision int64           `json:"expectedRevision"`
	Title            string          `json:"title"`
	SchemaVersion    int             `json:"schemaVersion"`
	Content          json.RawMessage `json:"content"`
}

var (
	// ErrInvalidSave means the request is malformed or the content is not a valid note.
	ErrInvalidSave = errors.New("invalid note save")
	// ErrMutationReused means the save identifier was already used for different content.
	ErrMutationReused = errors.New("save identifier reused")
	// ErrNoNote means the note is not live (trashed or gone).
	ErrNoNote = errors.New("note not found")
)

// ParseSharedSave validates a save body exactly like an owner's save and returns it with its receipt hash.
func ParseSharedSave(raw []byte) (SharedSave, []byte, error) {
	var fields map[string]json.RawMessage
	if strictJSON(raw, &fields) != nil {
		return SharedSave{}, nil, ErrInvalidSave
	}
	for _, key := range []string{"mutationId", "expectedRevision", "title", "schemaVersion", "content"} {
		if v, ok := fields[key]; !ok || string(v) == "null" {
			return SharedSave{}, nil, ErrInvalidSave
		}
	}
	var in SharedSave
	if strictJSON(raw, &in) != nil || !validUUID(in.MutationID) || in.ExpectedRevision < 1 || in.ExpectedRevision >= 9007199254740991 ||
		!utf8.ValidString(in.Title) || strings.ContainsRune(in.Title, 0) || utf8.RuneCountInString(in.Title) > 300 || !documentMatchesSchema(in.Content, in.SchemaVersion) {
		return SharedSave{}, nil, ErrInvalidSave
	}
	var content any
	_ = json.Unmarshal(in.Content, &content)
	in.Content, _ = json.Marshal(content)
	in.MutationID = strings.ToLower(in.MutationID)
	canonical, _ := json.Marshal(in)
	hash := sha256.Sum256(canonical)
	return in, hash[:], nil
}

// SaveShared applies a shared editor's save to the owner's live note id and records editor as its last editor.
// The caller has already checked that editor may edit this note. A stale expectedRevision changes nothing and
// returns conflict with the current note; replaying the last save returns it unchanged.
func SaveShared(ctx context.Context, tx *database.Tx, owner, workspace, editor, id string, in SharedSave, hash []byte) (note Note, conflict bool, err error) {
	var mutation string
	var receipt []byte
	var updated database.Time
	var content []byte
	var deleted database.NullTime
	err = tx.QueryRow(ctx, `SELECT `+noteColumns+`,latest_mutation_id,latest_payload_hash,deleted_at FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`,
		id, owner, workspace).Scan(&note.ID, &note.Title, &note.Revision, &updated, &note.SchemaVersion, &content, &mutation, &receipt, &deleted)
	if errors.Is(err, database.ErrNoRows) || (err == nil && deleted.Valid) {
		return Note{}, false, ErrNoNote
	}
	if err != nil {
		return Note{}, false, err
	}
	note.UpdatedAt = updated.Time.UTC()
	note.Content = content
	if mutation == in.MutationID {
		if !bytes.Equal(receipt, hash) {
			return Note{}, false, ErrMutationReused
		}
		return note, false, nil
	}
	if note.Revision != in.ExpectedRevision {
		return note, true, nil
	}
	if err = SnapshotPrevious(ctx, tx, id); err != nil {
		return Note{}, false, err
	}
	if _, err = tx.Exec(ctx, `INSERT OR REPLACE INTO mindmax_editor_context(singleton, editor) VALUES (1, $1)`, editor); err != nil {
		return Note{}, false, err
	}
	note, err = scanNote(tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=$2,schema_version=$3,content=$4,revision=revision+1,updated_at=mm_now(),latest_mutation_id=$5,latest_payload_hash=$6 WHERE id=$1 RETURNING `+noteColumns,
		id, in.Title, in.SchemaVersion, string(in.Content), in.MutationID, hash))
	if err != nil {
		return Note{}, false, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM mindmax_editor_context WHERE singleton = 1`)
	return note, false, err
}
