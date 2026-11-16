package identity

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireSessionBrowserGuards(t *testing.T) {
	h, err := New(nil, "https://notes.example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unauthenticated request reached resource") })
	for _, tc := range []struct {
		name, method, host, origin, site, content string
		status                                    int
	}{
		{"host", "GET", "wrong.example.invalid", "", "", "", 403},
		{"origin", "PUT", "notes.example.invalid", "https://elsewhere.invalid", "", "application/json", 403},
		{"fetch site", "PUT", "notes.example.invalid", "https://notes.example.invalid", "cross-site", "application/json", 403},
		{"content type", "PUT", "notes.example.invalid", "https://notes.example.invalid", "same-origin", "text/plain", 415},
		{"unavailable", "GET", "notes.example.invalid", "", "", "", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "https://"+tc.host+"/api/v1/notes", nil)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			r.Header.Set("Content-Type", tc.content)
			w := httptest.NewRecorder()
			h.RequireSession(next).ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d want %d", w.Code, tc.status)
			}
			if w.Header().Get("Strict-Transport-Security") == "" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing security headers")
			}
		})
	}
}
