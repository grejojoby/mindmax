package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

const (
	leaseFor    = 10 * time.Minute
	maxAttempts = 3
)

// Run processes durable jobs one at a time until ctx ends. A job interrupted by a
// crash keeps its row, and is picked up again when its lease expires.
func (h *Handler) Run(ctx context.Context) {
	for {
		for h.runOne(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		case <-time.After(3 * time.Second):
		}
	}
}

type job struct {
	id, meeting, kind, language string
}

func (h *Handler) runOne(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	_, _ = h.pool.Exec(ctx, `UPDATE mindmax_meeting_jobs SET state='failed',error_code='interrupted',error_message='Processing was interrupted repeatedly. The audio is kept; try again.',updated_at=mm_now() WHERE state='running' AND lease_until<$2 AND attempts>=$1`, maxAttempts, database.TS(time.Now()))
	var j job
	now := time.Now()
	// One write transaction claims the job: under the single writer no other claimer can interleave.
	err := h.pool.Write(ctx, func(tx *database.Tx) error {
		return tx.QueryRow(ctx, `UPDATE mindmax_meeting_jobs SET state='running',attempts=attempts+1,lease_until=$1,updated_at=mm_now()
		WHERE id=(SELECT id FROM mindmax_meeting_jobs WHERE state='queued' OR (state='running' AND lease_until<$2) ORDER BY created_at LIMIT 1)
		RETURNING id,meeting_id,kind,language`, database.TS(now.Add(leaseFor)), database.TS(now)).Scan(&j.id, &j.meeting, &j.kind, &j.language)
	})
	if err != nil {
		return false
	}
	err = h.execute(ctx, j)
	if err == nil {
		return true
	}
	// Shutdown: hand the job back so the next start continues immediately.
	if ctx.Err() != nil {
		bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = h.pool.Exec(bg, `UPDATE mindmax_meeting_jobs SET state='queued',attempts=max(attempts-1,0),updated_at=mm_now() WHERE id=$1`, j.id)
		return false
	}
	code, msg := "internal", "Processing failed unexpectedly. The audio is kept; try again."
	var je *jobError
	if errors.As(err, &je) {
		code, msg = je.code, je.message
	}
	_, _ = h.pool.Exec(ctx, `UPDATE mindmax_meeting_jobs SET state='failed',error_code=$2,error_message=$3,lease_until=NULL,updated_at=mm_now() WHERE id=$1`, j.id, code, msg)
	return true
}

func (h *Handler) extendLease(ctx context.Context, id string) {
	_, _ = h.pool.Exec(ctx, `UPDATE mindmax_meeting_jobs SET lease_until=$2 WHERE id=$1 AND state='running'`, id, database.TS(time.Now().Add(leaseFor)))
}

// providerFor re-checks the settings at the moment of sending: a consent turned off
// after queueing stops the job instead of sending anyway.
func (h *Handler) providerFor(ctx context.Context, workspace, stage string) (ProviderConfig, error) {
	s, err := h.loadSettings(ctx, workspace)
	if err != nil {
		return ProviderConfig{}, err
	}
	if need := s.needs(stage); len(need) > 0 {
		for _, n := range need {
			if n == "audio_consent" || n == "text_consent" {
				return ProviderConfig{}, failure("consent_required", "Permission to send this to the provider is turned off in AI settings. Nothing was sent.")
			}
		}
		return ProviderConfig{}, failure("not_configured", "AI settings are incomplete. Nothing was sent.")
	}
	if stage == "minutes" && s.TextProvider == "anthropic" {
		cfg, err := h.textConfig(s, workspace)
		cfg.Language = s.Language
		return cfg, err
	}
	if h.sealer == nil {
		return ProviderConfig{}, failure("not_configured", "The server has no encryption secret to read the provider key. Set MINDMAX_SECRET_KEY.")
	}
	key, err := h.sealer.Open(s.KeyCiphertext, []byte(workspace))
	if err != nil {
		return ProviderConfig{}, failure("not_configured", "The saved provider key cannot be read. Save it again in AI settings.")
	}
	meter := dbMeter{pool: h.pool, workspace: workspace, budgets: map[string]*int64{"audio": s.budget("audio"), "text": s.budget("text"), "embedding": s.budget("embedding")}}
	cfg := ProviderConfig{BaseURL: s.BaseURL, Key: string(key), Model: s.TranscriptionModel, Language: s.Language, Meter: meter}
	if stage == "minutes" {
		cfg.Model = s.SummaryModel
	}
	return cfg, nil
}

