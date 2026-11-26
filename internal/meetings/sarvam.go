package meetings

// Sarvam batch speech-to-text with speaker separation (P4.3). One job per meeting: create the job, ask for an upload
// URL, upload the recording (one AAC .m4a file), start, poll, then download the JSON result. Facts about the API come
// from docs.sarvam.ai read on 26 November 2026; anything marked unverified there has not run against a real account.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultSarvamBaseURL is Sarvam's API address. Tests point SarvamConfig.BaseURL at a local fake.
const DefaultSarvamBaseURL = "https://api.sarvam.ai"

// SarvamModes are the output modes the batch API offers for saaras:v4.
var SarvamModes = map[string]string{
	"transcribe": "original language and script",
	"codemix":    "code-mixed (Hinglish as spoken)",
	"translit":   "Roman script",
	"verbatim":   "word for word, with fillers",
}

// SarvamConfig is resolved per job from the workspace settings. Key is secret: it only goes into the
// api-subscription-key header, never into presigned upload or download requests.
type SarvamConfig struct {
	BaseURL  string
	Key      string
	Model    string
	Mode     string
	Language string // "auto" or an ISO-639-1 code from AI settings
	Meter    Meter
	// PollEvery is the wait between status checks (default 5 s); MaxWait bounds the whole job (default 3 h).
	PollEvery, MaxWait time.Duration
}

// sarvamLanguage maps the settings language to a Sarvam language_code. "unknown" asks Sarvam to detect it
// (unverified for saaras:v4 batch jobs).
func sarvamLanguage(lang string) string {
	if lang == "" || lang == "auto" {
		return "unknown"
	}
	return lang + "-IN"
}

type sarvamError struct {
	step   string
	status int
}

func (e sarvamError) Error() string {
	return fmt.Sprintf("sarvam %s failed (HTTP %d)", e.step, e.status)
}

func sarvamFailure(err error) error {
	var se sarvamError
	switch {
	case errors.As(err, &se) && (se.status == 401 || se.status == 403):
		return failure("provider_error", "Sarvam rejected the API key. Check the Sarvam key in AI settings. The audio is kept.")
	case errors.As(err, &se) && se.status == 429:
		return failure("provider_error", "Sarvam is limiting requests right now. Try again later. The audio is kept.")
	case errors.As(err, &se) && se.status != 0:
		return failure("provider_error", fmt.Sprintf("Sarvam rejected the transcription request (%s, HTTP %d). The audio is kept.", se.step, se.status))
	}
	var je *jobError
	if errors.As(err, &je) {
		return err
	}
	return failure("provider_error", "Could not reach Sarvam for transcription. Try again. The audio is kept.")
}

// sarvamJSON sends one authenticated API call and decodes the JSON reply into out (when non-nil).
func (p *Provider) sarvamJSON(ctx context.Context, cfg SarvamConfig, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.BaseURL+path, r)
	if err != nil {
		return sarvamError{step: path}
	}
	req.Header.Set("api-subscription-key", cfg.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return sarvamError{step: path}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return sarvamError{step: path, status: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return sarvamError{step: stepName(path), status: resp.StatusCode}
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return failure("bad_output", "Sarvam returned a response Mindmax could not read. The audio is kept; try again.")
	}
	return nil
}

func stepName(path string) string {
	switch {
	case strings.HasSuffix(path, "/upload-files"):
		return "upload"
	case strings.HasSuffix(path, "/start"):
		return "start"
	case strings.HasSuffix(path, "/status"):
		return "status"
	case strings.HasSuffix(path, "/download-files"):
		return "download"
	}
	return "create job"
}

// presigned checks a storage URL handed back by Sarvam: https only (http just for loopback in development), no
// credentials in the URL. The request carries no Sarvam key.
func presigned(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", failure("bad_output", "Sarvam returned an unusable storage address. The audio is kept.")
	}
	base := u.Scheme + "://" + u.Host + u.Path
	if _, err := ValidateBaseURL(base); err != nil {
		return "", failure("bad_output", "Sarvam returned an unusable storage address. The audio is kept.")
	}
	return raw, nil
}

type sarvamResult struct {
	Transcript   string `json:"transcript"`
	LanguageCode string `json:"language_code"`
	Timestamps   *struct {
		Chunks []string  `json:"chunks"`
		Words  []string  `json:"words"`
		Start  []float64 `json:"start_time_seconds"`
		End    []float64 `json:"end_time_seconds"`
	} `json:"timestamps"`
	Diarized *struct {
		Entries []struct {
			Transcript string          `json:"transcript"`
			Start      float64         `json:"start_time_seconds"`
			End        float64         `json:"end_time_seconds"`
			Speaker    json.RawMessage `json:"speaker_id"`
		} `json:"entries"`
	} `json:"diarized_transcript"`
}

