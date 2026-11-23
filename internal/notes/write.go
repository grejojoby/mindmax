package notes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// These helpers let other server features create or update a note inside their own
// transaction while keeping the same rules as an ordinary save: membership lock,
// content validation, history snapshot, revision, receipts and the sync-feed trigger.

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// NewID returns a fresh random UUID usable as a note or paragraph ID.
func NewID() string { return randomUUID() }

func lockMember(ctx context.Context, tx pgx.Tx, owner, workspace string) error {
	var member string
	return tx.QueryRow(ctx, `SELECT user_id FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2 FOR UPDATE`, owner, workspace).Scan(&member)
}

func canonical(content json.RawMessage) (json.RawMessage, int, error) {
	schema, err := documentSchema(content)
	if err != nil {
		return nil, 0, err
	}
	var v any
	if err := json.Unmarshal(content, &v); err != nil {
		return nil, 0, err
	}
	out, err := json.Marshal(v)
	return out, schema, err
}

// CreateChild inserts a note under parentID, or at the top level when the parent is
// missing, trashed, in another scope or already 31 levels deep. It returns the new
// ID and revision.
func CreateChild(ctx context.Context, tx pgx.Tx, owner, workspace, parentID, title string, content json.RawMessage) (string, int64, error) {
	body, schema, err := canonical(content)
	if err != nil || ValidateContent(title, schema, body) != nil {
		return "", 0, errors.New("invalid note content")
	}
	if err := lockMember(ctx, tx, owner, workspace); err != nil {
		return "", 0, err
	}
	var parent *string
	if validUUID(parentID) {
		var depth int
		err := tx.QueryRow(ctx, `WITH RECURSIVE chain AS (
			SELECT id,parent_id,1 AS depth FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
			UNION ALL SELECT n.id,n.parent_id,c.depth+1 FROM public.mindmax_notes n JOIN chain c ON n.id=c.parent_id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND c.depth<33)
			SELECT max(depth) FROM chain`, parentID, owner, workspace).Scan(&depth)
		if err == nil && depth > 0 && depth <= 31 {
			parent = &parentID
		}
	}
	hash := sha256.Sum256(body)
	id := randomUUID()
	var revision int64
	err = tx.QueryRow(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,parent_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,$4,$5,$6,$7,1,$8,$9) RETURNING revision`,
		id, owner, workspace, parent, title, schema, body, randomUUID(), hash[:]).Scan(&revision)
	return id, revision, err
}

// ReplaceIfRevision rewrites a live note's content only when its revision is still
// expectedRevision. ok is false (and nothing changes) when the note was edited,
// trashed or removed, so a caller never overwrites a person's changes.
func ReplaceIfRevision(ctx context.Context, tx pgx.Tx, owner, workspace, id string, expectedRevision int64, title string, content json.RawMessage) (revision int64, ok bool, err error) {
	body, schema, err := canonical(content)
	if err != nil || ValidateContent(title, schema, body) != nil {
		return 0, false, errors.New("invalid note content")
	}
	if err := lockMember(ctx, tx, owner, workspace); err != nil {
		return 0, false, err
	}
	var current int64
	err = tx.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL FOR UPDATE`, id, owner, workspace).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != expectedRevision) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if err := SnapshotPrevious(ctx, tx, id); err != nil {
		return 0, false, err
	}
	hash := sha256.Sum256(body)
	err = tx.QueryRow(ctx, `UPDATE public.mindmax_notes SET title=$2,schema_version=$3,content=$4,revision=revision+1,updated_at=clock_timestamp(),latest_mutation_id=$5,latest_payload_hash=$6 WHERE id=$1 RETURNING revision`,
		id, title, schema, body, randomUUID(), hash[:]).Scan(&revision)
	return revision, err == nil, err
}

// NoteExists reports whether id is a live note of this member.
func NoteExists(ctx context.Context, tx pgx.Tx, owner, workspace, id string) (bool, error) {
	var yes bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL)`, id, owner, workspace).Scan(&yes)
	return yes, err
}
