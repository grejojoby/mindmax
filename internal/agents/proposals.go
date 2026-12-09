package agents

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

// Errors from apply, discard and undo.
var (
	ErrNotFound      = errors.New("proposal not found")
	ErrNotPending    = errors.New("the proposal is no longer waiting for review")
	ErrExpired       = errors.New("the proposal has expired")
	ErrDecisions     = errors.New("every change needs a decision")
	ErrCannotUndo    = errors.New("the proposal cannot be undone")
	errStaleSentinel = errors.New("stale")
)

// StaleError lists changes that no longer fit the notes, so nothing was applied (or undone).
type StaleError struct{ OperationIDs, Titles []string }

func (e *StaleError) Error() string { return "some changes are out of date" }

// undoEntry records how to reverse one applied change.
type undoEntry struct {
	OpID       string          `json:"opId"`
	Kind       string          `json:"kind"`
	NoteID     string          `json:"noteId"`
	Revision   int64           `json:"revision"` // the note's revision right after applying
	PrevTitle  string          `json:"prevTitle,omitempty"`
	PrevBody   json.RawMessage `json:"prevContent,omitempty"`
	PrevParent *string         `json:"prevParent,omitempty"`
	NewParent  *string         `json:"newParent,omitempty"`
}

const proposalColumns = `id,request,summary,operations,state,undo IS NOT NULL,created_at,expires_at,applied_at`

func scanProposal(row interface{ Scan(...any) error }) (Proposal, error) {
	var pr Proposal
	var ops []byte
	var hasUndo bool
	var created, expires database.Time
	var applied database.NullTime
	if err := row.Scan(&pr.ID, &pr.Request, &pr.Summary, &ops, &pr.State, &hasUndo, &created, &expires, &applied); err != nil {
		return pr, err
	}
	pr.CreatedAt, pr.ExpiresAt = created.Time, expires.Time
	if applied.Valid {
		t := applied.Time
		pr.AppliedAt = &t
	}
	if err := json.Unmarshal(ops, &pr.Operations); err != nil {
		return pr, err
	}
	now := time.Now()
	if pr.State == "pending" && now.After(pr.ExpiresAt) {
		pr.State = "expired"
	}
	pr.CanUndo = pr.State == "applied" && hasUndo && pr.AppliedAt != nil && now.Before(pr.AppliedAt.Add(undoWindow))
	pr.CreatedAt, pr.ExpiresAt = pr.CreatedAt.UTC(), pr.ExpiresAt.UTC()
	if pr.AppliedAt != nil {
		t := pr.AppliedAt.UTC()
		pr.AppliedAt = &t
	}
	return pr, nil
}

