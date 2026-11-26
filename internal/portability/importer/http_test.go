package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/identity"
)

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportAPIIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, tok := range tokens {
		sum := sha256.Sum256([]byte(tok))
		u, ws := []string{"user0", "user1"}[i], []string{"workspace0", "workspace1"}[i]
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	h, err := NewHandler(&Importer{Pool: pool, Attachments: attachments.New(pool, files)}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); h.Run(workerCtx) }()
	defer func() { stop(); <-done }()
	routes := h.Routes(auth.RequireSession, auth.RequireFileSession)

	do := func(method, path, media string, body []byte, account int, extra ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, bytes.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		if media != "" {
			r.Header.Set("Content-Type", media)
		}
		for i := 0; i+1 < len(extra); i += 2 {
			r.Header.Set(extra[i], extra[i+1])
		}
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	want := func(w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code {
			t.Fatalf("status %d want %d: %s", w.Code, code, w.Body.String())
		}
	}
	const id = "33333333-3333-4333-8333-333333333333"
	put := func(id string, data []byte, account int) *httptest.ResponseRecorder {
		return do("PUT", "/api/v1/imports/"+id, "application/octet-stream", data, account, "X-Filename", "vault.zip")
	}
	good := zipBytes(t, map[string]string{"v/A.md": "# A\n\nSee [[B]].\n", "v/F/B.md": "b\n"})

	want(put(id, good, -1), 401)
	want(do("GET", "/api/v1/imports", "", nil, -1), 401)
	w := put(id, zipBytes(t, map[string]string{"../evil.md": "x"}), 0)
	want(w, 422)
	if !strings.Contains(w.Body.String(), "This zip cannot be imported: a path escapes or repeats separators (../evil.md)") {
		t.Fatalf("the refusal must read as one plain sentence: %s", w.Body.String())
	}
	want(put(id, zipBytes(t, map[string]string{"only.png": "x"}), 0), 422)
	want(put(id, []byte("not a zip"), 0), 422)
	want(put("not-a-uuid", good, 0), 400)

	w = put(id, good, 0)
	want(w, 202)
	var s Status
	deadline := time.Now().Add(20 * time.Second)
	for {
		w = do("GET", "/api/v1/imports/"+id, "", nil, 0)
		want(w, 200)
		s = Status{}
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		if s.State != "running" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s.State != "done" || s.Total != 3 || s.Created != 3 || s.Converted != 3 || len(s.Report) == 0 {
		t.Fatalf("status %+v report=%s", s, s.Report)
	}
	if _, err := os.Stat(h.zipPath(id)); !os.IsNotExist(err) {
		t.Fatalf("the kept zip must be removed once the import is done: %v", err)
	}

	// A retried upload returns the existing import instead of running a second one.
	want(put(id, good, 0), 200)
	var notesCount int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes`).Scan(&notesCount)
	if notesCount != 4 {
		t.Fatalf("a retry must not duplicate notes: %d", notesCount)
	}
	// Scope: another account sees nothing and can change nothing.
	want(do("GET", "/api/v1/imports/"+id, "", nil, 1), 404)
	want(put(id, good, 1), 404)
	want(do("POST", "/api/v1/imports/"+id+"/rollback", "application/json", []byte("{}"), 1), 404)
	var list struct{ Imports []Status }
	w = do("GET", "/api/v1/imports", "", nil, 1)
	want(w, 200)
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Imports) != 0 {
		t.Fatalf("another account's list must be empty: %s", w.Body.String())
	}
	w = do("GET", "/api/v1/imports", "", nil, 0)
	want(w, 200)
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Imports) != 1 || len(list.Imports[0].Report) != 0 {
		t.Fatalf("list: %s", w.Body.String())
	}

	// Resume is refused for a finished import; rollback works and repeats harmlessly.
	want(do("POST", "/api/v1/imports/"+id+"/resume", "application/json", []byte("{}"), 0), 409)
	w = do("POST", "/api/v1/imports/"+id+"/rollback", "application/json", []byte("{}"), 0)
	want(w, 200)
	if !strings.Contains(w.Body.String(), `"trashed":4`) {
		t.Fatalf("rollback body %s", w.Body.String())
	}
	w = do("POST", "/api/v1/imports/"+id+"/rollback", "application/json", []byte("{}"), 0)
	want(w, 200)
	if !strings.Contains(w.Body.String(), `"trashed":0`) {
		t.Fatalf("second rollback body %s", w.Body.String())
	}
	want(do("PUT", "/api/v1/imports/"+id, "application/json", good, 0, "X-Filename", "v.zip"), 415)

	// A zip holding only another zip (as Notion delivers large exports) imports the inner one.
	const nested = "77777777-7777-4777-8777-777777777777"
	w = put(nested, zipBytes(t, map[string]string{"Export-Part-1.zip": string(good), "__MACOSX/._x": "x"}), 0)
	want(w, 202)
	deadline = time.Now().Add(20 * time.Second)
	for {
		w = do("GET", "/api/v1/imports/"+nested, "", nil, 0)
		s = Status{}
		_ = json.Unmarshal(w.Body.Bytes(), &s)
		if s.State != "running" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s.State != "done" || s.Created != 3 {
		t.Fatalf("nested zip import %+v", s)
	}
}
