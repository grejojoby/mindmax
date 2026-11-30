package meetings

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAudio "decodes" a file by writing a fixed number of seconds of PCM and
// "encodes" a slice as a marker holding its byte length.
type fakeAudio struct {
	seconds int
	mu      sync.Mutex
	decoded []string
}

func (f *fakeAudio) Available() bool { return true }
func (f *fakeAudio) Decode(_ context.Context, format, _ string, w io.Writer) error {
	f.mu.Lock()
	f.decoded = append(f.decoded, format)
	f.mu.Unlock()
	_, err := w.Write(make([]byte, f.seconds*SampleRate*2))
	return err
}
func (f *fakeAudio) EncodeM4AFile(_ context.Context, pcmPath, workDir string) (string, error) {
	info, err := os.Stat(pcmPath)
	if err != nil {
		return "", err
	}
	out, err := os.CreateTemp(workDir, "whole-*.m4a")
	if err != nil {
		return "", err
	}
	defer out.Close()
	_, err = out.WriteString(strings.Repeat("a", int(info.Size()/SampleRate/2))) // one byte per second
	return out.Name(), err
}
func (f *fakeAudio) EncodeM4A(_ context.Context, pcm []byte, _ string) ([]byte, error) {
	return []byte(strings.Repeat("a", len(pcm)/SampleRate/2)), nil // one byte per second
}

type fakeRouter struct {
	*httptest.Server
	mu        sync.Mutex
	requests  []routerRequest
	failFirst int // number of leading transcription calls answered with 502
	texts     []string
	chat      string
	// chatFn, when set, answers each chat request from its user message (long-meeting windows and the merge).
	chatFn func(user string) string
}
type routerRequest struct {
	path, auth, model, language, format, filename, languageCode string
	hasLanguage                                   bool
	languages                                     []string
	fileLen                                       int
	chatBody                                      map[string]any
}

func newFakeRouter(t *testing.T, texts []string) *fakeRouter {
	f := &fakeRouter{texts: texts}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		req := routerRequest{path: r.URL.Path, auth: r.Header.Get("Authorization")}
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			media, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if media != "multipart/form-data" {
				t.Errorf("transcription content type %q", media)
			}
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				part, err := mr.NextPart()
				if err != nil {
					break
				}
				data, _ := io.ReadAll(part)
				switch part.FormName() {
				case "model":
					req.model = string(data)
				case "language":
					req.language, req.hasLanguage = string(data), true
				case "response_format":
					req.format = string(data)
				case "languages[]":
					req.languages = append(req.languages, string(data))
				case "language_code":
					req.languageCode = string(data)
				case "file":
					req.fileLen, req.filename = len(data), part.FileName()
				}
			}
			f.requests = append(f.requests, req)
			if f.failFirst > 0 {
				f.failFirst--
				http.Error(w, `{"error":"secret echo sk-test-key"}`, 502)
				return
			}
			n := 0
			for _, q := range f.requests {
				if q.path == req.path {
					n++
				}
			}
			text := "Hello there."
			if n-1 < len(f.texts) {
				text = f.texts[n-1]
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"text": text})
		case "/v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&req.chatBody)
			f.requests = append(f.requests, req)
			reply := f.chat
			if f.chatFn != nil {
				msgs, _ := req.chatBody["messages"].([]any)
				user, _ := msgs[len(msgs)-1].(map[string]any)["content"].(string)
				reply = f.chatFn(user)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": reply}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func testPipeline(t *testing.T, seconds int) (*pipeline, *fakeAudio) {
	audio := &fakeAudio{seconds: seconds}
	return &pipeline{audio: audio, provider: NewProvider(), workDir: t.TempDir(), now: func() time.Time { return time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC) }}, audio
}

func parts(t *testing.T, formats ...string) []partFile {
	var out []partFile
	for _, f := range formats {
		p := filepath.Join(t.TempDir(), "in")
		_ = os.WriteFile(p, []byte("x"), 0600)
		out = append(out, partFile{f, p})
	}
	return out
}