// SarvamTranscribe runs one batch job for the recording at m4aPath (seconds long) and returns its segments, the
// detected language code and whether speakers were separated. progress is called on every status check so the job
// lease can be extended.
func (p *Provider) SarvamTranscribe(ctx context.Context, cfg SarvamConfig, m4aPath string, seconds int64, progress func()) ([]Segment, string, error) {
	poll, maxWait := cfg.PollEvery, cfg.MaxWait
	if poll <= 0 {
		poll = 5 * time.Second
	}
	if maxWait <= 0 {
		maxWait = 3 * time.Hour
	}
	var job struct {
		JobID string `json:"job_id"`
	}
	params := map[string]any{"model": cfg.Model, "mode": cfg.Mode, "language_code": sarvamLanguage(cfg.Language), "with_diarization": true}
	if err := p.sarvamJSON(ctx, cfg, http.MethodPost, "/speech-to-text/job/v1", map[string]any{"job_parameters": params}, &job); err != nil {
		return nil, "", sarvamFailure(err)
	}
	if job.JobID == "" || len(job.JobID) > 200 || strings.ContainsAny(job.JobID, "/?#% ") {
		return nil, "", failure("bad_output", "Sarvam returned no usable job. The audio is kept; try again.")
	}
	jobPath := "/speech-to-text/job/v1/" + url.PathEscape(job.JobID)
	const name = "meeting.m4a"
	var up struct {
		URLs map[string]struct {
			FileURL string `json:"file_url"`
		} `json:"upload_urls"`
	}
	if err := p.sarvamJSON(ctx, cfg, http.MethodPost, "/speech-to-text/job/v1/upload-files", map[string]any{"job_id": job.JobID, "files": []string{name}}, &up); err != nil {
		return nil, "", sarvamFailure(err)
	}
	target, err := presigned(up.URLs[name].FileURL)
	if err != nil {
		return nil, "", err
	}
	// The audio leaves the server here: reserve it first, once (a Sarvam job is one request).
	if err := (ProviderConfig{Meter: cfg.Meter}).reserve(ctx, "audio", seconds); err != nil {
		return nil, "", err
	}
	if err := p.putFile(ctx, target, m4aPath); err != nil {
		return nil, "", sarvamFailure(err)
	}
	if err := p.sarvamJSON(ctx, cfg, http.MethodPost, jobPath+"/start", map[string]any{}, nil); err != nil {
		return nil, "", sarvamFailure(err)
	}
	var status struct {
		State   string `json:"job_state"`
		Details []struct {
			Outputs []struct {
				FileName string `json:"file_name"`
			} `json:"outputs"`
		} `json:"job_details"`
	}
	deadline := time.Now().Add(maxWait)
	for {
		progress()
		if err := p.sarvamJSON(ctx, cfg, http.MethodGet, jobPath+"/status", nil, &status); err != nil {
			return nil, "", sarvamFailure(err)
		}
		if status.State == "Completed" || status.State == "PartiallyCompleted" {
			break
		}
		if status.State == "Failed" {
			return nil, "", failure("provider_error", "Sarvam could not transcribe this recording. The audio is kept; try again or use another provider.")
		}
		if time.Now().After(deadline) {
			return nil, "", failure("provider_timeout", "Sarvam did not finish within 3 hours. The audio is kept; try again.")
		}
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case <-time.After(poll):
		}
	}
	var output string
	for _, d := range status.Details {
		for _, o := range d.Outputs {
			if output == "" && o.FileName != "" {
				output = o.FileName
			}
		}
	}
	if output == "" {
		return nil, "", failure("provider_error", "Sarvam finished without a transcript. The audio is kept; try again.")
	}
	var down struct {
		URLs map[string]struct {
			FileURL string `json:"file_url"`
		} `json:"download_urls"`
	}
	if err := p.sarvamJSON(ctx, cfg, http.MethodPost, "/speech-to-text/job/v1/download-files", map[string]any{"job_id": job.JobID, "files": []string{output}}, &down); err != nil {
		return nil, "", sarvamFailure(err)
	}
	source, err := presigned(down.URLs[output].FileURL)
	if err != nil {
		return nil, "", err
	}
	raw, err := p.getFile(ctx, source)
	if err != nil {
		return nil, "", sarvamFailure(err)
	}
	var result sarvamResult
	if json.Unmarshal(raw, &result) != nil {
		return nil, "", failure("bad_output", "Sarvam's transcript could not be read. The audio is kept; try again.")
	}
	segments := sarvamSegments(result, float64(seconds))
	if len(segments) == 0 {
		return nil, "", failure("no_speech", "No speech was recognized. The audio is kept.")
	}
	return segments, result.LanguageCode, nil
}

