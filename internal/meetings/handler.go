package meetings

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	pool     *pgxpool.Pool
	store    *Store
	sealer   *Sealer
	audio    Audio
	pipe     *pipeline
	wake     chan struct{}
	uploads  chan struct{}
	provider *Provider
	// sarvamBase and sarvamPoll override Sarvam's address and poll interval (tests only).
	sarvamBase string
	sarvamPoll time.Duration
	// AnthropicBaseURL overrides the Claude API address (tests only).
	AnthropicBaseURL string
}

// New wires the meetings feature. sealer may be nil (provider keys cannot then be
// saved); audio decides whether transcription can run on this server.
func New(pool *pgxpool.Pool, store *Store, sealer *Sealer, audio Audio) *Handler {
	provider := NewProvider()
	return &Handler{
		pool: pool, store: store, sealer: sealer, audio: audio, provider: provider,
		pipe:    &pipeline{audio: audio, provider: provider, workDir: store.work, retryDelay: 2 * time.Second, now: time.Now},
		wake:    make(chan struct{}, 1),
		uploads: make(chan struct{}, 4),
	}
}

// Routes returns one handler for every /api/v1/meetings path. session guards JSON
// routes; fileSession guards the octet-stream chunk upload.
func (h *Handler) Routes(session, fileSession func(http.Handler) http.Handler) http.Handler {
	mux := http.NewServeMux()
	principal := func(f func(http.ResponseWriter, *http.Request, identity.Principal)) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			p, ok := identity.PrincipalFromContext(r.Context())
			if !ok {
				fail(w, 401, "unauthorized", "Sign in to continue.")
				return
			}
			f(w, r, p)
		})
	}
	mux.Handle("GET /api/v1/meetings/settings", session(principal(h.getSettings)))
	mux.Handle("PUT /api/v1/meetings/settings", session(principal(h.putSettings)))
	mux.Handle("POST /api/v1/meetings", session(principal(h.create)))
	mux.Handle("GET /api/v1/meetings", session(principal(h.recent)))
	mux.Handle("POST /api/v1/meetings/{id}/results", session(principal(h.results)))
	mux.Handle("GET /api/v1/meetings/{id}", session(principal(h.get)))
	mux.Handle("GET /api/v1/meetings/{id}/chunks", session(principal(h.chunks)))
	mux.Handle("PUT /api/v1/meetings/{id}/chunks/{part}/{index}", fileSession(principal(h.putChunk)))
	mux.Handle("POST /api/v1/meetings/{id}/finalize", session(principal(h.finalize)))
	mux.Handle("POST /api/v1/meetings/{id}/process", session(principal(h.process)))
	mux.Handle("POST /api/v1/meetings/{id}/minutes", session(principal(h.minutes)))
	mux.Handle("POST /api/v1/meetings/{id}/reserve", session(principal(h.reserveNative)))
	mux.Handle("PUT /api/v1/meetings/{id}/keep-audio", session(principal(h.keepAudio)))
	mux.Handle("POST /api/v1/meetings/{id}/delete-audio", session(principal(h.deleteAudioNow)))
	mux.Handle("DELETE /api/v1/meetings/{id}", session(principal(h.deleteMeeting)))
	mux.Handle("PUT /api/v1/meetings/{id}/transcript", session(principal(h.correctTranscript)))
	mux.HandleFunc("/api/v1/meetings", methodNotAllowed)
	mux.HandleFunc("/api/v1/meetings/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, 404, "not_found", "Not found.")
	})
	return mux
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	fail(w, 405, "method_not_allowed", "Method not allowed.")
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

var defaultMessages = map[string]string{
	"unavailable": "Meetings are unavailable. Try again shortly.",
	"not_found":   "Meeting not found.",
}

func fail(w http.ResponseWriter, status int, code, message string) {
	if message == "" {
		message = defaultMessages[code]
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message, "code": code})
}

// ---- Views ----