func TestTranscribeSlicesSendsInOrderAndEstimatesTiming(t *testing.T) {
	router := newFakeRouter(t, []string{"First slice one. First slice two.", "Second slice."})
	p, audio := testPipeline(t, 200) // 200 s => two slices (about 180 s + 20 s)
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "sk-test-key", Model: "openai/gpt-4o-transcribe", Language: "auto"}
	tr, err := p.Transcribe(context.Background(), cfg, parts(t, "matroska"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	if len(router.requests) != 2 {
		t.Fatalf("want 2 slice requests, got %d", len(router.requests))
	}
	for _, r := range router.requests {
		if r.auth != "Bearer sk-test-key" || r.model != "openai/gpt-4o-transcribe" || r.format != "json" || r.hasLanguage || r.filename != "slice.m4a" {
			t.Fatalf("request does not follow the contract (auto language must omit the field): %+v", r)
		}
	}
	if router.requests[0].fileLen < 170 || router.requests[0].fileLen > 180 || audio.decoded[0] != "matroska" {
		t.Fatalf("first slice should be about 180 s: %+v", router.requests[0])
	}
	if tr.Timing != "estimated" || tr.Locale != "auto" || tr.Provider != "fastrouter:openai/gpt-4o-transcribe" || tr.DurationSeconds != 200 {
		t.Fatalf("provenance: %+v", tr)
	}
	if len(tr.Segments) != 3 || tr.Segments[0].ID != "s0001" || tr.Segments[2].ID != "s0003" {
		t.Fatalf("segments: %+v", tr.Segments)
	}
	if tr.Segments[0].Start != 0 || tr.Segments[1].End > 180 || tr.Segments[1].End < 170 || tr.Segments[2].End != 200 || tr.Segments[2].Start != tr.Segments[1].End {
		t.Fatalf("timing not estimated inside each slice: %+v", tr.Segments)
	}
}

func TestTranscribeSendsExplicitLanguage(t *testing.T) {
	router := newFakeRouter(t, nil)
	p, _ := testPipeline(t, 5)
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m", Language: "hi"}
	tr, err := p.Transcribe(context.Background(), cfg, parts(t, "ogg", "wav"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	if !router.requests[0].hasLanguage || router.requests[0].language != "hi" || tr.Locale != "hi" || tr.DurationSeconds != 10 {
		t.Fatalf("%+v %+v", router.requests[0], tr)
	}
}

// Sarvam speech through FastRouter (sarvam/saaras:v3): BCP-47 language_code, no response_format, short slices.
func TestTranscribeSarvamThroughFastRouter(t *testing.T) {
	router := newFakeRouter(t, nil)
	p, _ := testPipeline(t, 60)
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "sarvam/saaras:v3", Language: "hi"}
	tr, err := p.Transcribe(context.Background(), cfg, parts(t, "ogg"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	// Cuts fall at the quietest point up to 8 s before each 25 s mark, so 60 s is three or four slices.
	if n := len(router.requests); n < 3 || n > 4 {
		t.Fatalf("60 s should be three or four slices of at most %d s, got %d", SarvamSliceSecs, n)
	}
	for _, r := range router.requests {
		if r.languageCode != "hi-IN" || r.hasLanguage || len(r.languages) != 0 || r.format != "" || r.fileLen > SarvamSliceSecs {
			t.Fatalf("sarvam request: %+v", r)
		}
	}
	if tr.Provider != "fastrouter:sarvam/saaras:v3" {
		t.Fatalf("provider: %s", tr.Provider)
	}
	router.requests = nil
	cfg.Language = "auto"
	if _, err := p.Transcribe(context.Background(), cfg, parts(t, "ogg"), func() {}); err != nil {
		t.Fatal(err)
	}
	if router.requests[0].languageCode != "" {
		t.Fatalf("auto must omit language_code: %+v", router.requests[0])
	}
}

func TestTranscribeUsesLanguagesListForGPTTranscribe(t *testing.T) {
	router := newFakeRouter(t, nil)
	p, _ := testPipeline(t, 5)
	for _, model := range []string{"openai/gpt-transcribe", "gpt-transcribe-2026-08-26"} {
		router.requests = nil
		cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: model, Language: "hi"}
		if _, err := p.Transcribe(context.Background(), cfg, parts(t, "ogg"), func() {}); err != nil {
			t.Fatal(err)
		}
		r := router.requests[0]
		if r.hasLanguage || len(r.languages) != 1 || r.languages[0] != "hi" || r.format != "" {
			t.Fatalf("%s: gpt-transcribe takes languages[] and no response_format: %+v", model, r)
		}
	}
	if !usesLanguagesList("openai/gpt-transcribe") || usesLanguagesList("openai/gpt-4o-transcribe") || usesLanguagesList("x/gpt-transcriber") {
		t.Fatal("usesLanguagesList")
	}
	for model, want := range map[string]string{"openai/gpt-4o-transcribe": "2027-02-26", "openai/gpt-4o-mini-transcribe-2025-12-15": "2027-02-26", "whisper-1": "2027-02-26", "openai/gpt-transcribe": "", "sarvam": ""} {
		if RetirementDate(model) != want {
			t.Fatalf("RetirementDate(%q)", model)
		}
	}
}

func TestTranscribeRetriesTwiceThenSucceeds(t *testing.T) {
	router := newFakeRouter(t, []string{"", "", "Recovered."})
	router.failFirst = 2
	p, _ := testPipeline(t, 5)
	tr, err := p.Transcribe(context.Background(), ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m"}, parts(t, "ogg"), func() {})
	if err != nil || len(tr.Segments) != 1 || len(router.requests) != 3 {
		t.Fatalf("%v %d %+v", err, len(router.requests), tr)
	}
}

func TestTranscribeFailsWholeJobAfterRetriesWithoutLeakingKey(t *testing.T) {
	router := newFakeRouter(t, nil)
	router.failFirst = 99
	p, _ := testPipeline(t, 200)
	_, err := p.Transcribe(context.Background(), ProviderConfig{BaseURL: router.URL + "/v1", Key: "sk-test-key", Model: "m"}, parts(t, "ogg"), func() {})
	je, ok := err.(*jobError)
	if !ok || je.code != "provider_error" || len(router.requests) != 3 {
		t.Fatalf("want provider_error after 3 tries, got %v (%d requests)", err, len(router.requests))
	}
	if strings.Contains(je.message, "sk-test-key") || strings.Contains(je.message, "secret echo") || !strings.Contains(je.message, "502") {
		t.Fatalf("message must carry the status only: %q", je.message)
	}
}

func TestTranscribeRejectsOverlongAndEmpty(t *testing.T) {
	router := newFakeRouter(t, nil)
	long, _ := testPipeline(t, MaxDurationSecs+1)
	_, err := long.Transcribe(context.Background(), ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m"}, parts(t, "ogg"), func() {})
	if je, ok := err.(*jobError); !ok || je.code != "too_long" || len(router.requests) != 0 {
		t.Fatalf("%v", err)
	}
	empty, _ := testPipeline(t, 0)
	_, err = empty.Transcribe(context.Background(), ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m"}, parts(t, "ogg"), func() {})
	if je, ok := err.(*jobError); !ok || je.code != "audio_invalid" {
		t.Fatalf("%v", err)
	}
	silent := newFakeRouter(t, []string{"   "})
	p, _ := testPipeline(t, 5)
	_, err = p.Transcribe(context.Background(), ProviderConfig{BaseURL: silent.URL + "/v1", Key: "k-12345678", Model: "m"}, parts(t, "ogg"), func() {})
	if je, ok := err.(*jobError); !ok || je.code != "no_speech" {
		t.Fatalf("%v", err)
	}
}

func TestMinutesRequestAndValidation(t *testing.T) {
	router := newFakeRouter(t, nil)
	router.chat = `{"summary":[{"text":"Ship","evidence":["s0001"]}],"actionItems":[],"conclusions":[{"kind":"open","text":"Date","evidence":["s0002"]}]}`
	p, _ := testPipeline(t, 5)
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "sk-test-key", Model: "openai/gpt-5.1"}
	m, err := p.Minutes(context.Background(), cfg, "hinglish", "", testSegments, func() {})
	if err != nil {
		t.Fatal(err)
	}
	req := router.requests[0]
	if req.auth != "Bearer sk-test-key" || req.chatBody["model"] != "openai/gpt-5.1" || req.chatBody["temperature"] != float64(0) {
		t.Fatalf("%+v", req)
	}
	if _, has := req.chatBody["response_format"]; has {
		t.Fatal("the contract forbids response_format")
	}
	msgs := req.chatBody["messages"].([]any)
	if len(msgs) != 2 || !strings.Contains(msgs[0].(map[string]any)["content"].(string), "in Hinglish,") {
		t.Fatalf("%v", msgs)
	}
	if m.Provider != "fastrouter:openai/gpt-5.1" || m.Language != "hinglish" || m.CreatedAt != "2026-11-23T09:00:00Z" {
		t.Fatalf("%+v", m)
	}

	router.chat = `{"summary":[{"text":"Invented","evidence":["s0042"]}],"actionItems":[],"conclusions":[]}`
	if _, err = p.Minutes(context.Background(), cfg, "en", "", testSegments, func() {}); err == nil || err.(*jobError).code != "bad_output" {
		t.Fatalf("unknown evidence must be rejected: %v", err)
	}
	huge := []Segment{{ID: "s0001", Text: strings.Repeat("x", maxLongTranscriptLen+1)}}
	before := len(router.requests)
	if _, err = p.Minutes(context.Background(), cfg, "en", "", huge, func() {}); err == nil || err.(*jobError).code != "transcript_too_long" || len(router.requests) != before {
		t.Fatalf("over-long transcript must be rejected before any request: %v", err)
	}
}

func TestLongMeetingMinutesAreWindowedThenMerged(t *testing.T) {
	router := newFakeRouter(t, nil)
	p, _ := testPipeline(t, 5)
	// 150 lines of 1,000 characters: three windows (60 + 60 + 30 lines), then one merge.
	var segs []Segment
	for i := 1; i <= 150; i++ {
		segs = append(segs, Segment{ID: fmt.Sprintf("s%04d", i), Start: float64(i), End: float64(i + 1), Text: strings.Repeat("बात ", 250)})
	}
	first := regexp.MustCompile(`\[(s\d{4})\]`)
	merge := `{"summary":[{"text":"Plan changed to Monday","evidence":["s0061","s0121"]}],"actionItems":[],"conclusions":[{"kind":"decision","text":"Ship Monday, not Friday","evidence":["s0121"]}]}`
	router.chatFn = func(user string) string {
		if strings.Contains(user, "Parts:") {
			return merge
		}
		id := first.FindStringSubmatch(user)[1]
		return `{"summary":[{"text":"Part starting ` + id + `","evidence":["` + id + `"]}],"actionItems":[],"conclusions":[]}`
	}
	meter := &countingMeter{allow: 100}
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m", Meter: meter}
	beats := 0
	m, err := p.Minutes(context.Background(), cfg, "en", "", segs, func() { beats++ })
	if err != nil {
		t.Fatal(err)
	}
	var chats []routerRequest
	for _, r := range router.requests {
		if r.path == "/v1/chat/completions" {
			chats = append(chats, r)
		}
	}
	if len(chats) != 4 || beats != 4 || meter.reserved["text"] != 4 {
		t.Fatalf("three windows and a merge: %d requests, %d lease extensions, %+v", len(chats), beats, meter.reserved)
	}
	system := chats[3].chatBody["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "consecutive parts of one meeting") || m.Conclusions[0].Text != "Ship Monday, not Friday" || m.Provider != "fastrouter:m" {
		t.Fatalf("merged minutes: %+v / %s", m, system)
	}
	// The merge may cite only lines the windows cited: s0002 is in the transcript but no window cited it.
	merge = `{"summary":[{"text":"x","evidence":["s0002"]}],"actionItems":[],"conclusions":[]}`
	if _, err = p.Minutes(context.Background(), cfg, "en", "", segs, func() {}); ErrorCode(err) != "bad_output" {
		t.Fatalf("a merge citing uncited lines must be rejected: %v", err)
	}
	if got := windows(segs, windowLen); len(got) != 3 || len(got[0]) != 60 || len(got[2]) != 30 {
		t.Fatalf("windows by characters: %d", len(got))
	}
}

func TestProviderDoesNotFollowRedirectsWithKey(t *testing.T) {
	var leaked bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = r.Header.Get("Authorization") != "" }))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer redirector.Close()
	_, err := NewProvider().Transcribe(context.Background(), ProviderConfig{BaseURL: redirector.URL, Key: "sk-test-key", Model: "m"}, []byte("a"))
	if err == nil || leaked {
		t.Fatalf("redirect followed (leaked=%v, err=%v)", leaked, err)
	}
}

func TestValidateBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.fastrouter.ai/api/v1/": "https://api.fastrouter.ai/api/v1",
		"http://127.0.0.1:8080/v1":          "http://127.0.0.1:8080/v1",
		"http://localhost/v1":               "http://localhost/v1",
	} {
		if got, err := ValidateBaseURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ftp://x", "http://example.com/v1", "https://u:p@example.com", "https://example.com/v1?key=1", "https://example.com/#x", "example.com", "https://"} {
		if _, err := ValidateBaseURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestSealerRoundTripAndBinding(t *testing.T) {
	if s, err := NewSealer(""); s != nil || err != nil {
		t.Fatal("no secret means no sealer")
	}
	if _, err := NewSealer("c2hvcnQ="); err == nil {
		t.Fatal("short key accepted")
	}
	s, err := NewSealer("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	if err != nil {
		t.Fatal(err)
	}
	blob, _ := s.Seal([]byte("sk-live-secret"), []byte("ws1"))
	if strings.Contains(string(blob), "sk-live") {
		t.Fatal("ciphertext contains the key")
	}
	if got, err := s.Open(blob, []byte("ws1")); err != nil || string(got) != "sk-live-secret" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := s.Open(blob, []byte("ws2")); err == nil {
		t.Fatal("ciphertext opened for another workspace")
	}
}
