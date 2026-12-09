package sharing

import (
	"errors"
	"io"
	"net/http"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

// save handles POST /api/v1/shared/{share}/notes/{note}: a person with an edit share saves a shared note's title and
// content (L3 stage 1). The note stays its owner's. The share is re-read inside the transaction, so a share made
// read-only or stopped meanwhile refuses the save; links and project grants never allow it.
func (h *Handler) save(w http.ResponseWriter, r *http.Request, p identity.Principal, shareID, noteID string) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, notes.MaxContentBytes))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(w, 413, "too_large", "The note is too large to save.")
		} else {
			fail(w, 422, "invalid", "The note could not be read.")
		}
		return
	}
	in, hash, err := notes.ParseSharedSave(raw)
	if err != nil {
		fail(w, 422, "invalid", "The note contains invalid or unsupported content.")
		return
	}
	ctx := r.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		fail(w, 503, "unavailable", "Saving is unavailable. Try again.")
		return
	}
	defer tx.Rollback()
	s, err := scanShare(tx.QueryRow(ctx, `SELECT `+shareColumns+liveShare+` AND s.id=$1 AND s.recipient_id=$2`, shareID, p.UserID))
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This note is no longer shared with you.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Saving is unavailable. Try again.")
		return
	}
	if !s.canEdit {
		fail(w, 403, "read_only", "You can no longer edit this note.")
		return
	}
	ok, err := h.visible(ctx, s, noteID)
	if err != nil {
		fail(w, 503, "unavailable", "Saving is unavailable. Try again.")
		return
	}
	if !ok {
		fail(w, 404, "not_found", "That note is not part of this share.")
		return
	}
	n, conflict, err := notes.SaveShared(ctx, tx, s.owner, s.workspace, p.UserID, noteID, in, hash)
	switch {
	case errors.Is(err, notes.ErrNoNote):
		fail(w, 404, "not_found", "That note is not part of this share.")
		return
	case errors.Is(err, notes.ErrMutationReused):
		fail(w, 409, "reused", "This save identifier was already used for different content.")
		return
	case err != nil:
		fail(w, 503, "unavailable", "Saving is unavailable. Try again.")
		return
	case conflict:
		reply(w, 409, map[string]any{"error": "This note changed while you were editing.", "code": "conflict", "note": n})
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 503, "unavailable", "Saving is unavailable. Try again.")
		return
	}
	reply(w, 200, map[string]any{"note": n})
}
