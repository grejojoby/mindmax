package app

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

//go:embed testdata/assets
var embeddedAssets embed.FS

func testAssets() fstest.MapFS {
	return fstest.MapFS{
		"sw.js":              {Data: []byte("worker")},
		"index.html":         {Data: []byte("<!doctype html><title>Mindmax</title>")},
		"assets/app.js":      {Data: []byte("console.log('built asset')")},
		"assets/app.css":     {Data: []byte("body { color: black; }")},
		"assets/icon.svg":    {Data: []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>")},
		"assets/app.js.map":  {Data: []byte("private source map")},
		"assets/source.ts":   {Data: []byte("private source")},
		"assets/source.go":   {Data: []byte("private source")},
		"assets/.secret.js":  {Data: []byte("private dotfile")},
		".hidden/app.js":     {Data: []byte("private directory")},
		"assets/nested.html": {Data: []byte("<title>Nested</title>")},
		"api/existing.js":    {Data: []byte("reserved API path")},
		"directory.html":     {Mode: fs.ModeDir},
	}
}

func newTestHandler(t *testing.T, ready func(context.Context) error) http.Handler {
	t.Helper()
	h, err := NewHandler(testAssets(), ready)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func request(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestNewHandlerRequiresReadableShellAtRoot(t *testing.T) {
	for name, assets := range map[string]fs.FS{
		"nil":        nil,
		"missing":    fstest.MapFS{},
		"empty":      fstest.MapFS{"index.html": {}},
		"wrong root": fstest.MapFS{"dist/index.html": {Data: []byte("shell")}},
		"directory":  fstest.MapFS{"index.html": {Mode: fs.ModeDir}},
		"unreadable": failingFS{},
	} {
		t.Run(name, func(t *testing.T) {
			if h, err := NewHandler(assets, nil); err == nil || h != nil {
				t.Fatalf("NewHandler = (%v, %v), want nil handler and error", h, err)
			}
		})
	}
}

type failingFS struct{}

func (failingFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

type failingAssetFS struct{ base fs.FS }

func (f failingAssetFS) Open(name string) (fs.File, error) {
	if name == "assets/app.js" {
		return nil, errors.New("private filesystem path and error")
	}
	return f.base.Open(name)
}

func TestAssetReadErrorsAreRedacted(t *testing.T) {
	h, err := NewHandler(failingAssetFS{base: testAssets()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, request(h, http.MethodGet, "/assets/app.js"), http.StatusNotFound, `{"error":"not found"}`)
}

func TestEmbeddedAssetRootContract(t *testing.T) {
	assets, err := fs.Sub(embeddedAssets, "testdata/assets")
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(assets, nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := request(h, http.MethodGet, "/"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Built shell") {
		t.Fatalf("embedded shell = %d %q", w.Code, w.Body.String())
	}
	if _, err := NewHandler(embeddedAssets, nil); err == nil {
		t.Fatal("accepted unrooted embed filesystem")
	}
}

func TestHealthIsIndependentOfReadiness(t *testing.T) {
	h := newTestHandler(t, func(context.Context) error { t.Fatal("liveness called readiness"); return nil })
	w := request(h, http.MethodGet, "/healthz")
	assertJSON(t, w, http.StatusOK, `{"status":"ok"}`)
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestReadiness(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ready func(context.Context) error
		code  int
		body  string
	}{
		{"ready", func(context.Context) error { return nil }, http.StatusOK, `{"status":"ready"}`},
		{"missing dependency", nil, http.StatusServiceUnavailable, `{"status":"unavailable"}`},
		{"redacted failure", func(context.Context) error { return errors.New("postgres://user:secret@private/db") }, http.StatusServiceUnavailable, `{"status":"unavailable"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(newTestHandler(t, tc.ready), http.MethodGet, "/readyz")
			assertJSON(t, w, tc.code, tc.body)
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}
}

func TestReadinessHasBoundedContext(t *testing.T) {
	var child context.Context
	h := newTestHandler(t, func(ctx context.Context) error {
		child = ctx
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second || time.Until(deadline) < 500*time.Millisecond {
			t.Fatalf("readiness deadline = %v, present = %v", deadline, ok)
		}
		return nil
	})
	assertJSON(t, request(h, http.MethodGet, "/readyz"), http.StatusOK, `{"status":"ready"}`)
	if !errors.Is(child.Err(), context.Canceled) {
		t.Fatalf("child context not canceled: %v", child.Err())
	}
}

func TestReadinessHonorsRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := newTestHandler(t, func(ctx context.Context) error {
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("context error = %v", ctx.Err())
		}
		return nil // A late nil result must not make a canceled check ready.
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx))
	assertJSON(t, w, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
}

func TestReadinessDeadlineExpires(t *testing.T) {
	h := newTestHandler(t, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	start := time.Now()
	assertJSON(t, request(h, http.MethodGet, "/readyz"), http.StatusServiceUnavailable, `{"status":"unavailable"}`)
	if elapsed := time.Since(start); elapsed < 900*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("readiness took %s, want approximately one second", elapsed)
	}
}

func TestShellAndExactAssets(t *testing.T) {
	h := newTestHandler(t, nil)
	for _, tc := range []struct{ path, contentType, body string }{
		{"/", "text/html; charset=utf-8", "<!doctype html><title>Mindmax</title>"},
		{"/index.html", "text/html; charset=utf-8", "<!doctype html><title>Mindmax</title>"},
		{"/sw.js", "text/javascript; charset=utf-8", "worker"},
		{"/assets/app.js?v=1", "text/javascript; charset=utf-8", "console.log('built asset')"},
		{"/assets/app.css", "text/css; charset=utf-8", "body { color: black; }"},
		{"/assets/icon.svg", "image/svg+xml", "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := request(h, http.MethodGet, tc.path)
			if w.Code != http.StatusOK || w.Body.String() != tc.body || w.Header().Get("Content-Type") != tc.contentType {
				t.Fatalf("GET %s = %d %q %q", tc.path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
			}
			if (strings.HasPrefix(tc.contentType, "text/html") || tc.path == "/sw.js") && w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("HTML is cacheable")
			}
		})
	}
}

func TestUnknownAndUnsafePathsNeverServeShellOrSource(t *testing.T) {
	h := newTestHandler(t, nil)
	for _, path := range []string{
		"/api", "/api/notes", "/api/existing.js", "/api/", "/unknown", "/notes/123", "/assets", "/assets/", "/healthz/", "/directory.html",
		"/assets/missing.js", "/assets/app.js.map", "/assets/source.ts", "/assets/source.go", "/assets/.secret.js", "/.hidden/app.js",
		"/assets/../index.html", "/assets/%2e%2e/index.html", "/assets/%252e%252e/index.html", "//index.html", "/assets//app.js", "/assets/./app.js", "/assets%5capp.js",
	} {
		t.Run(path, func(t *testing.T) {
			assertJSON(t, request(h, http.MethodGet, path), http.StatusNotFound, `{"error":"not found"}`)
		})
	}
}

func TestHEADMatchesGETWithoutBody(t *testing.T) {
	h := newTestHandler(t, func(context.Context) error { return nil })
	for _, path := range []string{"/", "/index.html", "/assets/app.js", "/healthz", "/readyz", "/api/unknown", "/missing"} {
		t.Run(path, func(t *testing.T) {
			get, head := request(h, http.MethodGet, path), request(h, http.MethodHead, path)
			if head.Code != get.Code || head.Header().Get("Content-Type") != get.Header().Get("Content-Type") || head.Header().Get("Content-Length") != get.Header().Get("Content-Length") || head.Body.Len() != 0 {
				t.Fatalf("HEAD = %d %q %q, GET = %d %q", head.Code, head.Header().Get("Content-Type"), head.Body.String(), get.Code, get.Header().Get("Content-Type"))
			}
		})
	}
}

func TestConcurrentAssetRequests(t *testing.T) {
	h := newTestHandler(t, nil)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			for _, path := range []string{"/assets/app.js", "/assets/missing.js"} {
				w := request(h, http.MethodGet, path)
				if path == "/assets/app.js" && w.Code != http.StatusOK {
					t.Errorf("built asset status = %d", w.Code)
				}
				if path == "/assets/missing.js" && w.Code != http.StatusNotFound {
					t.Errorf("missing asset status = %d", w.Code)
				}
			}
		})
	}
	wg.Wait()
}

func TestMethodsAreReadOnly(t *testing.T) {
	h := newTestHandler(t, func(context.Context) error { t.Fatal("disallowed method called readiness"); return nil })
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodConnect} {
		for _, path := range []string{"/", "/healthz", "/readyz", "/api/notes", "/assets/app.js"} {
			t.Run(method+path, func(t *testing.T) {
				w := request(h, method, path)
				assertJSON(t, w, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
				if got := w.Header().Get("Allow"); got != "GET, HEAD" {
					t.Fatalf("Allow = %q", got)
				}
			})
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newTestHandler(t, nil)
	for _, path := range []string{"/", "/assets/app.js", "/healthz", "/readyz", "/api/notes"} {
		w := request(h, http.MethodGet, path)
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("%s nosniff = %q", path, got)
		}
		if got := w.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("%s referrer policy = %q", path, got)
		}
		csp := w.Header().Get("Content-Security-Policy")
		for _, directive := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "object-src 'none'", "worker-src 'self'"} {
			if !strings.Contains(csp, directive) {
				t.Fatalf("%s CSP missing %s: %q", path, directive, csp)
			}
		}
		if strings.Contains(csp, "unsafe-") || strings.Contains(csp, "*") {
			t.Fatalf("weak CSP: %q", csp)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("unexpected CORS: %q", got)
		}
	}
}

func assertJSON(t *testing.T, w *httptest.ResponseRecorder, code int, body string) {
	t.Helper()
	if w.Code != code || strings.TrimSpace(w.Body.String()) != body || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("response = %d %q %q, want %d %q", w.Code, w.Header().Get("Content-Type"), w.Body.String(), code, body)
	}
}

func TestAccountAPIReceivesPostAndSecurityHeaders(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/setup" {
			t.Errorf("incorrect API routing: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
	})
	h, err := NewHandler(testAssets(), nil, api)
	if err != nil {
		t.Fatal(err)
	}
	w := request(h, "POST", "/api/v1/setup")
	if w.Code != http.StatusCreated || w.Header().Get("Content-Security-Policy") != contentSecurityPolicy || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d headers=%v", w.Code, w.Header())
	}
}
