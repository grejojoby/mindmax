package notes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/grejojoby/mindmax/internal/database"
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

// lockMember checks that the member exists. The single writer serialises writes, so no row lock is needed.
func lockMember(ctx context.Context, tx *database.Tx, owner, workspace string) error {
	var member string
	return tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, owner, workspace).Scan(&member)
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
func CreateChild(ctx context.Context, tx *database.Tx, owner, workspace, parentID, title string, content json.RawMessage) (string, int64, error) {
	return CreateChildIn(ctx, tx, owner, workspace, parentID, title, content, nil)
}

// CreateChildIn is CreateChild for a note that, when it is top level, starts in project (one of the owner's active
// projects; anything else leaves it in no project). A sub-note always takes its parent's project (P7.6).
func CreateChildIn(ctx context.Context, tx *database.Tx, owner, workspace, parentID, title string, content json.RawMessage, project *string) (string, int64, error) {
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
			SELECT id,parent_id,1 AS depth FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
			UNION ALL SELECT n.id,n.parent_id,c.depth+1 FROM mindmax_notes n JOIN chain c ON n.id=c.parent_id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND c.depth<33)
			SELECT max(depth) FROM chain`, parentID, owner, workspace).Scan(&depth)
		if err == nil && depth > 0 && depth <= 31 {
			parent = &parentID
		}
	}
	hash := sha256.Sum256(body)
	id := randomUUID()
	var revision int64
	// A sub-note is always in its parent's project (P7.1).
	err = tx.QueryRow(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,parent_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,project_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,1,$8,$9,CASE WHEN $4 IS NULL
			THEN (SELECT p.id FROM mindmax_projects p WHERE p.id=$10 AND p.owner_id=$2 AND p.workspace_id=$3 AND p.archived_at IS NULL)
			ELSE (SELECT project_id FROM mindmax_notes WHERE id=$4) END) RETURNING revision`,
		id, owner, workspace, parent, title, schema, string(body), randomUUID(), hash[:], project).Scan(&revision)
	return id, revision, err
}

// ReplaceIfRevision rewrites a live note's content only when its revision is still
// expectedRevision. ok is false (and nothing changes) when the note was edited,
// trashed or removed, so a caller never overwrites a person's changes.
func ReplaceIfRevision(ctx context.Context, tx *database.Tx, owner, workspace, id string, expectedRevision int64, title string, content json.RawMessage) (revision int64, ok bool, err error) {
	body, schema, err := canonical(content)
	if err != nil || ValidateContent(title, schema, body) != nil {
		return 0, false, errors.New("invalid note content")
	}
	if err := lockMember(ctx, tx, owner, workspace); err != nil {
		return 0, false, err
	}
	var current int64
	err = tx.QueryRow(ctx, `SELECT revision FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, owner, workspace).Scan(&current)
	if errors.Is(err, database.ErrNoRows) || (err == nil && current != expectedRevision) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if err := SnapshotPrevious(ctx, tx, id); err != nil {
		return 0, false, err
	}
	hash := sha256.Sum256(body)
	err = tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=$2,schema_version=$3,content=$4,revision=revision+1,updated_at=mm_now(),latest_mutation_id=$5,latest_payload_hash=$6 WHERE id=$1 RETURNING revision`,
		id, title, schema, string(body), randomUUID(), hash[:]).Scan(&revision)
	return revision, err == nil, err
}