type jobView struct {
	Kind         string `json:"kind"`
	State        string `json:"state"`
	Language     string `json:"language"`
	ErrorCode    string `json:"errorCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

type MeetingView struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Source          string     `json:"source"`
	Status          string     `json:"status"`
	Waiting         []string   `json:"waiting"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	AudioBytes      int64      `json:"audioBytes"`
	AudioReady      bool       `json:"audioReady"`
	NoteID          *string    `json:"noteId"`
	MinutesNoteID   *string    `json:"minutesNoteId"`
	DurationSeconds *float64   `json:"durationSeconds"`
	KeepAudio       bool       `json:"keepAudio"`
	AudioDeletedAt  *time.Time `json:"audioDeletedAt"`
	// AudioExpiresAt is when the source audio will be deleted under the workspace's retention; nil when it is kept.
	AudioExpiresAt *time.Time `json:"audioExpiresAt"`
	// P4.4: corrections. TranscriptEdited means the provider's original can be restored; MinutesStale means the
	// minutes were written from an earlier transcript revision.
	TranscriptRevision int         `json:"transcriptRevision"`
	TranscriptEdited   bool        `json:"transcriptEdited"`
	MinutesStale       bool        `json:"minutesStale"`
	Job                *jobView    `json:"job"`
	Transcript         *Transcript `json:"transcript"`
	Minutes            *Minutes    `json:"minutes"`
}

type meetingRow struct {
	MeetingView
	parts         []partInfo
	transcribedAt *time.Time
}

type partInfo struct {
	Part   int    `json:"part"`
	Chunks int    `json:"chunks"`
	Format string `json:"format"`
}

const meetingColumns = `m.id::text,m.title,m.source,m.created_at,m.updated_at,m.audio_bytes,m.duration_seconds,m.parts,m.transcript,m.minutes,m.note_id::text,m.minutes_note_id::text,m.keep_audio,m.audio_deleted_at,m.transcribed_at,m.transcript_revision,m.transcript_original IS NOT NULL,m.minutes IS NOT NULL AND m.minutes_transcript_revision IS DISTINCT FROM m.transcript_revision`

// scope restricts a query to the caller's own meetings with a live membership.
const scope = ` AND m.owner_id=$2 AND m.workspace_id=$3 AND EXISTS(SELECT 1 FROM public.mindmax_memberships s WHERE s.user_id=m.owner_id AND s.workspace_id=m.workspace_id)`

func scanMeeting(row pgx.Row) (m meetingRow, err error) {
	var parts, transcript, minutes []byte
	if err = row.Scan(&m.ID, &m.Title, &m.Source, &m.CreatedAt, &m.UpdatedAt, &m.AudioBytes, &m.DurationSeconds, &parts, &transcript, &minutes, &m.NoteID, &m.MinutesNoteID, &m.KeepAudio, &m.AudioDeletedAt, &m.transcribedAt, &m.TranscriptRevision, &m.TranscriptEdited, &m.MinutesStale); err != nil {
		return
	}
	m.CreatedAt, m.UpdatedAt = m.CreatedAt.UTC(), m.UpdatedAt.UTC()
	if m.AudioDeletedAt != nil {
		t := m.AudioDeletedAt.UTC()
		m.AudioDeletedAt = &t
	}
	if parts != nil {
		if err = json.Unmarshal(parts, &m.parts); err != nil {
			return
		}
		m.AudioReady = true
	}
	if transcript != nil {
		m.Transcript = new(Transcript)
		if err = json.Unmarshal(transcript, m.Transcript); err != nil {
			return
		}
	}
	if minutes != nil {
		m.Minutes = new(Minutes)
		err = json.Unmarshal(minutes, m.Minutes)
	}
	return
}