// sarvamFor returns the Sarvam configuration when the workspace transcribes with Sarvam, nil otherwise. Like
// providerFor it re-reads the settings when the job runs.
func (h *Handler) sarvamFor(ctx context.Context, workspace string) (*SarvamConfig, error) {
	s, err := h.loadSettings(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if s.SpeechProvider != "sarvam" {
		return nil, nil
	}
	if !s.ConsentAudio {
		return nil, failure("consent_required", "Permission to send audio to the speech provider is turned off in AI settings. Nothing was sent.")
	}
	if len(s.SarvamKeyCiphertext) == 0 || h.sealer == nil {
		return nil, failure("not_configured", "Save a Sarvam API key in AI settings. Nothing was sent.")
	}
	key, err := h.sealer.Open(s.SarvamKeyCiphertext, sarvamKeyAAD(workspace))
	if err != nil {
		return nil, failure("not_configured", "The saved Sarvam key cannot be read. Save it again in AI settings.")
	}
	base := h.sarvamBase
	if base == "" {
		base = DefaultSarvamBaseURL
	}
	meter := dbMeter{pool: h.pool, workspace: workspace, budgets: map[string]*int64{"audio": s.budget("audio")}}
	return &SarvamConfig{BaseURL: base, Key: string(key), Model: s.SarvamModel, Mode: s.SarvamMode, Language: s.Language, Meter: meter, PollEvery: h.sarvamPoll}, nil
}

func (h *Handler) execute(ctx context.Context, j job) error {
	var workspace string
	var partsRaw, transcriptRaw []byte
	err := h.pool.QueryRow(ctx, `SELECT workspace_id,parts,transcript FROM mindmax_meetings WHERE id=$1`, j.meeting).Scan(&workspace, &partsRaw, &transcriptRaw)
	if errors.Is(err, database.ErrNoRows) {
		return failure("not_found", "The meeting no longer exists.")
	}
	if err != nil {
		return err
	}
	if j.kind == "minutes" {
		return h.executeMinutes(ctx, j, workspace, transcriptRaw)
	}
	sarvam, err := h.sarvamFor(ctx, workspace)
	if err != nil {
		return err
	}
	var cfg ProviderConfig
	if sarvam == nil {
		if cfg, err = h.providerFor(ctx, workspace, "transcribe"); err != nil {
			return err
		}
	}
	var parts []partInfo
	if json.Unmarshal(partsRaw, &parts) != nil || len(parts) == 0 {
		return failure("audio_invalid", "The recording is not complete.")
	}
	var files []partFile
	defer func() {
		for _, f := range files {
			os.Remove(f.path)
		}
	}()
	for _, part := range parts {
		path, err := h.store.concat(j.meeting, part.Part, part.Chunks)
		if err != nil {
			return failure("storage", "The saved audio could not be read from the server.")
		}
		files = append(files, partFile{part.Format, path})
	}
	keepAlive := func() { h.extendLease(ctx, j.id) }
	var transcript Transcript
	if sarvam != nil {
		transcript, err = h.pipe.TranscribeSarvam(ctx, *sarvam, files, keepAlive)
	} else {
		transcript, err = h.pipe.Transcribe(ctx, cfg, files, keepAlive)
	}
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(transcript)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(ctx, `UPDATE mindmax_meetings SET transcript=$2,duration_seconds=$3,minutes=NULL,transcript_revision=0,transcript_original=NULL,minutes_transcript_revision=NULL,transcribed_at=mm_now(),updated_at=mm_now() WHERE id=$1`, j.meeting, string(raw), transcript.DurationSeconds); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_meeting_jobs SET state='done',error_code=NULL,error_message=NULL,lease_until=NULL,updated_at=mm_now() WHERE id=$1`, j.id); err != nil {
		return err
	}
	if err = h.publishNote(ctx, tx, j.meeting); err != nil {
		return failure("note_failed", "The transcript was ready but the minutes note could not be created. The audio is kept; try again.")
	}
	// Minutes follow automatically only when text permission and a summary model are set.
	if s, err := h.loadSettings(ctx, workspace); err == nil && len(s.needs("minutes")) == 0 {
		if _, err = tx.Exec(ctx, `INSERT INTO mindmax_meeting_jobs(id,meeting_id,kind,language,state) VALUES($1,$2,'minutes','en','queued')`, newUUID(), j.meeting); err != nil {
			return err
		}
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
	return tx.Commit()
}

func (h *Handler) executeMinutes(ctx context.Context, j job, workspace string, transcriptRaw []byte) error {
	var transcript Transcript
	if transcriptRaw == nil || json.Unmarshal(transcriptRaw, &transcript) != nil {
		return failure("no_transcript", "There is no transcript to summarize.")
	}
	cfg, err := h.providerFor(ctx, workspace, "minutes")
	if err != nil {
		return err
	}
	var created database.Time
	var timezone string
	if err := h.pool.QueryRow(ctx, `SELECT created_at, timezone FROM mindmax_meetings WHERE id=$1`, j.meeting).Scan(&created, &timezone); err != nil {
		return err
	}
	minutes, err := h.pipe.Minutes(ctx, cfg, j.language, MeetingDate(created.Time, timezone), transcript.Segments, func() { h.extendLease(ctx, j.id) })
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(minutes)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only the transcript the minutes were written from may receive them.
	tag, err := tx.Exec(ctx, `UPDATE mindmax_meetings SET minutes=$2,minutes_transcript_revision=transcript_revision,updated_at=mm_now() WHERE id=$1 AND transcript=$3`, j.meeting, string(raw), string(transcriptRaw))
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return failure("transcript_changed", "The transcript changed while the summary was written. Try again.")
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_meeting_jobs SET state='done',error_code=NULL,error_message=NULL,lease_until=NULL,updated_at=mm_now() WHERE id=$1`, j.id); err != nil {
		return err
	}
	if err = h.publishNote(ctx, tx, j.meeting); err != nil {
		return failure("note_failed", "The minutes were written but the note could not be updated. Try again.")
	}
	return tx.Commit()
}