// List returns the person's recent proposals, newest first.
func (h *Handler) List(ctx context.Context, p identity.Principal, limit int) ([]Proposal, error) {
	rows, err := h.Pool.Query(ctx, `SELECT `+proposalColumns+` FROM mindmax_agent_proposals WHERE owner_id=$1 AND workspace_id=$2 ORDER BY created_at DESC LIMIT $3`, p.UserID, p.WorkspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		pr, err := scanProposal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

// Get returns one of the person's proposals.
func (h *Handler) Get(ctx context.Context, p identity.Principal, id string) (Proposal, error) {
	pr, err := scanProposal(h.Pool.QueryRow(ctx, `SELECT `+proposalColumns+` FROM mindmax_agent_proposals WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID))
	if errors.Is(err, database.ErrNoRows) {
		return pr, ErrNotFound
	}
	return pr, err
}

func (h *Handler) lockProposal(ctx context.Context, tx *database.Tx, p identity.Principal, id string) (Proposal, error) {
	pr, err := scanProposal(tx.QueryRow(ctx, `SELECT `+proposalColumns+` FROM mindmax_agent_proposals WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, p.UserID, p.WorkspaceID))
	if errors.Is(err, database.ErrNoRows) {
		return pr, ErrNotFound
	}
	return pr, err
}

// Apply applies the accepted changes of a pending proposal in one transaction, after re-checking each against the
// current notes. If any accepted change is stale, nothing is applied and a *StaleError lists them. Applying an applied
// proposal again returns it unchanged.
func (h *Handler) Apply(ctx context.Context, p identity.Principal, id string, decisions map[string]bool) (Proposal, error) {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback()
	pr, err := h.lockProposal(ctx, tx, p, id)
	if err != nil {
		return pr, err
	}
	switch pr.State {
	case "applied":
		return pr, nil // idempotent
	case "expired":
		return pr, ErrExpired
	case "pending":
	default:
		return pr, ErrNotPending
	}
	if len(decisions) != len(pr.Operations) {
		return pr, ErrDecisions
	}
	stale := &StaleError{}
	var undo []undoEntry
	for i := range pr.Operations {
		op := &pr.Operations[i]
		accept, ok := decisions[op.ID]
		if !ok {
			return pr, ErrDecisions
		}
		if !accept {
			op.Decision = "rejected"
			continue
		}
		op.Decision = "accepted"
		entry, err := applyOne(ctx, tx, p, op)
		if errors.Is(err, errStaleSentinel) {
			stale.OperationIDs, stale.Titles = append(stale.OperationIDs, op.ID), append(stale.Titles, op.Title)
			continue
		}
		if err != nil {
			return pr, err
		}
		undo = append(undo, entry)
	}
	if len(stale.OperationIDs) > 0 {
		return pr, stale
	}
	ops, _ := json.Marshal(pr.Operations)
	undoRaw, _ := json.Marshal(undo)
	if _, err = tx.Exec(ctx, `UPDATE mindmax_agent_proposals SET state='applied',operations=$2,undo=$3,applied_at=mm_now() WHERE id=$1`, id, string(ops), string(undoRaw)); err != nil {
		return pr, err
	}
	if err = tx.Commit(); err != nil {
		return pr, err
	}
	return h.Get(ctx, p, id)
}

func applyOne(ctx context.Context, tx *database.Tx, p identity.Principal, op *Operation) (undoEntry, error) {
	entry := undoEntry{OpID: op.ID, Kind: op.Kind, NoteID: op.NoteID}
	switch op.Kind {
	case "create":
		parent := ""
		if op.ParentID != nil {
			ok, err := notes.NoteExists(ctx, tx, p.UserID, p.WorkspaceID, *op.ParentID)
			if err != nil {
				return entry, err
			}
			if !ok {
				return entry, errStaleSentinel // the parent was trashed or removed
			}
			parent = *op.ParentID
		}
		id, revision, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, parent, op.Title, op.Content)
		if err != nil {
			return entry, err
		}
		op.ResultNoteID, entry.NoteID, entry.Revision = id, id, revision
	case "edit":
		var title string
		var content json.RawMessage
		err := tx.QueryRow(ctx, `SELECT title,content FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, op.NoteID, p.UserID, p.WorkspaceID).Scan(&title, (*[]byte)(&content))
		if errors.Is(err, database.ErrNoRows) {
			return entry, errStaleSentinel
		}
		if err != nil {
			return entry, err
		}
		revision, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, op.NoteID, op.BaseRevision, op.Title, op.Content)
		if err != nil {
			return entry, err
		}
		if !ok {
			return entry, errStaleSentinel // edited since the proposal was made
		}
		op.ResultNoteID, entry.Revision, entry.PrevTitle, entry.PrevBody = op.NoteID, revision, title, content
	case "move":
		err := notes.Move(ctx, tx, p.UserID, p.WorkspaceID, op.NoteID, op.BaseParentID, op.ParentID)
		if errors.Is(err, notes.ErrMoveConflict) || errors.Is(err, notes.ErrMoveInvalid) {
			return entry, errStaleSentinel
		}
		if err != nil {
			return entry, err
		}
		op.ResultNoteID, entry.PrevParent, entry.NewParent = op.NoteID, op.BaseParentID, op.ParentID
	default:
		return entry, errors.New("unknown operation")
	}
	return entry, nil
}

// Discard rejects a pending proposal.
func (h *Handler) Discard(ctx context.Context, p identity.Principal, id string) (Proposal, error) {
	tag, err := h.Pool.Exec(ctx, `UPDATE mindmax_agent_proposals SET state='discarded' WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND state='pending'`, id, p.UserID, p.WorkspaceID)
	if err != nil {
		return Proposal{}, err
	}
	pr, err := h.Get(ctx, p, id)
	if err == nil && func() bool { n, _ := tag.RowsAffected(); return n == 0 }() && pr.State != "discarded" {
		return pr, ErrNotPending
	}
	return pr, err
}

// Undo reverses an applied proposal in one transaction, within 7 days and only while every note it touched is as the
// proposal left it. Created notes go to the trash, edits are restored as a new revision, moves go back.
func (h *Handler) Undo(ctx context.Context, p identity.Principal, id string) (Proposal, error) {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback()
	pr, err := h.lockProposal(ctx, tx, p, id)
	if err != nil {
		return pr, err
	}
	if pr.State == "undone" {
		return pr, nil
	}
	if !pr.CanUndo {
		return pr, ErrCannotUndo
	}
	var undo []undoEntry
	var raw []byte
	if err = tx.QueryRow(ctx, `SELECT undo FROM mindmax_agent_proposals WHERE id=$1`, id).Scan(&raw); err != nil || json.Unmarshal(raw, &undo) != nil {
		return pr, ErrCannotUndo
	}
	stale := &StaleError{}
	titles := map[string]string{}
	for _, op := range pr.Operations {
		titles[op.ID] = op.Title
	}
	for i := len(undo) - 1; i >= 0; i-- {
		e := undo[i]
		var err error
		switch e.Kind {
		case "create":
			var revision int64
			err = tx.QueryRow(ctx, `SELECT revision FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, e.NoteID, p.UserID, p.WorkspaceID).Scan(&revision)
			if err == nil && revision == e.Revision {
				hash := sha256.Sum256([]byte("agent-undo\x00" + id + "\x00" + e.NoteID))
				_, _, err = notes.Trash(ctx, tx, p.UserID, p.WorkspaceID, e.NoteID, notes.NewID(), hash[:])
			} else if err == nil || errors.Is(err, database.ErrNoRows) {
				err = errStaleSentinel
			}
		case "edit":
			var ok bool
			_, ok, err = notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, e.NoteID, e.Revision, e.PrevTitle, e.PrevBody)
			if err == nil && !ok {
				err = errStaleSentinel
			}
		case "move":
			err = notes.Move(ctx, tx, p.UserID, p.WorkspaceID, e.NoteID, e.NewParent, e.PrevParent)
			if errors.Is(err, notes.ErrMoveConflict) || errors.Is(err, notes.ErrMoveInvalid) {
				err = errStaleSentinel
			}
		}
		if errors.Is(err, errStaleSentinel) {
			stale.OperationIDs, stale.Titles = append(stale.OperationIDs, e.OpID), append(stale.Titles, titles[e.OpID])
			continue
		}
		if err != nil {
			return pr, err
		}
	}
	if len(stale.OperationIDs) > 0 {
		return pr, stale
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_agent_proposals SET state='undone' WHERE id=$1`, id); err != nil {
		return pr, err
	}
	if err = tx.Commit(); err != nil {
		return pr, err
	}
	return h.Get(ctx, p, id)
}