func (h *Handler) finish(ctx context.Context, m *meetingRow, s settingsRow) error {
	var job jobView
	var code, msg *string
	err := h.pool.QueryRow(ctx, `SELECT kind,state,language,error_code,error_message FROM public.mindmax_meeting_jobs WHERE meeting_id=$1 ORDER BY created_at DESC, id LIMIT 1`, m.ID).
		Scan(&job.Kind, &job.State, &job.Language, &code, &msg)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	case job.State != "done":
		if code != nil {
			job.ErrorCode = *code
		}
		if msg != nil {
			job.ErrorMessage = *msg
		}
		m.Job = &job
	}
	stage := "transcribe"
	if m.Transcript != nil {
		stage = "minutes"
	}
	m.Waiting = s.needs(stage)
	// A Mac recording whose audio was uploaded for the server's provider is an ordinary server meeting from then on.
	onMac := m.Source == "native" && !m.AudioReady
	if m.transcribedAt != nil && m.AudioDeletedAt == nil && !m.KeepAudio && !onMac && s.AudioRetentionDays != nil {
		t := m.transcribedAt.UTC().AddDate(0, 0, int(*s.AudioRetentionDays))
		m.AudioExpiresAt = &t
	}
	if onMac && m.Job == nil {
		// The recording is on the Mac; only its results (or, for the server's provider, its uploaded audio) reach the server.
		// With a transcript here, the server may write the minutes, so what that still needs is reported.
		if m.Transcript == nil {
			m.Waiting = []string{}
		}
		switch {
		case m.Minutes != nil:
			m.Status = "ready"
		case m.Transcript != nil:
			m.Status = "transcript_ready"
		default:
			m.Status = "recording"
		}
		return nil
	}
	switch {
	case !m.AudioReady:
		m.Status = "recording"
	case m.AudioDeletedAt != nil && m.Transcript == nil && (m.Job == nil || m.Job.Kind == "transcribe"):
		m.Status = "audio_deleted"
	case m.Job != nil && m.Job.State == "queued":
		m.Status = "queued"
	case m.Job != nil && m.Job.State == "running" && m.Job.Kind == "transcribe":
		m.Status = "preparing_transcript"
	case m.Job != nil && m.Job.State == "running":
		m.Status = "preparing_minutes"
	case m.Job != nil && m.Job.State == "failed":
		m.Status = "failed"
	case m.Minutes != nil:
		m.Status = "ready"
	case m.Transcript != nil:
		m.Status = "transcript_ready"
	default:
		m.Status = "audio_saved"
	}
	return nil
}

func (h *Handler) loadMeeting(ctx context.Context, p identity.Principal, id string) (meetingRow, settingsRow, error) {
	m, err := scanMeeting(h.pool.QueryRow(ctx, `SELECT `+meetingColumns+` FROM public.mindmax_meetings m WHERE m.id=$1`+scope, id, p.UserID, p.WorkspaceID))
	if err != nil {
		return m, settingsRow{}, err
	}
	s, err := h.loadSettings(ctx, p.WorkspaceID)
	if err != nil {
		return m, s, err
	}
	return m, s, h.finish(ctx, &m, s)
}

func (h *Handler) writeMeeting(w http.ResponseWriter, status int, m meetingRow) {
	reply(w, status, map[string]any{"meeting": m.MeetingView})
}

func (h *Handler) meetingOr(w http.ResponseWriter, r *http.Request, p identity.Principal) (meetingRow, settingsRow, bool) {
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		fail(w, 404, "not_found", "")
		return meetingRow{}, settingsRow{}, false
	}
	m, s, err := h.loadMeeting(r.Context(), p, id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return m, s, false
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return m, s, false
	}
	return m, s, true
}

// ---- Routes ----

