package identity

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicURLAndRequestGuards(t *testing.T) {
	for _, invalid := range []string{"http://example.com", "https://example.com/path", "https://u:p@example.com", "https://example.com?x=1", "https://:443"} {
		if _, err := New(nil, invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	h, err := New(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, origin, content string
		want                  int
	}{
		{"attacker.test", "http://127.0.0.1:9766", "application/json", 403},
		{"127.0.0.1:9766", "https://attacker.test", "application/json", 403},
		{"127.0.0.1:9766", "", "application/json", 403},
		{"127.0.0.1:9766", "http://127.0.0.1:9766", "text/plain", 415},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/v1/logout", strings.NewReader(`{}`))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.content)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v: got %d", tc, w.Code)
		}
	}
}

func TestPasswords(t *testing.T) {
	for _, p := range []string{"short", strings.Repeat("a", 129), string([]byte{0xff})} {
		if validPassword(p) {
			t.Errorf("accepted invalid password")
		}
	}
	p := "a sufficiently long password"
	salt, hash, err := hashPassword(p)
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(p, salt, hash) || checkPassword("wrong password", salt, hash) {
		t.Fatal("password check failed")
	}
	if !validPassword(strings.Repeat("世", 15)) {
		t.Fatal("unicode password rejected")
	}
}

func TestCookiesFollowPublicOrigin(t *testing.T) {
	for _, origin := range []string{"http://127.0.0.1:9766", "https://mindmax.example"} {
		h, err := New(nil, origin)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.setCookie(w, "synthetic", 604800)
		c := w.Result().Cookies()[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 604800 || c.Secure != strings.HasPrefix(origin, "https:") {
			t.Fatalf("unsafe cookie for %s: %+v", origin, c)
		}
		w = httptest.NewRecorder()
		h.setCookie(w, "", -1)
		c = w.Result().Cookies()[0]
		if c.MaxAge != -1 || c.Value != "" {
			t.Fatal("cookie not cleared")
		}
	}
}

func TestStrictJSONDecoder(t *testing.T) {
	for _, body := range []string{`{"unknown":true}`, `{} {}`, `{`, strings.Repeat(" ", 8193) + `{}`} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		var input credentials
		if decode(w, r, &input) || w.Code != 422 {
			t.Errorf("accepted malformed or oversized input")
		}
	}
}

func TestExplicitOriginDoesNotAllowDefaultAlias(t *testing.T) {
	h, err := New(nil, "http://127.0.0.1:9766")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "http://localhost:9766/api/v1/session", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestMethodAndFetchSiteGuards(t *testing.T) {
	h, _ := New(nil, "")
	for _, tc := range []struct {
		method, path, site string
		want               int
	}{
		{"POST", "/api/v1/session", "", 405},
		{"GET", "/api/v1/setup", "", 405},
		{"POST", "/api/v1/login", "cross-site", 403},
		{"POST", "/api/v1/logout", "same-site", 403},
		{"POST", "/api/v1/login", "same-origin", 503},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:9766"+tc.path, strings.NewReader(`{}`))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v got %d", tc, w.Code)
		}
	}
}

func TestHTTPSIncludesHSTS(t *testing.T) {
	h, _ := New(nil, "https://mindmax.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "https://mindmax.example/api/v1/session", nil))
	if w.Header().Get("Strict-Transport-Security") != "max-age=31536000" {
		t.Fatal("missing HSTS")
	}
}
