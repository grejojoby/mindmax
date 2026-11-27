package navigation

import (
	"errors"
	"net/http"
	"strings"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/sharing"
	"github.com/jackc/pgx/v5"
)

// ProjectRef names a project in a move preview.
type ProjectRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MovePreview is what moving a note under a new parent would change (P7.2): its project (with its sub-notes) and
// who gains or loses read-only access through shares that include sub-notes. Nothing changes until the move.
type MovePreview struct {
	ProjectFrom *ProjectRef `json:"projectFrom"`
	ProjectTo   *ProjectRef `json:"projectTo"`
	Lost        []string    `json:"lost"`
	Gained      []string    `json:"gained"`
}

// parsePreviewQuery reads ?parentId=root|UUID, the only key allowed.
func parsePreviewQuery(r *http.Request) (parent *string, ok bool) {
	q := r.URL.Query()
	values, present := q["parentId"]
	if len(q) != 1 || !present || len(values) != 1 {
		return nil, false
	}
	if values[0] == "root" {
		return nil, true
	}
	if !validID(values[0]) {
		return nil, false
	}
	id := strings.ToLower(values[0])
	return &id, true
}

func (h *Handler) movePreview(w http.ResponseWriter, r *http.Request, p identity.Principal, id string, parent *string) {
	ctx := r.Context()
	tx, err := h.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback(ctx)
	ref := func(projectID *string) (*ProjectRef, error) {
		if projectID == nil {
			return nil, nil
		}
		out := ProjectRef{ID: *projectID}
		err := tx.QueryRow(ctx, `SELECT name FROM public.mindmax_projects WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, *projectID, p.UserID, p.WorkspaceID).Scan(&out.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return &out, err
	}
	var from *string
	err = tx.QueryRow(ctx, `SELECT project_id::text FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, id, p.UserID, p.WorkspaceID).Scan(&from)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Note not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	to := from // moved to the top level, a note keeps its project
	if parent != nil {
		var inside bool
		err = tx.QueryRow(ctx, `WITH RECURSIVE up(id,parent_id,depth) AS (
				SELECT id,parent_id,0 FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
				UNION ALL SELECT n.id,n.parent_id,up.depth+1 FROM public.mindmax_notes n JOIN up ON n.id=up.parent_id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND up.depth<64)
			SELECT (SELECT project_id::text FROM public.mindmax_notes WHERE id=$1), EXISTS(SELECT 1 FROM up WHERE id=$4)
			FROM up WHERE depth=0`, *parent, p.UserID, p.WorkspaceID, id).Scan(&to, &inside)
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, 404, "Destination not found.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		if inside {
			fail(w, 422, "A note cannot move inside itself or one of its sub-notes.")
			return
		}
	}
	out := MovePreview{Lost: []string{}, Gained: []string{}}
	if out.ProjectFrom, err = ref(from); err != nil {
		unavailable(w)
		return
	}
	if out.ProjectTo, err = ref(to); err != nil {
		unavailable(w)
		return
	}
	lost, gained, err := sharing.MoveAccessChange(ctx, tx, p.UserID, p.WorkspaceID, id, parent)
	if err != nil {
		unavailable(w)
		return
	}
	out.Lost, out.Gained = append(out.Lost, lost...), append(out.Gained, gained...)
	reply(w, 200, out)
}