// recent lists the caller's latest meetings whose note is not in Trash, newest first (Home, UI refresh 3).
func (h *Handler) recent(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 3
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 20 {
			fail(w, 400, "invalid_limit", "limit must be 1 to 20.")
			return
		}
		limit = n
	}
	rows, err := h.pool.Query(r.Context(), `SELECT m.id::text FROM public.mindmax_meetings m
		WHERE m.owner_id=$1 AND m.workspace_id=$2
		AND EXISTS(SELECT 1 FROM public.mindmax_memberships s WHERE s.user_id=m.owner_id AND s.workspace_id=m.workspace_id)
		AND (m.note_id IS NULL OR EXISTS(SELECT 1 FROM public.mindmax_notes n WHERE n.id=m.note_id AND n.owner_id=m.owner_id AND n.workspace_id=m.workspace_id AND n.deleted_at IS NULL))
		ORDER BY m.created_at DESC, m.id LIMIT $3`, p.UserID, p.WorkspaceID, limit)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			fail(w, 503, "unavailable", "")
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if rows.Err() != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	out := make([]MeetingView, 0, len(ids))
	for _, id := range ids {
		m, _, err := h.loadMeeting(r.Context(), p, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
		out = append(out, m.MeetingView)
	}
	reply(w, 200, map[string]any{"meetings": out})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Source   string `json:"source"`
		NoteID   string `json:"noteId"`
		Timezone string `json:"timezone"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := strings.ToLower(in.ID)
	if !validUUID(id) {
		fail(w, 400, "invalid", "Invalid meeting ID.")
		return
	}
	title := strings.TrimSpace(in.Title)
	if utf8.RuneCountInString(title) > 300 || strings.ContainsAny(title, "\x00\r\n") || (in.Source != "recording" && in.Source != "upload" && in.Source != "native") {
		fail(w, 400, "invalid", "Use a title up to 300 characters.")
		return
	}
	noteID := strings.ToLower(in.NoteID)
	if !validUUID(noteID) {
		fail(w, 400, "invalid", "A meeting belongs to a saved note.")
		return
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil || len(in.Timezone) > 64 {
		fail(w, 400, "invalid", "Unknown time zone.")
		return
	}
	if title == "" {
		title = "Meeting " + time.Now().In(location(in.Timezone)).Format("2006-01-02 15:04")
	}
	tag, err := h.pool.Exec(r.Context(), `INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,timezone) SELECT $1,$2,$3,$4,$5,$6,$7 WHERE EXISTS(SELECT 1 FROM public.mindmax_notes WHERE id=$6 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL) AND EXISTS(SELECT 1 FROM public.mindmax_memberships WHERE user_id=$2 AND workspace_id=$3) ON CONFLICT DO NOTHING`, id, p.UserID, p.WorkspaceID, title, in.Source, noteID, in.Timezone)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	m, _, err := h.loadMeeting(r.Context(), p, id)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		_ = h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM public.mindmax_meetings WHERE id=$1)`, id).Scan(&exists)
		if exists {
			fail(w, 409, "id_in_use", "This meeting ID is already in use.")
		} else {
			fail(w, 404, "note_not_found", "Save the note first, then add a meeting to it.")
		}
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if tag.RowsAffected() == 0 && (m.Title != title || m.Source != in.Source || m.NoteID == nil || *m.NoteID != noteID) {
		fail(w, 409, "id_in_use", "This meeting ID was already used with different details.")
		return
	}
	status := 201
	if tag.RowsAffected() == 0 {
		status = 200
	}
	h.writeMeeting(w, status, m)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if m, _, ok := h.meetingOr(w, r, p); ok {
		h.writeMeeting(w, 200, m)
	}
}

type chunkInfo struct {
	Part   int    `json:"part"`
	Index  int    `json:"index"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (h *Handler) chunkList(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id string) ([]chunkInfo, error) {
	rows, err := q.Query(ctx, `SELECT part,idx,size,sha256 FROM public.mindmax_meeting_chunks WHERE meeting_id=$1 ORDER BY part,idx`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []chunkInfo{}
	for rows.Next() {
		var c chunkInfo
		var sum []byte
		if err := rows.Scan(&c.Part, &c.Index, &c.Size, &sum); err != nil {
			return nil, err
		}
		c.SHA256 = hex.EncodeToString(sum)
		out = append(out, c)
	}
	return out, rows.Err()
}

// chunks lets a client resume: it lists what the server already holds.
func (h *Handler) chunks(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	m, _, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	list, err := h.chunkList(r.Context(), h.pool, m.ID)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 200, map[string]any{"chunks": list, "finalized": m.AudioReady})
}

func (h *Handler) putChunk(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id := strings.ToLower(r.PathValue("id"))
	part, err1 := strconv.Atoi(r.PathValue("part"))
	idx, err2 := strconv.Atoi(r.PathValue("index"))
	if !validUUID(id) || err1 != nil || err2 != nil || part < 0 || part >= maxParts || idx < 0 || idx > maxChunkIndex {
		fail(w, 400, "invalid", "Invalid chunk address.")
		return
	}
	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		fail(w, 429, "busy", "The server is busy. Retry the chunk shortly.")
		return
	}
	var exists bool
	if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM public.mindmax_meetings m WHERE m.id=$1`+scope+`)`, id, p.UserID, p.WorkspaceID).Scan(&exists); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if !exists {
		fail(w, 404, "not_found", "")
		return
	}
	got, err := h.store.receive(r.Body)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	switch {
	case got.size > MaxChunkBytes:
		h.store.discard(got.tmp)
		fail(w, 413, "too_large", "Each chunk may be at most 8 MiB.")
		return
	case got.size == 0:
		h.store.discard(got.tmp)
		fail(w, 400, "invalid", "Empty chunk.")
		return
	}
	if want := r.Header.Get("X-Chunk-SHA256"); want != "" && !strings.EqualFold(want, hex.EncodeToString(got.sum)) {
		h.store.discard(got.tmp)
		fail(w, 422, "checksum", "The chunk arrived damaged. Retry it.")
		return
	}
	code, msg, err := h.commitChunk(r.Context(), id, p, part, idx, got)
	if err != nil {
		h.store.discard(got.tmp)
		fail(w, 503, "unavailable", "")
		return
	}
	if code != "" {
		h.store.discard(got.tmp)
		status := map[string]int{"finalized": 409, "chunk_conflict": 409, "too_large": 413, "not_found": 404}[code]
		fail(w, status, code, msg)
		return
	}
	reply(w, 200, chunkInfo{part, idx, got.size, hex.EncodeToString(got.sum)})
}