// sarvamSegments turns the result into transcript segments: one per speaker turn when diarized, otherwise one per
// timestamped chunk. Speakers become "Speaker 1", "Speaker 2"… in order of first appearance. Times are clamped to
// the recording and kept in order.
func sarvamSegments(r sarvamResult, duration float64) []Segment {
	clamp := func(v float64) float64 {
		if v < 0 || v != v {
			return 0
		}
		if duration > 0 && v > duration {
			return duration
		}
		return v
	}
	var out []Segment
	add := func(start, end float64, text, speaker string) {
		text = strings.TrimSpace(text)
		if text == "" || !utf8.ValidString(text) {
			return
		}
		if r := []rune(text); len(r) > maxSegmentRunes {
			text = string(r[:maxSegmentRunes])
		}
		start, end = clamp(start), clamp(end)
		if n := len(out); n > 0 && start < out[n-1].Start {
			start = out[n-1].Start
		}
		if end < start {
			end = start
		}
		out = append(out, Segment{ID: fmt.Sprintf("s%04d", len(out)+1), Start: round3(start), End: round3(end), Text: text, Speaker: speaker})
	}
	if r.Diarized != nil && len(r.Diarized.Entries) > 0 {
		labels := map[string]string{}
		for _, e := range r.Diarized.Entries {
			id := strings.Trim(string(e.Speaker), `" `)
			label, ok := labels[id]
			if !ok {
				label = "Speaker " + strconv.Itoa(len(labels)+1)
				labels[id] = label
			}
			add(e.Start, e.End, e.Transcript, label)
		}
		return out
	}
	if t := r.Timestamps; t != nil {
		chunks := t.Chunks
		if len(chunks) == 0 {
			chunks = t.Words
		}
		if len(chunks) > 0 && len(chunks) == len(t.Start) && len(chunks) == len(t.End) {
			for i, c := range chunks {
				add(t.Start[i], t.End[i], c, "")
			}
			return out
		}
	}
	if strings.TrimSpace(r.Transcript) != "" {
		add(0, duration, r.Transcript, "")
	}
	return out
}

func (p *Provider) putFile(ctx context.Context, target, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return failure("storage", "Could not read prepared audio.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return failure("storage", "Could not read prepared audio.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, f)
	if err != nil {
		return sarvamError{step: "upload"}
	}
	req.ContentLength = info.Size()
	req.Header.Set("x-ms-blob-type", "BlockBlob")
	req.Header.Set("Content-Type", "audio/mp4")
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return sarvamError{step: "upload"}
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return sarvamError{step: "upload", status: resp.StatusCode}
	}
	return nil
}

func (p *Provider) getFile(ctx context.Context, source string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, sarvamError{step: "download"}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, sarvamError{step: "download"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, sarvamError{step: "download", status: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

// TranscribeSarvam decodes the parts, encodes the whole recording to one .m4a file on disk and runs one Sarvam job.
func (p *pipeline) TranscribeSarvam(ctx context.Context, cfg SarvamConfig, parts []partFile, progress func()) (Transcript, error) {
	if !p.audio.Available() {
		return Transcript{}, failure("audio_tool_missing", "This server cannot decode audio. Install ffmpeg on the server and try again.")
	}
	pcm, err := os.CreateTemp(p.workDir, "pcm-*.raw")
	if err != nil {
		return Transcript{}, failure("storage", "Could not prepare audio on the server.")
	}
	defer func() { pcm.Close(); os.Remove(pcm.Name()) }()
	for _, part := range parts {
		if err := p.audio.Decode(ctx, part.format, part.path, pcm); err != nil {
			if ctx.Err() != nil {
				return Transcript{}, ctx.Err()
			}
			return Transcript{}, failure("audio_invalid", "The recording could not be read. Upload it again or try another file.")
		}
	}
	info, err := pcm.Stat()
	if err != nil {
		return Transcript{}, failure("storage", "Could not prepare audio on the server.")
	}
	total := info.Size() / 2
	if total < SampleRate/2 {
		return Transcript{}, failure("audio_invalid", "The recording contains no usable audio.")
	}
	if total > int64(MaxDurationSecs)*SampleRate {
		return Transcript{}, failure("too_long", "Recordings longer than 2 hours are not supported. The audio is kept.")
	}
	m4a, err := p.audio.EncodeM4AFile(ctx, pcm.Name(), p.workDir)
	if err != nil {
		if ctx.Err() != nil {
			return Transcript{}, ctx.Err()
		}
		return Transcript{}, failure("audio_invalid", "The audio could not be prepared for the provider.")
	}
	defer os.Remove(m4a)
	seconds := (total + SampleRate - 1) / SampleRate
	segments, lang, err := p.provider.SarvamTranscribe(ctx, cfg, m4a, seconds, progress)
	if err != nil {
		return Transcript{}, err
	}
	locale := "auto"
	if cfg.Language != "" && cfg.Language != "auto" {
		locale = cfg.Language
	}
	if lang != "" && len(lang) <= 35 && localeLabel.MatchString(lang) {
		locale = lang
	}
	return Transcript{
		Provider: "sarvam:" + cfg.Model + ":" + cfg.Mode, Locale: locale, Timing: "exact",
		CreatedAt: p.now().UTC().Format(time.RFC3339), DurationSeconds: round3(float64(total) / SampleRate), Segments: segments,
	}, nil
}
