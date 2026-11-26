package meetings

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSarvam implements the batch endpoints Mindmax uses, with presigned upload and download URLs on the same server.
type fakeSarvam struct {
	*httptest.Server
	mu          sync.Mutex
	params      map[string]any
	uploaded    []byte
	uploadHdr   http.Header
	downloadHdr http.Header
	apiKeys     []string
	polls       int
	pending     int    // status checks answered "Running" before "Completed"
	state       string // final state, default "Completed"
	result      string // JSON written as the output file
	failCreate  int    // HTTP status for job creation, 0 = OK
}

const sarvamKey = "sarvam-secret-key"

func newFakeSarvam(t *testing.T) *fakeSarvam {
	f := &fakeSarvam{state: "Completed", pending: 2, result: `{"request_id":"r","transcript":"Ship Friday. Asha owns it.","language_code":"hi-IN",
		"diarized_transcript":{"entries":[{"transcript":"हम शुक्रवार को भेजेंगे।","start_time_seconds":0.4,"end_time_seconds":3.2,"speaker_id":"0"},
		{"transcript":"Asha owns the release.","start_time_seconds":3.2,"end_time_seconds":6.0,"speaker_id":"1"},
		{"transcript":"Okay.","start_time_seconds":6.1,"end_time_seconds":99,"speaker_id":"0"}]}}`}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/speech-to-text/") {
			f.apiKeys = append(f.apiKeys, r.Header.Get("api-subscription-key"))
			if r.Header.Get("api-subscription-key") != sarvamKey {
				http.Error(w, `{"error":"bad key"}`, 403)
				return
			}
		}
		switch {
		case r.Method == "POST" && r.URL.Path == "/speech-to-text/job/v1":
			if f.failCreate != 0 {
				http.Error(w, `{"error":"echo `+sarvamKey+`"}`, f.failCreate)
				return
			}
			var body struct {
				Params map[string]any `json:"job_parameters"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.params = body.Params
			_, _ = io.WriteString(w, `{"job_id":"job-1","job_state":"Accepted"}`)
		case r.Method == "POST" && r.URL.Path == "/speech-to-text/job/v1/upload-files":
			_, _ = io.WriteString(w, `{"job_id":"job-1","upload_urls":{"meeting.m4a":{"file_url":"`+f.URL+`/blob/in/meeting.m4a?sig=abc"}}}`)
		case r.Method == "PUT" && r.URL.Path == "/blob/in/meeting.m4a":
			f.uploadHdr = r.Header.Clone()
			f.uploaded, _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		case r.Method == "POST" && r.URL.Path == "/speech-to-text/job/v1/job-1/start":
			_, _ = io.WriteString(w, `{"job_id":"job-1","job_state":"Pending"}`)
		case r.Method == "GET" && r.URL.Path == "/speech-to-text/job/v1/job-1/status":
			f.polls++
			state := f.state
			if f.polls <= f.pending {
				state = "Running"
			}
			_, _ = io.WriteString(w, `{"job_id":"job-1","job_state":"`+state+`","job_details":[{"inputs":[{"file_name":"meeting.m4a"}],"outputs":[{"file_name":"0.json"}],"state":"Success"}]}`)
		case r.Method == "POST" && r.URL.Path == "/speech-to-text/job/v1/download-files":
			_, _ = io.WriteString(w, `{"job_id":"job-1","download_urls":{"0.json":{"file_url":"`+f.URL+`/blob/out/0.json?sig=def"}}}`)
		case r.Method == "GET" && r.URL.Path == "/blob/out/0.json":
			f.downloadHdr = r.Header.Clone()
			_, _ = io.WriteString(w, f.result)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

type sarvamMeter struct {
	mu    sync.Mutex
	units map[string]int64
	calls int
}

func (m *sarvamMeter) Reserve(_ context.Context, capability string, units int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.units == nil {
		m.units = map[string]int64{}
	}
	m.units[capability] += units
	m.calls++
	return nil
}

func TestSarvamTranscribeSendsOneJobAndKeepsSpeakers(t *testing.T) {
	sv := newFakeSarvam(t)
	p, _ := testPipeline(t, 20)
	meter := &sarvamMeter{}
	cfg := SarvamConfig{BaseURL: sv.URL, Key: sarvamKey, Model: "saaras:v4", Mode: "codemix", Language: "auto", Meter: meter, PollEvery: time.Millisecond}
	beats := 0
	tr, err := p.TranscribeSarvam(context.Background(), cfg, parts(t, "ogg"), func() { beats++ })
	if err != nil {
		t.Fatal(err)
	}
	// Job parameters: diarization on, model and mode as configured, language detection for "auto".
	if sv.params["with_diarization"] != true || sv.params["model"] != "saaras:v4" || sv.params["mode"] != "codemix" || sv.params["language_code"] != "unknown" {
		t.Fatalf("job parameters %v", sv.params)
	}
	// The key goes only to the API, never to presigned storage URLs.
	for _, k := range sv.apiKeys {
		if k != sarvamKey {
			t.Fatal("every API call carries the key")
		}
	}
	if sv.uploadHdr.Get("api-subscription-key") != "" || sv.downloadHdr.Get("api-subscription-key") != "" || sv.uploadHdr.Get("Authorization") != "" {
		t.Fatal("the key must not reach storage URLs")
	}
	if sv.uploadHdr.Get("x-ms-blob-type") != "BlockBlob" || sv.uploadHdr.Get("Content-Type") != "audio/mp4" || len(sv.uploaded) != 20 {
		t.Fatalf("upload: %v, %d bytes", sv.uploadHdr, len(sv.uploaded))
	}
	if sv.polls != 3 || beats < 3 {
		t.Fatalf("polled %d times, %d lease extensions", sv.polls, beats)
	}
	// One reservation for the whole recording.
	if meter.calls != 1 || meter.units["audio"] != 20 {
		t.Fatalf("reservations %+v", meter)
	}
	// Speakers in order of appearance, provider times, the last end clamped to the recording.
	if tr.Provider != "sarvam:saaras:v4:codemix" || tr.Timing != "exact" || tr.Locale != "hi-IN" || len(tr.Segments) != 3 {
		t.Fatalf("%+v", tr)
	}
	s := tr.Segments
	if s[0].ID != "s0001" || s[0].Speaker != "Speaker 1" || s[1].Speaker != "Speaker 2" || s[2].Speaker != "Speaker 1" || s[0].Start != 0.4 || s[2].End != 20 || s[0].Text != "हम शुक्रवार को भेजेंगे।" {
		t.Fatalf("segments %+v", s)
	}
}

func TestSarvamFailuresSendNothingMoreAndNeverLeakTheKey(t *testing.T) {
	p, _ := testPipeline(t, 5)
	run := func(sv *fakeSarvam, key string) (*sarvamMeter, error) {
		meter := &sarvamMeter{}
		cfg := SarvamConfig{BaseURL: sv.URL, Key: key, Model: "saaras:v4", Mode: "transcribe", Language: "hi", Meter: meter, PollEvery: time.Millisecond}
		_, err := p.TranscribeSarvam(context.Background(), cfg, parts(t, "wav"), func() {})
		return meter, err
	}
	bad := newFakeSarvam(t)
	meter, err := run(bad, "wrong-key-123")
	if ErrorCode(err) != "provider_error" || !strings.Contains(err.Error(), "rejected the API key") || meter.calls != 0 || bad.uploaded != nil {
		t.Fatalf("a rejected key: %v, %d reservations", err, meter.calls)
	}
	echo := newFakeSarvam(t)
	echo.failCreate = 500
	if _, err = run(echo, sarvamKey); err == nil || strings.Contains(err.Error(), sarvamKey) || strings.Contains(err.Error(), "echo") {
		t.Fatalf("provider text must not be shown: %v", err)
	}
	failed := newFakeSarvam(t)
	failed.state = "Failed"
	if _, err = run(failed, sarvamKey); ErrorCode(err) != "provider_error" || !strings.Contains(err.Error(), "audio is kept") {
		t.Fatalf("a failed job: %v", err)
	}
	if failed.params["language_code"] != "hi-IN" {
		t.Fatalf("an explicit language becomes a Sarvam code: %v", failed.params)
	}
	empty := newFakeSarvam(t)
	empty.result = `{"transcript":"   "}`
	if _, err = run(empty, sarvamKey); ErrorCode(err) != "no_speech" {
		t.Fatalf("no speech: %v", err)
	}
	// A storage URL that is not https (or loopback http) is refused before any audio is sent.
	if _, err := presigned("http://storage.example.com/x?sig=1"); err == nil {
		t.Fatal("plain http storage must be refused")
	}
	if _, err := presigned("https://user:pw@storage.example.com/x"); err == nil {
		t.Fatal("credentials in a storage URL must be refused")
	}
}

func TestSarvamSegmentsFallBackToChunksThenText(t *testing.T) {
	var r sarvamResult
	_ = json.Unmarshal([]byte(`{"transcript":"a b","timestamps":{"words":["Hello there.","Bye."],"start_time_seconds":[0,2],"end_time_seconds":[2,3]}}`), &r)
	s := sarvamSegments(r, 10)
	if len(s) != 2 || s[0].Speaker != "" || s[1].Start != 2 || s[1].Text != "Bye." {
		t.Fatalf("chunks: %+v", s)
	}
	_ = json.Unmarshal([]byte(`{"transcript":"Only text."}`), &r)
	r.Timestamps = nil
	if s = sarvamSegments(r, 7); len(s) != 1 || s[0].End != 7 {
		t.Fatalf("plain transcript: %+v", s)
	}
	// Numeric speaker ids and out-of-order times are normalised.
	_ = json.Unmarshal([]byte(`{"diarized_transcript":{"entries":[{"transcript":"x","start_time_seconds":5,"end_time_seconds":6,"speaker_id":3},{"transcript":"y","start_time_seconds":4,"end_time_seconds":3,"speaker_id":3}]}}`), &r)
	if s = sarvamSegments(r, 10); len(s) != 2 || s[1].Start != 5 || s[1].End != 5 || s[1].Speaker != "Speaker 1" {
		t.Fatalf("normalised: %+v", s)
	}
}

func TestSpeakersReachTheMinutesPromptAndNote(t *testing.T) {
	segs := []Segment{{ID: "s0001", Start: 0, End: 2, Text: "We ship Friday.", Speaker: "Speaker 1"}}
	system, user := minutesMessages("en", segs, "")
	if !strings.Contains(user, "[s0001] Speaker 1: We ship Friday.") || !strings.Contains(system, "never use such a label as an owner") {
		t.Fatalf("prompt:\n%s\n%s", system, user)
	}
	plainSystem, _ := minutesMessages("en", []Segment{{ID: "s0001", Text: "x"}}, "")
	if strings.Contains(plainSystem, "speaker label") {
		t.Fatal("the speaker note is only for transcripts with speakers")
	}
	_, raw, err := buildMinutesNote(noteMeta{Created: time.Now(), Timezone: "UTC"}, Transcript{Timing: "exact", Segments: segs}, nil, 2)
	if err != nil || !strings.Contains(string(raw), `"Speaker"`) || !strings.Contains(string(raw), `"Speaker 1"`) {
		t.Fatalf("minutes note: %v %s", err, raw)
	}
}