func (h *Handler) commitChunk(ctx context.Context, id string, p identity.Principal, part, idx int, got receivedChunk) (code, msg string, err error) {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	var finalized bool
	err = tx.QueryRow(ctx, `SELECT m.parts IS NOT NULL FROM public.mindmax_meetings m WHERE m.id=$1`+scope+` FOR UPDATE OF m`, id, p.UserID, p.WorkspaceID).Scan(&finalized)
	if errors.Is(err, pgx.ErrNoRows) {
		return "not_found", "", nil
	}
	if err != nil {
		return
	}
	var existing []byte
	err = tx.QueryRow(ctx, `SELECT sha256 FROM public.mindmax_meeting_chunks WHERE meeting_id=$1 AND part=$2 AND idx=$3`, id, part, idx).Scan(&existing)
	switch {
	case err == nil:
		// A replay after a lost acknowledgement is fine; different bytes are not.
		if bytes.Equal(existing, got.sum) {
			return "", "", tx.Commit(ctx)
		}
		return "chunk_conflict", "This chunk number already holds different audio.", nil
	case !errors.Is(err, pgx.ErrNoRows):
		return
	}
	if finalized {
		return "finalized", "This recording is already complete.", nil
	}
	var used int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE(sum(size),0) FROM public.mindmax_meeting_chunks WHERE meeting_id=$1`, id).Scan(&used); err != nil {
		return
	}
	if used+got.size > MaxAudioBytes {
		return "too_large", "This recording exceeds the 512 MiB limit.", nil
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_meeting_chunks(meeting_id,part,idx,size,sha256) VALUES($1,$2,$3,$4,$5)`, id, part, idx, got.size, got.sum); err != nil {
		return
	}
	// The row and the file commit together: publish before the commit so a
	// committed row always has its file. A leftover file is overwritten on retry.
	if err = h.store.publish(got.tmp, id, part, idx); err != nil {
		return
	}
	return "", "", tx.Commit(ctx)
}

type finalizeInput struct {
	Parts []struct {
		Part   int `json:"part"`
		Chunks int `json:"chunks"`
	} `json:"parts"`
}

