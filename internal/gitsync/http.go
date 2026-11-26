package gitsync

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/grejojoby/mindmax/internal/identity"
)

// ServeHTTP serves /api/v1/gitsync (GET, PUT, DELETE), /api/v1/gitsync/test and /api/v1/gitsync/run (POST).
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401, "unauthorized", "Sign in to continue.")
		return
	}
	switch {
	case r.URL.Path == "/api/v1/gitsync" && r.Method == http.MethodGet:
		c, err := s.Get(r.Context(), p)
		if errors.Is(err, ErrNotConnected) {
			reply(w, 200, map[string]any{"connected": false, "canStoreToken": s.Sealer != nil})
			return
		}
		if err != nil {
			fail(w, 503, "unavailable", "Git sync is unavailable. Try again.")
			return
		}
		reply(w, 200, map[string]any{"connected": true, "canStoreToken": s.Sealer != nil, "config": c})
	case r.URL.Path == "/api/v1/gitsync" && r.Method == http.MethodPut:
		var in Settings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
			fail(w, 400, "invalid", "Send the repository settings.")
			return
		}
		c, err := s.Save(r.Context(), p, in)
		var ie *InputError
		switch {
		case errors.As(err, &ie):
			fail(w, 422, "invalid", ie.Message)
		case errors.Is(err, ErrNoKey):
			fail(w, 409, "no_key", "This server has no secret key, so it cannot store a token. Ask the administrator to set MINDMAX_SECRET_KEY.")
		case err != nil:
			fail(w, 503, "unavailable", "Git sync is unavailable. Try again.")
		default:
			reply(w, 200, map[string]any{"connected": true, "canStoreToken": s.Sealer != nil, "config": c})
		}
	case r.URL.Path == "/api/v1/gitsync" && r.Method == http.MethodDelete:
		if err := s.Disconnect(r.Context(), p); err != nil {
			fail(w, 503, "unavailable", "Could not disconnect. Try again.")
			return
		}
		reply(w, 200, map[string]any{"connected": false, "canStoreToken": s.Sealer != nil})
	case r.URL.Path == "/api/v1/gitsync/test" && r.Method == http.MethodPost:
		if err := s.Test(r.Context(), p); err != nil {
			failRun(w, err)
			return
		}
		reply(w, 200, map[string]any{"ok": true})
	case r.URL.Path == "/api/v1/gitsync/run" && r.Method == http.MethodPost:
		rep, err := s.Sync(r.Context(), p)
		if err != nil {
			failRun(w, err)
			return
		}
		reply(w, 200, map[string]any{"report": rep})
	case r.URL.Path == "/api/v1/gitsync" || r.URL.Path == "/api/v1/gitsync/test" || r.URL.Path == "/api/v1/gitsync/run":
		fail(w, 405, "method", "Method not allowed.")
	default:
		fail(w, 404, "not_found", "Not found.")
	}
}

// failRun reports a failed test or sync. Git's own output is already redacted.
func failRun(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotConnected):
		fail(w, 404, "not_connected", "Connect a repository first.")
	case errors.Is(err, ErrBusy):
		fail(w, 409, "busy", "A sync is already running.")
	case errors.Is(err, ErrDiverged):
		fail(w, 409, "diverged", "The branch changed outside Mindmax, so nothing was pushed. Point Mindmax at a new branch, or restore the branch.")
	case errors.Is(err, ErrNoKey):
		fail(w, 409, "no_key", "This server has no secret key, so the stored token cannot be read.")
	default:
		fail(w, 502, "git_failed", "The repository refused or could not be reached: "+err.Error())
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}
