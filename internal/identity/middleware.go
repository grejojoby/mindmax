package identity

import (
	"context"
	"mime"
	"net/http"
	"time"
)

// Principal identifies the authenticated session; clients cannot choose these IDs.
type Principal struct{ UserID, WorkspaceID string }
type principalKey struct{}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

func (h *Handler) browserGuard(w http.ResponseWriter, r *http.Request) bool {
	if h.secure {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if !h.hosts[r.Host] {
		fail(w, 403, "Use the configured Mindmax address.")
		return false
	}
	return true
}
func (h *Handler) mutationGuard(w http.ResponseWriter, r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if !h.origins[r.Header.Get("Origin")] || (site != "" && site != "same-origin" && site != "none") {
		fail(w, 403, "Reload Mindmax at its configured address and try again.")
		return false
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(w, 415, "Send application/json.")
		return false
	}
	return true
}

// RequireSession applies the same browser boundary as identity routes and resolves
// a current session. Resource queries must also authorize membership at execution.
func (h *Handler) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.browserGuard(w, r) {
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && !h.mutationGuard(w, r) {
			return
		}
		if h.pool == nil {
			unavailable(w)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		state, err := h.state(ctx, r)
		if err != nil {
			unavailable(w)
			return
		}
		if state.User == nil || state.Workspace == nil {
			fail(w, 401, "Your session has expired. Sign in again.")
			return
		}
		principal := Principal{state.User.ID, state.Workspace.ID}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, principalKey{}, principal)))
	})
}
