package sharing

import (
	"context"
	"errors"
	"net/http"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

// liveProjectGrant selects live project grants (P7.4) from active owners. Callers add their own conditions.
const liveProjectGrant = ` FROM mindmax_project_shares s JOIN mindmax_users u ON u.id=s.owner_id
	JOIN mindmax_projects pr ON pr.id=s.project_id AND pr.owner_id=s.owner_id AND pr.workspace_id=s.workspace_id
	WHERE s.revoked_at IS NULL AND u.disabled_at IS NULL`

// ProjectGrantNoteSQL is an EXISTS condition, for other packages, that a live project grant $share for recipient
// $recipient covers the note aliased n.
var ProjectGrantNoteSQL = `EXISTS(SELECT 1` + liveProjectGrant + ` AND s.id=%s AND s.recipient_id=%s
	AND n.project_id IN (` + projectBranch("s.project_id") + `) AND n.owner_id=s.owner_id AND n.workspace_id=s.workspace_id AND n.deleted_at IS NULL)`

// projectBranch is a SELECT of the ids of the project root (a column or placeholder) and every project under it, to
// depth 16. It replaces the PostgreSQL function mindmax_project_branch.
func projectBranch(root string) string {
	return `WITH RECURSIVE branch(id,depth) AS (SELECT ` + root + `,0
		UNION ALL SELECT p.id,b.depth+1 FROM mindmax_projects p JOIN branch b ON p.parent_id=b.id WHERE b.depth<16) SELECT id FROM branch`
}

// projectLineage is a SELECT of the ids of the project leaf and every project above it, to depth 16. It replaces
// mindmax_project_lineage.
func projectLineage(leaf string) string {
	return `WITH RECURSIVE lineage(id,depth) AS (SELECT ` + leaf + `,0
		UNION ALL SELECT p.parent_id,l.depth+1 FROM mindmax_projects p JOIN lineage l ON p.id=l.id WHERE p.parent_id IS NOT NULL AND l.depth<16) SELECT id FROM lineage`
}

// projectGrant loads a live project grant by id for its recipient as a share.
func (h *Handler) projectGrant(ctx context.Context, id, recipient string) (share, error) {
	s := share{id: id, include: true, recipient: &recipient}
	err := h.Pool.QueryRow(ctx, `SELECT s.owner_id,s.workspace_id,s.project_id,u.name`+liveProjectGrant+` AND s.id=$1 AND s.recipient_id=$2`, id, recipient).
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
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "This project is no longer shared with you.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	var name string
	if err := h.Pool.QueryRow(ctx, `SELECT name FROM mindmax_projects WHERE id=$1`, s.project).Scan(&name); err != nil {
		fail(w, 503, "unavailable", "Sharing is unavailable. Try again.")
		return
	}
	rows, err := h.Pool.Query(ctx, `SELECT id,title FROM mindmax_notes WHERE project_id IN (`+projectBranch("$1")+`) AND owner_id=$2 AND workspace_id=$3 AND parent_id IS NULL AND deleted_at IS NULL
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
	err := h.Pool.QueryRow(ctx, `SELECT n.project_id, pr.name FROM mindmax_notes n LEFT JOIN mindmax_projects pr ON pr.id=n.project_id
		WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3`, noteID, p.UserID, p.WorkspaceID).Scan(&project, &name)
	if errors.Is(err, database.ErrNoRows) || (err == nil && project == nil) {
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
	return recipients(ctx, q, owner, workspace, project, `s.project_id IN (`+projectLineage("$3")+`)`)
}

func recipients(ctx context.Context, q Querier, owner, workspace, project, which string) ([]Grantee, error) {
	rows, err := q.Query(ctx, `SELECT sid, rid, name, email, created FROM (
		SELECT g.id AS sid, r.id AS rid, r.name AS name, r.email AS email, strftime('%Y-%m-%dT%H:%M:%SZ', g.created_at) AS created,
			ROW_NUMBER() OVER (PARTITION BY lower(r.name), r.id ORDER BY g.created_at) AS rn
		FROM (SELECT s.id, s.recipient_id, s.created_at`+liveProjectGrant+` AND s.owner_id=$1 AND s.workspace_id=$2 AND `+which+`) g
		JOIN mindmax_users r ON r.id=g.recipient_id AND r.disabled_at IS NULL) WHERE rn=1 ORDER BY lower(name), rid`, owner, workspace, project)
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
