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

func TestAttachmentMediaBoundaryDoesNotWeakenNotes(t *testing.T) {
	h, err := New(nil, "https://notes.example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unauthenticated transfer reached resource") })
	for _, tc := range []struct {
		name, media, origin, site string
		transfer                  bool
		status                    int
	}{
		{"notes remain JSON only", "application/octet-stream", "https://notes.example.invalid", "same-origin", false, 415},
		{"file bytes pass media guard", "application/octet-stream", "https://notes.example.invalid", "same-origin", true, 503},
		{"file JSON rejected", "application/json", "https://notes.example.invalid", "same-origin", true, 415},
		{"file origin rejected", "application/octet-stream", "https://other.invalid", "same-origin", true, 403},
		{"file cross-site rejected", "application/octet-stream", "https://notes.example.invalid", "cross-site", true, 403},
		{"file missing origin rejected", "application/octet-stream", "", "", true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("PUT", "https://notes.example.invalid/api/v1/attachments/test", nil)
			r.Header.Set("Content-Type", tc.media)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			handler := h.RequireSession(next)
			if tc.transfer {
				handler = h.RequireFileSession(next)
			}
			handler.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d want %d", w.Code, tc.status)
			}
		})
	}
}
