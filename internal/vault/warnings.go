package vault

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func LinkWarnings(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rows, err := db.Query(r.Context(), `SELECT n.id,n.title,w.reason
			FROM mindmax_vault_link_warnings w JOIN mindmax_notes n ON n.id=w.note_id WHERE n.owner_id=? AND n.workspace_id=?
			AND n.deleted_at IS NULL ORDER BY n.title,n.id LIMIT 100`, p.UserID, p.WorkspaceID)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		type warning struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Reason string `json:"reason"`
		}
		list, err := database.Collect(rows, func(row *sql.Rows) (warning, error) {
			var item warning
			err := row.Scan(&item.ID, &item.Title, &item.Reason)
			return item, err
		})
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if list == nil {
			list = []warning{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"warnings": list})
	}
}
