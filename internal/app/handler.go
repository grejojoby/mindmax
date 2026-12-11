// Package app serves the application shell and its operational health endpoints.
package app

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'; worker-src 'self'"

// NewHandler requires a built index.html at the root of assets. The readiness
// callback must honor context cancellation; each check gets at most one second.
// A nil callback leaves the application unavailable without affecting liveness.
func NewHandler(assets fs.FS, ready func(context.Context) error, api ...http.Handler) (http.Handler, error) {
	if assets == nil {
		return nil, fmt.Errorf("application assets are required")
	}
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read application index.html: %w", err)
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("application index.html is empty")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		policy := contentSecurityPolicy
		if r.URL.Path == "/markdown.html" {
			policy = strings.Replace(policy, "script-src 'self'", "script-src 'self' 'wasm-unsafe-eval'", 1)
		}
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		if len(api) > 0 && api[0] != nil && (r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")) {
			api[0].ServeHTTP(w, r)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeJSON(w, r, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
			return
		}
		switch r.URL.Path {
		case "/healthz":
			writeJSON(w, r, http.StatusOK, `{"status":"ok"}`)
			return
		case "/readyz":
			if ready != nil {
				ctx, cancel := context.WithTimeout(r.Context(), time.Second)
				err := ready(ctx)
				contextErr := ctx.Err()
				cancel()
				if err == nil && contextErr == nil {
					writeJSON(w, r, http.StatusOK, `{"status":"ready"}`)
					return
				}
			}
			writeJSON(w, r, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, r, http.StatusNotFound, `{"error":"not found"}`)
			return
		}

		name := strings.TrimPrefix(r.URL.Path, "/")
		if r.URL.Path == "/" {
			name = "index.html"
		}
		contentType := assetContentType(name)
		if !safeAssetPath(name) || contentType == "" {
			writeJSON(w, r, http.StatusNotFound, `{"error":"not found"}`)
			return
		}
		data := index
		if name != "index.html" {
			asset, readErr := fs.ReadFile(assets, name)
			if readErr != nil {
				writeJSON(w, r, http.StatusNotFound, `{"error":"not found"}`)
				return
			}
			data = asset
		}
		w.Header().Set("Content-Type", contentType)
		if path.Ext(name) == ".html" || name == "sw.js" ||
			name == "assets/markdown-wasm.js" || name == "assets/markdown-codec.wasm" {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	}), nil
}

func writeJSON(w http.ResponseWriter, r *http.Request, code int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)+1))
	w.WriteHeader(code)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body + "\n"))
	}
}

func safeAssetPath(name string) bool {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\%\x00") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

// Only browser asset types are exposed; source files and source maps stay private.
func assetContentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	default:
		return ""
	}
}
