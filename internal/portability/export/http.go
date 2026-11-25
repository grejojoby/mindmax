package export

import (
	"net/http"
	"time"

	"github.com/grejojoby/mindmax/internal/identity"
)

// Handler serves GET /api/v1/exports/markdown: a zip of the signed-in account's notes. Wrap it with the
// file-session middleware (a plain download link carries the cookie but cannot set headers).
type Handler struct{ Exporter *Exporter }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "Sign in to continue.", http.StatusUnauthorized)
		return
	}
	if r.URL.Path != "/api/v1/exports/markdown" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="mindmax-export-`+time.Now().UTC().Format("2006-01-02")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Errors after the first byte cannot change the status; the manifest lists what was left out.
	_, _ = h.Exporter.Write(r.Context(), p.UserID, p.WorkspaceID, w)
}
