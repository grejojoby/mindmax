package agents

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
)

// Routes serves /api/v1/agents behind session (which checks the session, origin and JSON requests).
func (h *Handler) Routes(session func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, f func(http.ResponseWriter, *http.Request, identity.Principal)) {
		mux.Handle(pattern, session(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			p, ok := identity.PrincipalFromContext(r.Context())
			if !ok {
				fail(w, 401, "unauthorized", "Sign in to continue.")
				return
			}
			f(w, r, p)
		})))
	}
	route("POST /api/v1/agents/runs", h.startRun)
	route("GET /api/v1/agents/runs/{id}", h.getRun)
	route("POST /api/v1/agents/runs/{id}/cancel", h.cancelRun)
	route("GET /api/v1/agents/proposals", h.listProposals)
	route("GET /api/v1/agents/proposals/{id}", h.getProposal)
	route("POST /api/v1/agents/proposals/{id}/apply", h.applyProposal)
	route("POST /api/v1/agents/proposals/{id}/discard", h.discardProposal)
	route("POST /api/v1/agents/proposals/{id}/undo", h.undoProposal)
	mux.HandleFunc("/api/v1/agents/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "not_found", "Not found.") })
	return mux
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]string{"code": code, "error": message})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		fail(w, 400, "invalid", "Invalid request.")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(r.PathValue("id"))
	if !validID(id) {
		fail(w, 404, "not_found", "Not found.")
		return "", false
	}
	return id, true
}

func (h *Handler) startRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Request       string  `json:"request"`
		ContextNoteID *string `json:"contextNoteId"`
	}
	if !decode(w, r, &in) {
		return
	}
	request := strings.TrimSpace(in.Request)
	if request == "" || utf8.RuneCountInString(request) > maxRequestChars || strings.ContainsRune(request, 0) {
		fail(w, 400, "invalid", "Describe what the agent should do, in up to 2,000 characters.")
		return
	}
	if in.ContextNoteID != nil {
		id := strings.ToLower(*in.ContextNoteID)
		if !validID(id) {
			fail(w, 400, "invalid", "Invalid note.")
			return
		}
		in.ContextNoteID = &id
	}
	run, err := h.Start(r.Context(), p, request, in.ContextNoteID)
	switch code := meetings.ErrorCode(err); {
	case err == nil:
		reply(w, 202, map[string]any{"run": run})
	case errors.Is(err, ErrBusy):
		fail(w, 409, "busy", "An agent is already working for you. Wait for it or cancel it.")
	case code == "consent_required" || code == "not_configured":
		fail(w, 409, code, err.Error())
	default:
		fail(w, 503, "unavailable", "Agents are unavailable. Try again shortly.")
	}
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	run, err := h.loadRun(r.Context(), p, id)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 404, "not_found", "Not found.")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "Agents are unavailable. Try again shortly.")
		return
	}
	reply(w, 200, map[string]any{"run": run})
}

func (h *Handler) cancelRun(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Cancel(r.Context(), p, id); err != nil {
		fail(w, 503, "unavailable", "Agents are unavailable. Try again shortly.")
		return
	}
	h.getRun(w, r, p)
}

func (h *Handler) listProposals(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := h.List(r.Context(), p, 20)
	if err != nil {
		fail(w, 503, "unavailable", "Agents are unavailable. Try again shortly.")
		return
	}
	reply(w, 200, map[string]any{"proposals": list})
}

func (h *Handler) proposalResult(w http.ResponseWriter, pr Proposal, err error) {
	var stale *StaleError
	switch {
	case err == nil:
		reply(w, 200, map[string]any{"proposal": pr})
	case errors.Is(err, ErrNotFound):
		fail(w, 404, "not_found", "Not found.")
	case errors.As(err, &stale):
		reply(w, 409, map[string]any{"code": "stale", "error": "Some notes changed after this proposal was made, so nothing was changed. Reject those changes or ask the agent again.", "stale": stale.OperationIDs, "titles": stale.Titles, "proposal": pr})
	case errors.Is(err, ErrExpired):
		fail(w, 409, "expired", "This proposal has expired. Ask the agent again.")
	case errors.Is(err, ErrNotPending):
		fail(w, 409, "not_pending", "This proposal is no longer waiting for review.")
	case errors.Is(err, ErrDecisions):
		fail(w, 400, "invalid", "Accept or reject every change.")
	case errors.Is(err, ErrCannotUndo):
		fail(w, 409, "cannot_undo", "This proposal can no longer be undone.")
	default:
		fail(w, 503, "unavailable", "Agents are unavailable. Try again shortly.")
	}
}

func (h *Handler) getProposal(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if id, ok := pathID(w, r); ok {
		pr, err := h.Get(r.Context(), p, id)
		h.proposalResult(w, pr, err)
	}
}

func (h *Handler) applyProposal(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Decisions map[string]bool `json:"decisions"`
	}
	if !decode(w, r, &in) {
		return
	}
	pr, err := h.Apply(r.Context(), p, id, in.Decisions)
	h.proposalResult(w, pr, err)
}

func (h *Handler) discardProposal(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if id, ok := pathID(w, r); ok {
		pr, err := h.Discard(r.Context(), p, id)
		h.proposalResult(w, pr, err)
	}
}

func (h *Handler) undoProposal(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if id, ok := pathID(w, r); ok {
		pr, err := h.Undo(r.Context(), p, id)
		h.proposalResult(w, pr, err)
	}
}
