package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const testID = "00000000-0000-4000-8000-000000000001"
const mutationOne = "00000000-0000-4000-8000-000000000002"
const mutationTwo = "00000000-0000-4000-8000-000000000003"

func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func payload(title string, revision int, mutation string) string {
	b, _ := json.Marshal(map[string]any{"title": title, "content": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "नमस्ते — Friday nahi, Monday."}}}}}, "expectedRevision": revision, "mutationId": mutation})
	return string(b)
}

func testHandler(t *testing.T) (*store, http.Handler, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, newHandler(s, t.TempDir(), t.TempDir()), path
}

func TestDurableRevisionAndRetryAcrossRestart(t *testing.T) {
	_, h, path := testHandler(t)
	first := request(h, "PUT", "/api/notes/"+testID, payload("First", 0, mutationOne))
	if first.Code != 200 {
		t.Fatalf("create: %d %s", first.Code, first.Body)
	}
	var created note
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 || created.UpdatedAt == "" {
		t.Fatalf("missing version: %+v", created)
	}
	second := request(h, "PUT", "/api/notes/"+testID, payload("Second", 1, mutationTwo))
	if second.Code != 200 {
		t.Fatalf("update: %d %s", second.Code, second.Body)
	}
	s, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	h = newHandler(s, t.TempDir(), t.TempDir())
	retry := request(h, "PUT", "/api/notes/"+testID, payload("First", 0, mutationOne))
	if retry.Code != 200 || !bytes.Equal(retry.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("retry did not return original response: %d %s", retry.Code, retry.Body)
	}
	current := request(h, "GET", "/api/notes/"+testID, "")
	if !strings.Contains(current.Body.String(), "\"revision\":2") || !strings.Contains(current.Body.String(), "Second") {
		t.Fatalf("retry changed state: %s", current.Body)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions: %v %v", info, err)
	}
}

func TestConflictingDevicesPreserveServerVersion(t *testing.T) {
	_, h, _ := testHandler(t)
	request(h, "PUT", "/api/notes/"+testID, payload("Device one", 0, mutationOne))
	conflict := request(h, "PUT", "/api/notes/"+testID, payload("Device two", 0, mutationTwo))
	var body struct {
		Error   string `json:"error"`
		Current note   `json:"current"`
	}
	if err := json.Unmarshal(conflict.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != 409 || body.Error != "revision_conflict" || body.Current.Title != "Device one" || body.Current.Revision != 1 {
		t.Fatalf("bad conflict: %d %s", conflict.Code, conflict.Body)
	}
}

func TestMutationKeyCannotBeReusedForAnotherIntent(t *testing.T) {
	_, h, _ := testHandler(t)
	request(h, "PUT", "/api/notes/"+testID, payload("First", 0, mutationOne))
	got := request(h, "PUT", "/api/notes/"+testID, payload("Different", 1, mutationOne))
	if got.Code != 409 || !strings.Contains(got.Body.String(), "mutation_id_reused") {
		t.Fatalf("reused key accepted: %d %s", got.Code, got.Body)
	}
}

func TestConcurrentSavesHaveOneWinner(t *testing.T) {
	_, h, _ := testHandler(t)
	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	for _, key := range []string{mutationOne, mutationTwo} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			statuses <- request(h, "PUT", "/api/notes/"+testID, payload(key, 0, key)).Code
		}(key)
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for code := range statuses {
		counts[code]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("concurrent results: %v", counts)
	}
}

func TestFailedDiskWriteIsNotAcknowledgedOrVisible(t *testing.T) {
	s, h, _ := testHandler(t)
	s.path = t.TempDir()
	got := request(h, "PUT", "/api/notes/"+testID, payload("Unsaved", 0, mutationOne))
	if got.Code != 507 {
		t.Fatalf("failed storage acknowledged: %d %s", got.Code, got.Body)
	}
	read := request(h, "GET", "/api/notes/"+testID, "")
	if read.Code != 404 {
		t.Fatalf("failed write changed memory: %d", read.Code)
	}
}

func TestRejectsCrossOriginAndRebindingRequests(t *testing.T) {
	_, h, _ := testHandler(t)
	for _, test := range []struct{ host, origin string }{{"evil.test:8787", ""}, {"127.0.0.1:8787", "https://evil.test"}, {"127.0.0.1:8787", "null"}} {
		r := httptest.NewRequest("PUT", "http://"+test.host+"/api/notes/"+testID, strings.NewReader(payload("Bad", 0, mutationOne)))
		r.Header.Set("Content-Type", "application/json")
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("host=%s origin=%s: %d", test.host, test.origin, w.Code)
		}
	}
}

func TestRejectsMalformedOversizedAndInvalidDocuments(t *testing.T) {
	_, h, _ := testHandler(t)
	bodies := []string{
		"{",
		payload("Good", 0, mutationOne) + "{}",
		strings.Replace(payload("Good", 0, mutationOne), "\"expectedRevision\":0,", "", 1),
		strings.Replace(payload("Good", 0, mutationOne), "\"type\":\"doc\"", "\"type\":\"script\"", 1),
		payload(strings.Repeat("a", 301), 0, mutationOne),
	}
	for _, body := range bodies {
		got := request(h, "PUT", "/api/notes/"+testID, body)
		if got.Code != 400 {
			t.Fatalf("invalid input accepted: %d %s", got.Code, got.Body)
		}
	}
	large := request(h, "PUT", "/api/notes/"+testID, strings.Repeat("x", 300*1024))
	if large.Code != 413 {
		t.Fatalf("oversize status: %d", large.Code)
	}
}

func TestCorruptStateFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openStore(path); err == nil {
		t.Fatal("corrupt state silently discarded")
	}
}

func TestListIsAnArrayAndResponsesArePrivate(t *testing.T) {
	_, h, _ := testHandler(t)
	got := request(h, "GET", "/api/notes", "")
	if got.Code != 200 || got.Body.String() != "{\"notes\":[]}\n" {
		t.Fatalf("empty list: %d %s", got.Code, got.Body)
	}
	if got.Header().Get("Cache-Control") != "no-store" || got.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing private response headers")
	}
}
