package projects

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/sharing"
	"github.com/jackc/pgx/v5"
)

// Read-only project grants (P7.4, docs/projects-contract.md): named people only, every live note of the project.

func (h *Handler) ownProject(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) (string, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return "", false
	}
	var exists bool
	if err := h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3)`, id, p.UserID, p.WorkspaceID).Scan(&exists); err != nil {
		unavailable(w)
		return "", false
	}
	if !exists {
		fail(w, 404, "not_found", "This project no longer exists.")
		return "", false
	}
	return id, true
}

func (h *Handler) listGrants(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := h.ownProject(ctx, w, r, p)
	if !ok {
		return
	}
	people, err := sharing.GrantRecipients(ctx, h.Pool, p.UserID, p.WorkspaceID, id)
	if err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"people": people})
}

// grant shares a project read-only with one person; repeating it changes nothing.
func (h *Handler) grant(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := h.ownProject(ctx, w, r, p)
	if !ok {
		return
	}
	var in struct {
		RecipientID string `json:"recipientId"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.RecipientID == "" || len(in.RecipientID) > 200 {
		fail(w, 400, "invalid", "Choose a person.")
		return
	}
	if in.RecipientID == p.UserID {
		fail(w, 422, "invalid", "You already own this project.")
		return
	}
	var active bool
	if err := h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_users WHERE id=$1 AND disabled_at IS NULL)`, in.RecipientID).Scan(&active); err != nil {
		unavailable(w)
		return
	}
	if !active {
		fail(w, 404, "not_found", "That person was not found.")
		return
	}
	if _, err := h.Pool.Exec(ctx, `INSERT INTO public.mindmax_project_shares(id,owner_id,workspace_id,project_id,recipient_id) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (project_id, recipient_id) WHERE revoked_at IS NULL DO NOTHING`, notes.NewID(), p.UserID, p.WorkspaceID, id, in.RecipientID); err != nil {
		unavailable(w)
		return
	}
	people, err := sharing.GrantRecipients(ctx, h.Pool, p.UserID, p.WorkspaceID, id)
	if err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"people": people})
}

func (h *Handler) revokeGrant(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := h.ownProject(ctx, w, r, p)
	if !ok {
		return
	}
	share := strings.ToLower(r.PathValue("share"))
	if !validID(share) {
		fail(w, 404, "not_found", "That share was not found.")
		return
	}
	tag, err := h.Pool.Exec(ctx, `UPDATE public.mindmax_project_shares SET revoked_at=CURRENT_TIMESTAMP WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND workspace_id=$4 AND revoked_at IS NULL`, share, id, p.UserID, p.WorkspaceID)
	if err != nil {
		unavailable(w)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, 404, "not_found", "That share was not found.")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// assignPreview says who would gain or lose read access if a top-level note moved to another project (or none).
func (h *Handler) assignPreview(ctx context.Context, w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q := r.URL.Query()
	noteID, project := strings.ToLower(q.Get("noteId")), strings.ToLower(q.Get("projectId"))
	if !validID(noteID) || (project != "" && !validID(project)) || len(q) > 2 {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	var to *string
	if project != "" {
		to = &project
		var exists bool
		if err := h.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3)`, project, p.UserID, p.WorkspaceID).Scan(&exists); err != nil || !exists {
			if err != nil {
				unavailable(w)
			} else {
				fail(w, 404, "not_found", "This project no longer exists.")
			}
			return
		}
	}
	lost, gained, err := sharing.ProjectAccessChange(ctx, h.Pool, p.UserID, p.WorkspaceID, noteID, to)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "This note no longer exists.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if lost == nil {
		lost = []string{}
	}
	if gained == nil {
		gained = []string{}
	}
	reply(w, 200, map[string]any{"lost": lost, "gained": gained})
}
