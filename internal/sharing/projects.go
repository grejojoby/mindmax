package sharing

import (
	"context"
	"errors"
	"net/http"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5"
)

// liveProjectGrant selects live project grants (P7.4) from active owners. Callers add their own conditions.
const liveProjectGrant = ` FROM public.mindmax_project_shares s JOIN public.mindmax_users u ON u.id=s.owner_id
	JOIN public.mindmax_projects pr ON pr.id=s.project_id AND pr.owner_id=s.owner_id AND pr.workspace_id=s.workspace_id
	WHERE s.revoked_at IS NULL AND u.disabled_at IS NULL`

// ProjectGrantNoteSQL is an EXISTS condition, for other packages, that a live project grant $share for recipient
// $recipient covers the note aliased n.
const ProjectGrantNoteSQL = `EXISTS(SELECT 1` + liveProjectGrant + ` AND s.id=%s AND s.recipient_id=%s
	AND n.project_id IN (SELECT public.mindmax_project_branch(s.project_id)) AND n.owner_id=s.owner_id AND n.workspace_id=s.workspace_id AND n.deleted_at IS NULL)`

// projectGrant loads a live project grant by id for its recipient as a share.
func (h *Handler) projectGrant(ctx context.Context, id, recipient string) (share, error) {
	s := share{id: id, include: true, recipient: &recipient}
	err := h.Pool.QueryRow(ctx, `SELECT s.owner_id,s.workspace_id,s.project_id::text,u.name`+liveProjectGrant+` AND s.id=$1 AND s.recipient_id=$2`, id, recipient).
		Scan(&s.owner, &s.workspace, &s.project, &s.ownerName)
	return s, err
}

// sharedProject lists a shared project's top-level notes for its recipient.
func (h *Handler) sharedProject(w http.ResponseWriter, r *http.Request, p identity.Principal, id string) {
	if !validUUID(id) {
		fail(w, 404, "not_found", "Not found.")
		return
	}
	ctx := r.Context()
	s, err := h.projectGrant(ctx, id, p.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "This project is no longer shared with you.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	var name string
	if err := h.Pool.QueryRow(ctx, `SELECT name FROM public.mindmax_projects WHERE id=$1`, s.project).Scan(&name); err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	rows, err := h.Pool.Query(ctx, `SELECT id::text,title FROM public.mindmax_notes WHERE project_id IN (SELECT public.mindmax_project_branch($1::uuid)) AND owner_id=$2 AND workspace_id=$3 AND parent_id IS NULL AND deleted_at IS NULL
		ORDER BY lower(title),id LIMIT 501`, s.project, s.owner, s.workspace)
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	defer rows.Close()
	notes := []Item{}
	for rows.Next() {
		var it Item
		if rows.Scan(&it.ID, &it.Title) == nil {
			notes = append(notes, it)
		}
	}
	truncated := len(notes) > 500
	if truncated {
		notes = notes[:500]
	}
	reply(w, 200, map[string]any{"projectId": s.project, "name": name, "ownerName": s.ownerName, "notes": notes, "truncated": truncated})
}

// Inherited is the project grant a note inherits, shown in its Share panel.
type Inherited struct {
	ProjectID   string   `json:"projectId"`
	ProjectName string   `json:"projectName"`
	People      []string `json:"people"`
}

// inheritedGrants names who can read the owner's note through its project; nil when there is no project.
func (h *Handler) inheritedGrants(ctx context.Context, p identity.Principal, noteID string) (*Inherited, error) {
	var project, name *string
	err := h.Pool.QueryRow(ctx, `SELECT n.project_id::text, pr.name FROM public.mindmax_notes n LEFT JOIN public.mindmax_projects pr ON pr.id=n.project_id
		WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3`, noteID, p.UserID, p.WorkspaceID).Scan(&project, &name)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && project == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	people, err := EffectiveRecipients(ctx, h.Pool, p.UserID, p.WorkspaceID, *project)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(people))
	for _, person := range people {
		names = append(names, person.Name)
	}
	return &Inherited{ProjectID: *project, ProjectName: *name, People: names}, nil
}

// Grantee is a person a project is shared with.
type Grantee struct {
	ShareID   string `json:"shareId"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	CreatedAt string `json:"createdAt"`
}

// GrantRecipients lists the active people a project itself is shared with, by name (its own grants, which the owner
// can revoke here).
func GrantRecipients(ctx context.Context, q Querier, owner, workspace, project string) ([]Grantee, error) {
	return recipients(ctx, q, owner, workspace, project, `s.project_id=$3`)
}

// EffectiveRecipients lists everyone who can read a note in the project: grants on the project and on every project
// above it, since sharing a parent includes its sub-projects (nested projects, rule 1). One row per person.
func EffectiveRecipients(ctx context.Context, q Querier, owner, workspace, project string) ([]Grantee, error) {
	return recipients(ctx, q, owner, workspace, project, `s.project_id IN (SELECT public.mindmax_project_lineage($3::uuid))`)
}

func recipients(ctx context.Context, q Querier, owner, workspace, project, which string) ([]Grantee, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (lower(r.name), r.id) g.id::text, r.id, r.name, r.email, to_char(g.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM (SELECT s.id, s.recipient_id, s.created_at`+liveProjectGrant+` AND s.owner_id=$1 AND s.workspace_id=$2 AND `+which+`) g
		JOIN public.mindmax_users r ON r.id=g.recipient_id AND r.disabled_at IS NULL ORDER BY lower(r.name), r.id, g.created_at`, owner, workspace, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grantee{}
	for rows.Next() {
		var g Grantee
		if err := rows.Scan(&g.ShareID, &g.ID, &g.Name, &g.Email, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
