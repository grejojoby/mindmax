package identity

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"
)

// Principal identifies the authenticated session; clients cannot choose these IDs.
type Principal struct{ UserID, WorkspaceID string }
type principalKey struct{}
type unsavedKey struct{}

func HasUnsavedNote(ctx context.Context, id string) bool {
	list, _ := ctx.Value(unsavedKey{}).(string)
	return strings.Contains(","+list+",", ","+id+",")
}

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
	return h.mutationGuardType(w, r, "application/json")
}
func (h *Handler) mutationGuardType(w http.ResponseWriter, r *http.Request, expected string) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if !h.origins[r.Header.Get("Origin")] || (site != "" && site != "same-origin" && site != "none") {
		fail(w, 403, "Reload Mindmax at its configured address and try again.")
		return false
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != expected {
		fail(w, 415, "Send "+expected+".")
		return false
	}
	return true
}

// RequireSession applies the same browser boundary as identity routes and resolves
// a current session. Resource queries must also authorize membership at execution.
func (h *Handler) RequireSession(next http.Handler) http.Handler {
	return h.requireSession(next, false)
}

// RequireFileSession is restricted to attachment transfer routes. Ordinary JSON
// mutations keep their original media and timeout boundary.
func (h *Handler) RequireFileSession(next http.Handler) http.Handler {
	return h.requireSession(next, true)
}

func (h *Handler) requireSession(next http.Handler, transfer bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.browserGuard(w, r) {
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			media := "application/json"
			if transfer && r.Method == "PUT" {
				media = "application/octet-stream"
			}
			if !h.mutationGuardType(w, r, media) {
				return
			}
		}
		if h.db == nil {
			unavailable(w)
			return
		}
		timeout := 8 * time.Second
		if transfer {
			timeout = 2 * time.Minute
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		authCtx, authCancel := context.WithTimeout(ctx, 8*time.Second)
		state, err := h.state(authCtx, r)
		authCancel()
		if err != nil {
			unavailable(w)
			return
		}
		if state.User == nil || state.Workspace == nil {
			fail(w, 401, "Your session has expired. Sign in again.")
			return
		}
		if state.User.MustChangePassword {
			fail(w, 403, "Choose a new password to continue.")
			return
		}
		principal := Principal{state.User.ID, state.Workspace.ID}
		// Device saves bind their stored scope to the live cookie. Account changes
		// between an online check and a PUT cannot upload a new draft as that user.
		users, workspaces := r.Header.Values("X-Mindmax-User"), r.Header.Values("X-Mindmax-Workspace")
		if len(users) > 0 || len(workspaces) > 0 {
			if len(users) != 1 || len(workspaces) != 1 || users[0] != principal.UserID || workspaces[0] != principal.WorkspaceID {
				fail(w, 401, "Your account changed. Reconnect to the same account before saving device notes.")
				return
			}
		}
		if transfer {
			deadline, _ := ctx.Deadline()
			controller := http.NewResponseController(w)
			// Some test writers and HTTP transports do not expose deadlines; the
			// context still bounds their operations. net/http supports both.
			_ = controller.SetReadDeadline(deadline)
			_ = controller.SetWriteDeadline(deadline)
		}
		if list := r.Header.Get("X-Mindmax-Unsaved-Notes"); len(list) > 0 && len(list) <= 2400 {
			ctx = context.WithValue(ctx, unsavedKey{}, list)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, principalKey{}, principal)))
	})
}
