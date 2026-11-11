package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxRequestBytes = 256 << 10

var idPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func validID(id string) bool { return idPattern.MatchString(id) }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func jsonError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func localRequest(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || u.Host != r.Host || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return false
		}
	}
	return true
}

func newHandler(s *store, webDir, designDir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "mode": "local-editor-prototype"})
	})
	mux.HandleFunc("GET /api/notes", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"notes": s.list()}) })
	mux.HandleFunc("GET /api/notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !validID(r.PathValue("id")) {
			jsonError(w, 400, "invalid_note_id")
			return
		}
		n, ok := s.get(r.PathValue("id"))
		if !ok {
			jsonError(w, 404, "not_found")
			return
		}
		writeJSON(w, 200, n)
	})
	mux.HandleFunc("PUT /api/notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !validID(id) {
			jsonError(w, 400, "invalid_note_id")
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			jsonError(w, 415, "json_required")
			return
		}
		data, err := readLimited(r.Body, maxRequestBytes)
		if err != nil {
			jsonError(w, 413, "request_too_large")
			return
		}
		var req saveRequest
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&req); err != nil {
			jsonError(w, 400, "invalid_request")
			return
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF || req.ExpectedRevision == nil || *req.ExpectedRevision < 0 || !validID(req.MutationID) || utf8.RuneCountInString(req.Title) > 300 || !validDocument(req.Content) {
			jsonError(w, 400, "invalid_request")
			return
		}
		n, saveErr := s.save(id, req)
		if saveErr != nil {
			if saveErr.code == "revision_conflict" {
				writeJSON(w, 409, map[string]any{"error": saveErr.code, "current": saveErr.current})
			} else {
				jsonError(w, saveErr.status, saveErr.code)
			}
			return
		}
		writeJSON(w, 200, n)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { jsonError(w, 404, "not_found") })
	mux.Handle("/design/", http.StripPrefix("/design/", http.FileServer(http.Dir(designDir))))
	static := http.FileServer(http.Dir(webDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			jsonError(w, 405, "method_not_allowed")
			return
		}
		if r.URL.Path == "/" {
			if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
				jsonError(w, 503, "build_editor_first")
				return
			}
		}
		static.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/design/") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self'; connect-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		} else {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		}
		if !localRequest(r) {
			jsonError(w, 403, "local_origin_required")
			return
		}
		mux.ServeHTTP(w, r)
	})
}
