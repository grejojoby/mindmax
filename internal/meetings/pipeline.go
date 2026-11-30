package meetings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// jobError is a failure with a stable code the UI maps to guidance.
type jobError struct{ code, message string }

func (e *jobError) Error() string        { return e.message }
func failure(code, message string) error { return &jobError{code, message} }

type pipeline struct {
	audio    Audio
	provider *Provider
	workDir  string
	// retryDelay is the wait before a retry of a failed slice; tests set it to zero.
	retryDelay time.Duration
	now        func() time.Time
}

// Transcribe decodes the parts, slices at quiet points, sends each slice in order
// and builds estimated-time sentence segments. Nothing is returned for a partial
// transcript: any slice failing after its retries fails the whole call.
// progress is called before each slice so a lease can be extended.
func (p *pipeline) Transcribe(ctx context.Context, cfg ProviderConfig, parts []partFile, progress func()) (Transcript, error) {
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
	target := sliceTargetSecs
	if IsSarvamModel(cfg.Model) {
		target = SarvamSliceSecs
	}
	slices, err := planSlicesOf(pcm, total, target)
	if err != nil {
		return Transcript{}, failure("audio_invalid", "The recording could not be read.")
	}
	var segments []Segment
	next := 0
	for _, sl := range slices {
		progress()
		buf := make([]byte, (sl.end-sl.start)*2)
		if _, err := pcm.ReadAt(buf, sl.start*2); err != nil && !errors.Is(err, io.EOF) {
			return Transcript{}, failure("storage", "Could not read prepared audio.")
		}
		m4a, err := p.audio.EncodeM4A(ctx, buf, p.workDir)
		if err != nil {
			if ctx.Err() != nil {
				return Transcript{}, ctx.Err()
			}
			return Transcript{}, failure("audio_invalid", "The audio could not be prepared for the provider.")
		}
		text, err := p.sendSlice(ctx, cfg, m4a, int64((sl.end-sl.start+SampleRate-1)/SampleRate))
		if err != nil {
			return Transcript{}, err
		}
		segments = append(segments, segmentsFor(text, float64(sl.start)/SampleRate, float64(sl.end)/SampleRate, &next)...)
	}
	if len(segments) == 0 {
		return Transcript{}, failure("no_speech", "No speech was recognized. The audio is kept.")
	}
	locale := cfg.Language
	if locale == "" {
		locale = "auto"
	}
	return Transcript{
		Provider: "fastrouter:" + cfg.Model, Locale: locale, Timing: timingEstimated,
		CreatedAt: p.now().UTC().Format(time.RFC3339), DurationSeconds: round3(float64(total) / SampleRate), Segments: segments,
	}, nil
}

// sendSlice tries a slice up to three times (two retries), as the contract says.
func (p *pipeline) sendSlice(ctx context.Context, cfg ProviderConfig, m4a []byte, seconds int64) (string, error) {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 && p.retryDelay > 0 {
			select {
			case <-time.After(p.retryDelay):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		// Every attempt sends the audio again, so every attempt is reserved.
		if err := cfg.reserve(ctx, "audio", seconds); err != nil {
			return "", err
		}
		callCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		text, err := p.provider.Transcribe(callCtx, cfg, m4a)
		cancel()
		if err == nil {
			return text, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		last = err
	}
	return "", failure("provider_error", providerMessage(last, "transcription"))
}

func providerMessage(err error, what string) string {
	var pe providerError
	if errors.As(err, &pe) && pe.status != 0 {
		return fmt.Sprintf("The provider rejected the %s request (HTTP %d). Check the key, model and address in AI settings. The audio is kept.", what, pe.status)
	}
	return fmt.Sprintf("Could not reach the provider for %s. Check the address in AI settings and try again. The audio is kept.", what)
}

// Minutes asks the summary model and validates the answer against the transcript. A transcript longer than one
// request allows is summarised per window and then merged (P4.5). progress is called before each request so a job
// lease can be extended.
func (p *pipeline) Minutes(ctx context.Context, cfg ProviderConfig, language, meetingDate string, segments []Segment, progress func()) (Minutes, error) {
	length := transcriptLength(segments)
	if length > maxLongTranscriptLen {
		return Minutes{}, failure("transcript_too_long", "This transcript is too long to summarize (more than about 500,000 characters).")
	}
	if length <= maxTranscriptLen {
		progress()
		return p.minutesOnce(ctx, cfg, language, meetingDate, segments)
	}
	var parts []Minutes
	evidence := map[string]bool{}
	for _, w := range windows(segments, windowLen) {
		progress()
		m, err := p.minutesOnce(ctx, cfg, language, meetingDate, w)
		if err != nil {
			return Minutes{}, err
		}
		for _, ids := range evidenceLists(m) {
			for _, id := range ids {
				evidence[id] = true
			}
		}
		parts = append(parts, m)
	}
	progress()
	// The merge may cite only lines the parts cited, so it cannot introduce new evidence.
	var cited []Segment
	for _, s := range segments {
		if evidence[s.ID] {
			cited = append(cited, s)
		}
	}
	system, user := mergeMessages(language, parts)
	return p.ask(ctx, cfg, language, system, user, cited)
}

func evidenceLists(m Minutes) [][]string {
	var out [][]string
	for _, s := range m.Summary {
		out = append(out, s.Evidence)
	}
	for _, a := range m.ActionItems {
		out = append(out, a.Evidence)
	}
	for _, c := range m.Conclusions {
		out = append(out, c.Evidence)
	}
	return out
}

// minutesOnce sends one minutes request for segments that fit in one request.
func (p *pipeline) minutesOnce(ctx context.Context, cfg ProviderConfig, language, meetingDate string, segments []Segment) (Minutes, error) {
	system, user := minutesMessages(language, segments, meetingDate)
	return p.ask(ctx, cfg, language, system, user, segments)
}

// ask reserves one text request, sends it, and validates the answer's evidence against valid.
func (p *pipeline) ask(ctx context.Context, cfg ProviderConfig, language, system, user string, valid []Segment) (Minutes, error) {
	if err := cfg.reserve(ctx, "text", 1); err != nil {
		return Minutes{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	raw, err := p.provider.Chat(callCtx, cfg, system, user)
	if err != nil {
		if ctx.Err() != nil {
			return Minutes{}, ctx.Err()
		}
		if errors.Is(err, errBadOutput) {
			return Minutes{}, failure("bad_output", "The summary model returned an unreadable answer. The transcript is unchanged; try again.")
		}
		return Minutes{}, failure("provider_error", providerMessage(err, "minutes"))
	}
	m, err := parseMinutes(raw, valid)
	if err != nil {
		return Minutes{}, failure("bad_output", "The summary was rejected because it was malformed or cited transcript lines that do not exist. The transcript is unchanged; try again.")
	}
	m.Provider = "fastrouter:" + cfg.Model
	m.Language = language
	m.CreatedAt = p.now().UTC().Format(time.RFC3339)
	return m, nil
}

type partFile struct{ format, path string }
