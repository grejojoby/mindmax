package sharing

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Querier is a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// MoveAccessChange lists who would stop (lost) or start (gained) seeing a note and its sub-notes if it moved under
// newParent (nil: the top level). Only read-only shares that include sub-notes, on the parent or an ancestor, can change;
// shares on the note itself or its sub-notes move with it. People are named; each secret link is "a link". A person
// covered both before and after the move is in neither list. Both lists are sorted, people before links.
func MoveAccessChange(ctx context.Context, q Querier, owner, workspace, id string, newParent *string) (lost, gained []string, err error) {
	type who struct{ key, name string }
	covering := func(start *string) (map[string]string, error) {
		out := map[string]string{}
		if start == nil {
			return out, nil
		}
		rows, err := q.Query(ctx, `WITH RECURSIVE up(id,parent_id,depth) AS (
				SELECT id,parent_id,0 FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
				UNION ALL SELECT n.id,n.parent_id,up.depth+1 FROM public.mindmax_notes n JOIN up ON n.id=up.parent_id WHERE n.owner_id=$2 AND n.workspace_id=$3 AND up.depth<64)
			SELECT coalesce(s.recipient_id,'link:'||s.id::text), coalesce(u.name,'a link') FROM up
			JOIN public.mindmax_shares s ON s.note_id=up.id AND s.owner_id=$2 AND s.workspace_id=$3 AND s.revoked_at IS NULL
			LEFT JOIN public.mindmax_users u ON u.id=s.recipient_id
			WHERE s.include_children AND (s.recipient_id IS NULL OR u.disabled_at IS NULL)`, *start, owner, workspace)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var w who
			if err := rows.Scan(&w.key, &w.name); err != nil {
				return nil, err
			}
			out[w.key] = w.name
		}
		return out, rows.Err()
	}
	var oldParent *string
	if err = q.QueryRow(ctx, `SELECT parent_id::text FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, id, owner, workspace).Scan(&oldParent); err != nil {
		return nil, nil, err
	}
	before, err := covering(oldParent)
	if err != nil {
		return nil, nil, err
	}
	after, err := covering(newParent)
	if err != nil {
		return nil, nil, err
	}
	diff := func(a, b map[string]string) []string {
		var keys []string
		for k := range a {
			if _, ok := b[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			li, lj := len(keys[i]) > 5 && keys[i][:5] == "link:", len(keys[j]) > 5 && keys[j][:5] == "link:"
			if li != lj {
				return !li
			}
			if a[keys[i]] != a[keys[j]] {
				return a[keys[i]] < a[keys[j]]
			}
			return keys[i] < keys[j]
		})
		names := make([]string, 0, len(keys))
		for _, k := range keys {
			names = append(names, a[k])
		}
		return names
	}
	return diff(before, after), diff(after, before), nil
}