// NoteExists reports whether id is a live note of this member.
func NoteExists(ctx context.Context, tx *database.Tx, owner, workspace, id string) (bool, error) {
	var yes bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL)`, id, owner, workspace).Scan(&yes)
	return yes, err
}

// ErrMoveConflict reports that a note's parent is no longer the expected one; ErrMoveInvalid that the move would put a
// note inside itself, exceed 32 levels, or use a missing destination.
var (
	ErrMoveConflict = errors.New("the note has moved")
	ErrMoveInvalid  = errors.New("the move is not possible")
)

// Move sets a live note's parent (nil: top level) when its current parent is still expectedParent, with the same
// rules as the move action: no cycles, at most 32 levels including the note's sub-notes. The caller's transaction
// holds the result.
func Move(ctx context.Context, tx *database.Tx, owner, workspace, id string, expectedParent, newParent *string) error {
	if err := lockMember(ctx, tx, owner, workspace); err != nil {
		return err
	}
	var current *string
	var isTemplates bool
	err := tx.QueryRow(ctx, `SELECT parent_id,is_templates FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, owner, workspace).Scan(&current, &isTemplates)
	if errors.Is(err, database.ErrNoRows) {
		return ErrMoveInvalid
	}
	if err != nil {
		return err
	}
	same := func(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	if !same(current, expectedParent) {
		return ErrMoveConflict
	}
	if same(current, newParent) {
		return nil
	}
	if isTemplates && newParent != nil {
		return ErrMoveInvalid // the Templates note stays at the top level (D4)
	}
	destinationDepth := 0
	if newParent != nil {
		if *newParent == id {
			return ErrMoveInvalid
		}
		var depth int
		var cycle bool
		err := tx.QueryRow(ctx, `WITH RECURSIVE chain AS (
			SELECT id,parent_id,1 AS depth FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
			UNION ALL SELECT n.id,n.parent_id,c.depth+1 FROM mindmax_notes n JOIN chain c ON n.id=c.parent_id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND c.depth<40)
			SELECT coalesce(max(depth),0), coalesce(max(id=$4),0) FROM chain`, *newParent, owner, workspace, id).Scan(&depth, &cycle)
		if err != nil {
			return err
		}
		if depth == 0 || cycle {
			return ErrMoveInvalid
		}
		destinationDepth = depth
	}
	var height int
	if err := tx.QueryRow(ctx, `WITH RECURSIVE subtree AS (SELECT id,1 AS depth FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL UNION ALL SELECT n.id,s.depth+1 FROM mindmax_notes n JOIN subtree s ON n.parent_id=s.id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL AND s.depth<=32) SELECT max(depth) FROM subtree`, id, owner, workspace).Scan(&height); err != nil {
		return err
	}
	if destinationDepth+height > 32 {
		return ErrMoveInvalid
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_notes SET parent_id=$4 WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, owner, workspace, newParent); err != nil {
		return err
	}
	return FollowParentProject(ctx, tx, owner, workspace, id)
}

// FollowParentProject puts a note and all its live sub-notes in its parent's project after a move (P7.1). A note
// moved to the top level keeps its own project.
func FollowParentProject(ctx context.Context, tx *database.Tx, owner, workspace, id string) error {
	_, err := tx.Exec(ctx, `WITH RECURSIVE sub AS (
			SELECT n.id, p.project_id AS target FROM mindmax_notes n JOIN mindmax_notes p ON p.id=n.parent_id
			WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3
			UNION ALL SELECT c.id, sub.target FROM mindmax_notes c JOIN sub ON c.parent_id=sub.id WHERE c.owner_id=$2 AND c.workspace_id=$3)
		UPDATE mindmax_notes AS n SET project_id=sub.target FROM sub WHERE n.id=sub.id AND n.project_id IS NOT sub.target`, id, owner, workspace)
	return err
}

// SetProject puts a top-level note and all its live sub-notes in project (nil: no project). It reports false when the
// note is not a live top-level note of this member.
func SetProject(ctx context.Context, tx *database.Tx, owner, workspace, id string, project *string) (bool, error) {
	tag, err := tx.Exec(ctx, `WITH RECURSIVE sub AS (
			SELECT id FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND parent_id IS NULL AND deleted_at IS NULL
			UNION ALL SELECT c.id FROM mindmax_notes c JOIN sub ON c.parent_id=sub.id WHERE c.owner_id=$2 AND c.workspace_id=$3)
		UPDATE mindmax_notes AS n SET project_id=$4 FROM sub WHERE n.id=sub.id`, id, owner, workspace, project)
	if err != nil {
		return false, err
	}
	n, err := tag.RowsAffected()
	return n > 0, err
}
