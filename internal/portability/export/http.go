package export

import (
	"net/http"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/identity"
)

// Handler serves GET /api/v1/exports/markdown (portable Markdown and files) and GET /api/v1/exports/native
// (every note with its history, meetings and files, as JSON): zips of the signed-in account's data. Wrap it with the
// file-session middleware (a plain download link carries the cookie but cannot set headers).
type Handler struct{ Exporter *Exporter }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "Sign in to continue.", http.StatusUnauthorized)
		return
	}
	kind := strings.TrimPrefix(r.URL.Path, "/api/v1/exports/")
	if kind != "markdown" && kind != "native" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="mindmax-`+map[string]string{"markdown": "export", "native": "archive"}[kind]+`-`+time.Now().UTC().Format("2006-01-02")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Errors after the first byte cannot change the status; the manifest lists what was left out.
	if kind == "native" {
		_, _ = h.Exporter.WriteNative(r.Context(), p.UserID, p.WorkspaceID, w)
		return
	}
	_, _ = h.Exporter.Write(r.Context(), p.UserID, p.WorkspaceID, w)
}
