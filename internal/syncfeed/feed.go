// Package syncfeed exposes scoped, commit-ordered note change notifications.
package syncfeed

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

type change struct {
	Cursor   string `json:"cursor"`
	NoteID   string `json:"noteId"`
	Kind     string `json:"kind"`
	Revision int64  `json:"revision"`
	// Purged marks a trash event for a note deleted forever (R1.1). Older clients ignore it and drop a clean copy
	// because the event's revision is newer than the trash they hold.
	Purged bool `json:"purged,omitempty"`
}

func tag(user, workspace string) string {
	b, _ := json.Marshal([]string{user, workspace})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}
func cursor(t string, n int64) string { return t + "." + strconv.FormatInt(n, 10) }
func parseCursor(t, value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	parts := strings.Split(value, ".")
	if len(parts) != 2 || parts[0] != t || len(parts[1]) == 0 || len(parts[1]) > 19 || (len(parts[1]) > 1 && parts[1][0] == '0') {
		return 0, fmt.Errorf("invalid cursor")
	}
	n, e := strconv.ParseInt(parts[1], 10, 64)
	if e != nil || n < 0 || strconv.FormatInt(n, 10) != parts[1] {
		return 0, fmt.Errorf("invalid cursor")
	}
	return n, nil
}
func fail(w http.ResponseWriter, code int, message string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
// resync answers 410 with a cursor the client may adopt after it has refreshed its
// cached notes. High is read before the client refreshes, so a change made during
// the refresh still appears in the feed after resumeCursor.
func resync(w http.ResponseWriter, scope string, high int64, reason string) {
	w.WriteHeader(http.StatusGone)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": "Your sync position is no longer valid. Refreshing from the server.", "code": "resync-required",
		"reason": reason, "resumeCursor": cursor(scope, high),
	})
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "Method not allowed.")
		return
	}
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401, "Sign in to continue.")
		return
	}
	q := r.URL.Query()
	if len(q["after"]) > 1 || len(q["limit"]) > 1 {
		fail(w, 400, "Invalid change cursor or limit.")
		return
	}
	for key := range q {
		if key != "after" && key != "limit" {
			fail(w, 400, "Invalid change query.")
			return
		}
	}
	scope := tag(p.UserID, p.WorkspaceID)
	after, err := parseCursor(scope, q.Get("after"))
	if err != nil {
		fail(w, 400, "Invalid change cursor.")
		return
	}
	limit := 100
	if s := q.Get("limit"); s != "" {
		limit, err = strconv.Atoi(s)
		if err != nil || limit < 1 || limit > 100 || strconv.Itoa(limit) != s {
			fail(w, 400, "Invalid change limit.")
			return
		}
	}
	if h.pool == nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	var high, floor int64
	var member bool
	err = h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2),COALESCE(c.current_cursor,0),COALESCE(c.floor_cursor,0)
		FROM (SELECT 1) one LEFT JOIN public.mindmax_sync_counters c ON c.owner_id=$1 AND c.workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member, &high, &floor)
	if err != nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	if !member {
		fail(w, 401, "Sign in to continue.")
		return
	}
	if after > high {
		// The server is behind this device (for example restored from an older
		// backup). Tell the client to resynchronize instead of failing forever.
		resync(w, scope, high, "ahead")
		return
	}
	if q.Get("after") != "" && after < floor {
		// A purge marker this device has not seen has expired (decision 0004). Resynchronizing
		// reconciles every cached note against its current state, which reports purged notes.
		resync(w, scope, high, "expired")
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT cursor,note_id::text,kind,revision,purged FROM public.mindmax_sync_changes WHERE owner_id=$1 AND workspace_id=$2 AND cursor>$3 AND EXISTS(SELECT 1 FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2) ORDER BY cursor LIMIT $4`, p.UserID, p.WorkspaceID, after, limit+1)
	if err != nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	defer rows.Close()
	changes := make([]change, 0, limit)
	more := false
	last := after
	for rows.Next() {
		var n int64
		var item change
		if err = rows.Scan(&n, &item.NoteID, &item.Kind, &item.Revision, &item.Purged); err != nil {
			break
		}
		if len(changes) == limit {
			more = true
			break
		}
		item.Cursor = cursor(scope, n)
		last = n
		changes = append(changes, item)
	}
	if err != nil || rows.Err() != nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Changes    []change `json:"changes"`
		NextCursor string   `json:"nextCursor"`
		HasMore    bool     `json:"hasMore"`
	}{changes, cursor(scope, last), more})
}