// finalize records that all chunks are uploaded. It verifies none are missing and
// that every part looks like audio, but sends nothing to any provider.
func (h *Handler) finalize(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in finalizeInput
	if !decode(w, r, &in) {
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if len(in.Parts) == 0 || len(in.Parts) > maxParts {
		fail(w, 400, "invalid", "List the uploaded parts.")
		return
	}
	sort.Slice(in.Parts, func(i, j int) bool { return in.Parts[i].Part < in.Parts[j].Part })
	for i, part := range in.Parts {
		if part.Part < 0 || part.Part >= maxParts || part.Chunks < 1 || part.Chunks > maxChunkIndex+1 || (i > 0 && in.Parts[i-1].Part == part.Part) {
			fail(w, 400, "invalid", "Invalid part list.")
			return
		}
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer tx.Rollback(r.Context())
	var finalized bool
	err = tx.QueryRow(r.Context(), `SELECT m.parts IS NOT NULL FROM public.mindmax_meetings m WHERE m.id=$1`+scope+` FOR UPDATE OF m`, id, p.UserID, p.WorkspaceID).Scan(&finalized)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if !finalized {
		list, err := h.chunkList(r.Context(), tx, id)
		if err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
		have := map[[2]int]int64{}
		var total int64
		for _, c := range list {
			have[[2]int{c.Part, c.Index}] = c.Size
			total += c.Size
		}
		want := 0
		var missing []map[string]int
		parts := make([]partInfo, 0, len(in.Parts))
		for _, part := range in.Parts {
			want += part.Chunks
			for i := 0; i < part.Chunks; i++ {
				if _, ok := have[[2]int{part.Part, i}]; !ok && len(missing) < 50 {
					missing = append(missing, map[string]int{"part": part.Part, "index": i})
				}
			}
			parts = append(parts, partInfo{Part: part.Part, Chunks: part.Chunks})
		}
		if len(missing) > 0 || want != len(list) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Some audio chunks are missing. Upload them again.", "code": "chunks_missing", "missing": missing})
			return
		}
		for i := range parts {
			head, err := h.store.head(id, parts[i].Part, 0)
			if err == nil {
				parts[i].Format, err = sniffFormat(head)
			}
			if err != nil {
				fail(w, 422, "unsupported_format", "This audio format is not supported. Use WebM, Ogg, MP4/M4A, WAV, MP3 or FLAC.")
				return
			}
		}
		raw, _ := json.Marshal(parts)
		if _, err = tx.Exec(r.Context(), `UPDATE public.mindmax_meetings SET parts=$2,audio_bytes=$3,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, raw, total); err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	m, _, ok := h.meetingOr(w, r, p)
	if ok {
		h.writeMeeting(w, 200, m)
	}
}

func (h *Handler) enqueue(w http.ResponseWriter, r *http.Request, m meetingRow, kind, language string) bool {
	_, err := h.pool.Exec(r.Context(), `INSERT INTO public.mindmax_meeting_jobs(id,meeting_id,kind,language,state) VALUES($1,$2,$3,$4,'queued') ON CONFLICT DO NOTHING`, newUUID(), m.ID, kind, language)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return false
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
	return true
}

// process queues transcription once the audio is saved and the settings allow it.
func (h *Handler) process(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	m, _, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	switch {
	case !m.AudioReady:
		fail(w, 409, "audio_not_ready", "Finish uploading the audio first.")
		return
	case m.AudioDeletedAt != nil:
		fail(w, 409, "audio_deleted", "This meeting's audio was deleted, so it cannot be transcribed again.")
		return
	case m.Transcript != nil:
		fail(w, 409, "already_transcribed", "This meeting already has a transcript.")
		return
	}
	if len(m.Waiting) > 0 {
		h.settingsRequired(w, m.Waiting)
		return
	}
	if !h.audio.Available() {
		fail(w, 503, "audio_tool_missing", "This server cannot decode audio. Install ffmpeg on the server first.")
		return
	}
	if !h.enqueue(w, r, m, "transcribe", "en") {
		return
	}
	m, _, ok = h.meetingOr(w, r, p)
	if ok {
		h.writeMeeting(w, 202, m)
	}
}

func (h *Handler) settingsRequired(w http.ResponseWriter, waiting []string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(409)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": "AI settings do not yet allow this. Open AI settings to review what is missing.", "code": "settings_required", "waiting": waiting})
}

// minutes queues (re)generation of the minutes for the stored transcript.
func (h *Handler) minutes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Language string `json:"language"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Language == "" {
		in.Language = "en"
	}
	if _, ok := OutputLanguages[in.Language]; !ok {
		fail(w, 400, "invalid", "Choose English, Hindi or Hinglish.")
		return
	}
	m, _, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	if m.Transcript == nil {
		fail(w, 409, "no_transcript", "Prepare the transcript first.")
		return
	}
	if len(m.Waiting) > 0 {
		h.settingsRequired(w, m.Waiting)
		return
	}
	if transcriptLength(m.Transcript.Segments) > maxLongTranscriptLen {
		fail(w, 422, "transcript_too_long", "This transcript is too long to summarize (more than about 500,000 characters).")
		return
	}
	if !h.enqueue(w, r, m, "minutes", in.Language) {
		return
	}
	m, _, ok = h.meetingOr(w, r, p)
	if ok {
		h.writeMeeting(w, 202, m)
	}
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f'):
			return false
		}
	}
	return true
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
