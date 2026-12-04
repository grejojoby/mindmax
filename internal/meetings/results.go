package meetings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5"
)

var (
	providerLabel = regexp.MustCompile(`^(apple-[a-z0-9.-]+|fastrouter:[A-Za-z0-9._/:-]+)$`)
	segmentID     = regexp.MustCompile(`^s\d{4,}$`)
	localeLabel   = regexp.MustCompile(`^(auto|[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3})$`)
	languageCodes = map[string]string{"English": "en", "Hindi": "hi", "Hinglish": "hinglish"}
)

const (
	maxResultSegments = 20000
	maxSegmentRunes   = 5000
	maxTranscriptRune = 500000
	maxMinutesItems   = 500
)

type resultsInput struct {
	Transcript *struct {
		Provider string    `json:"provider"`
		Locale   string    `json:"locale"`
		Timing   string    `json:"timing"`
		Segments []Segment `json:"segments"`
	} `json:"transcript"`
	Minutes *struct {
		Provider       string         `json:"provider"`
		OutputLanguage string         `json:"outputLanguage"`
		Summary        []SummaryPoint `json:"summary"`
		ActionItems    []ActionItem   `json:"actionItems"`
		Conclusions    []Conclusion   `json:"conclusions"`
	} `json:"minutes"`
}

var errResults = errors.New("invalid results")

func (in resultsInput) validate(now time.Time) (Transcript, *Minutes, error) {
	t := in.Transcript
	if t == nil || !providerLabel.MatchString(t.Provider) || len(t.Provider) > 100 || !localeLabel.MatchString(t.Locale) || (t.Timing != "exact" && t.Timing != timingEstimated) || len(t.Segments) == 0 || len(t.Segments) > maxResultSegments {
		return Transcript{}, nil, errResults
	}
	seen := map[string]bool{}
	total := 0
	prev := 0.0
	segs := make([]Segment, 0, len(t.Segments))
	for _, s := range t.Segments {
		text := strings.TrimSpace(s.Text)
		n := utf8.RuneCountInString(text)
		if !segmentID.MatchString(s.ID) || seen[s.ID] || math.IsNaN(s.Start) || math.IsInf(s.Start, 0) || math.IsNaN(s.End) || math.IsInf(s.End, 0) ||
			s.Start < 0 || s.End < s.Start || s.Start < prev || s.End > MaxDurationSecs*2 || n == 0 || n > maxSegmentRunes || strings.ContainsRune(text, 0) || !utf8.ValidString(text) {
			return Transcript{}, nil, errResults
		}
		if s.Language != nil && (len(*s.Language) > 35 || !localeLabel.MatchString(*s.Language)) {
			return Transcript{}, nil, errResults
		}
		speaker := strings.TrimSpace(s.Speaker)
		if utf8.RuneCountInString(speaker) > 40 || strings.ContainsAny(speaker, "\x00\r\n") || !utf8.ValidString(speaker) {
			return Transcript{}, nil, errResults
		}
		if total += n; total > maxTranscriptRune {
			return Transcript{}, nil, errResults
		}
		seen[s.ID], prev = true, s.Start
		segs = append(segs, Segment{ID: s.ID, Start: round3(s.Start), End: round3(s.End), Text: text, Language: s.Language, Speaker: speaker})
	}
	out := Transcript{Provider: t.Provider, Locale: t.Locale, Timing: t.Timing, CreatedAt: now.UTC().Format(time.RFC3339), DurationSeconds: segs[len(segs)-1].End, Segments: segs}
	if in.Minutes == nil {
		return out, nil, nil
	}
	m := in.Minutes
	code, ok := languageCodes[m.OutputLanguage]
	if !ok || !providerLabel.MatchString(m.Provider) || len(m.Provider) > 100 || len(m.Summary) > maxMinutesItems || len(m.ActionItems) > maxMinutesItems || len(m.Conclusions) > maxMinutesItems {
		return Transcript{}, nil, errResults
	}
	mins := Minutes{Provider: m.Provider, Language: code, CreatedAt: out.CreatedAt, Summary: m.Summary, ActionItems: m.ActionItems, Conclusions: m.Conclusions}
	for _, text := range collectTexts(mins) {
		if utf8.RuneCountInString(text) > maxSegmentRunes || strings.ContainsRune(text, 0) || !utf8.ValidString(text) {
			return Transcript{}, nil, errResults
		}
	}
	if err := validateMinutes(&mins, segs); err != nil {
		return Transcript{}, nil, errResults
	}
	if mins.Summary == nil {
		mins.Summary = []SummaryPoint{}
	}
	if mins.ActionItems == nil {
		mins.ActionItems = []ActionItem{}
	}
	if mins.Conclusions == nil {
		mins.Conclusions = []Conclusion{}
	}
	return out, &mins, nil
}

func collectTexts(m Minutes) []string {
	var out []string
	for _, p := range m.Summary {
		out = append(out, p.Text)
	}
	for _, a := range m.ActionItems {
		out = append(out, a.Task)
		if a.Owner != nil {
			out = append(out, *a.Owner)
		}
		if a.Deadline != nil {
			out = append(out, *a.Deadline)
		}
	}
	for _, c := range m.Conclusions {
		out = append(out, c.Text)
	}
	return out
}

// results accepts a transcript and minutes produced on the Mac. The audio never
// reaches the server in this mode. The same payload again changes nothing; a
// different one replaces the results under the note regeneration rule.
func (h *Handler) results(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, notes.MaxContentBytes))
	if err != nil {
		fail(w, 413, "too_large", "The results are too large.")
		return
	}
	var in resultsInput
	if json.NewDecoder(bytes.NewReader(raw)).Decode(&in) != nil {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	transcript, minutes, err := in.validate(time.Now())
	if err != nil {
		fail(w, 422, "invalid_results", "The transcript or minutes were rejected: they are malformed or cite transcript lines that do not exist.")
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		fail(w, 404, "not_found", "")
		return
	}
	// Identity of the payload ignores the server-assigned creation time.
	stamp := transcript.CreatedAt
	transcript.CreatedAt = ""
	var mins Minutes
	if minutes != nil {
		mins = *minutes
		mins.CreatedAt = ""
	}
	canon, _ := json.Marshal([]any{transcript, mins, minutes != nil})
	hash := sha256.Sum256(canon)
	transcript.CreatedAt = stamp
	if minutes != nil {
		minutes.CreatedAt = stamp
	}

	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer tx.Rollback(r.Context())
	var source string
	var previous []byte
	err = tx.QueryRow(r.Context(), `SELECT m.source,m.results_hash FROM public.mindmax_meetings m WHERE m.id=$1`+scope+` FOR UPDATE OF m`, id, p.UserID, p.WorkspaceID).Scan(&source, &previous)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if source != "native" {
		fail(w, 409, "not_native", "Only a meeting recorded in the Mac app accepts delivered results.")
		return
	}
	if bytes.Equal(previous, hash[:]) {
		m, _, ok := h.meetingOr(w, r, p)
		if ok {
			h.writeMeeting(w, 200, m)
		}
		return
	}
	tj, _ := json.Marshal(transcript)
	var mj any
	if minutes != nil {
		b, _ := json.Marshal(minutes)
		mj = b
	}
	if _, err = tx.Exec(r.Context(), `UPDATE public.mindmax_meetings SET transcript=$2,minutes=$3,duration_seconds=$4,results_hash=$5,transcribed_at=COALESCE(transcribed_at,CURRENT_TIMESTAMP),transcript_revision=0,transcript_original=NULL,minutes_transcript_revision=CASE WHEN $3::jsonb IS NULL THEN NULL ELSE 0 END,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, tj, mj, transcript.DurationSeconds, hash[:]); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if err = h.publishNote(r.Context(), tx, id); err != nil {
		fail(w, 503, "note_failed", "The results were valid but the minutes note could not be created. Try again.")
		return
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

// publishNote creates or refreshes the meeting's minutes note inside tx. The meeting
// row must already hold the transcript (and minutes, when written). A note the
// person has edited since it was generated is never overwritten: a sibling is
// created instead.
func (h *Handler) publishNote(ctx context.Context, tx pgx.Tx, meetingID string) error {
	var owner, workspace, title, tz string
	var noteID, minutesID *string
	var revision *int64
	var stored []byte
	var created time.Time
	var tRaw, mRaw []byte
	var duration *float64
	err := tx.QueryRow(ctx, `SELECT owner_id,workspace_id,title,timezone,note_id::text,minutes_note_id::text,minutes_note_revision,minutes_note_fingerprint,created_at,transcript,minutes,duration_seconds FROM public.mindmax_meetings WHERE id=$1 FOR UPDATE`, meetingID).
		Scan(&owner, &workspace, &title, &tz, &noteID, &minutesID, &revision, &stored, &created, &tRaw, &mRaw, &duration)
	if err != nil {
		return err
	}
	var t Transcript
	if tRaw == nil || json.Unmarshal(tRaw, &t) != nil {
		return errors.New("no transcript")
	}
	var m *Minutes
	if mRaw != nil {
		m = new(Minutes)
		if err := json.Unmarshal(mRaw, m); err != nil {
			return err
		}
	}
	d := 0.0
	if duration != nil {
		d = *duration
	}
	meta := noteMeta{Title: title, Created: created, Timezone: tz}
	noteTitle, content, err := buildMinutesNote(meta, t, m, d)
	if err != nil {
		return err
	}
	parent := ""
	if noteID != nil {
		parent = *noteID
	}
	fingerprint := noteFingerprint(noteTitle, content)
	if minutesID != nil && revision != nil {
		expected, body := *revision, content
		if stored != nil {
			// Same lock order as ReplaceIfRevision: member, then note.
			var member string
			if err := tx.QueryRow(ctx, `SELECT user_id FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2 FOR UPDATE`, owner, workspace).Scan(&member); err != nil {
				return err
			}
			var curTitle string
			var curRevision int64
			var curBody []byte
			err := tx.QueryRow(ctx, `SELECT title,revision,content FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL FOR UPDATE`, *minutesID, owner, workspace).Scan(&curTitle, &curRevision, &curBody)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			// Only task-item state differs from what was generated: still unedited. The replace below is
			// checked against this revision under the row lock taken above.
			if err == nil && curRevision != expected && bytes.Equal(noteFingerprint(curTitle, curBody), stored) {
				if carried, cerr := carryTaskState(content, curBody); cerr == nil {
					expected, body = curRevision, carried
				}
			}
		}
		newRevision, ok, err := notes.ReplaceIfRevision(ctx, tx, owner, workspace, *minutesID, expected, noteTitle, body)
		if err != nil {
			return err
		}
		if ok {
			_, err = tx.Exec(ctx, `UPDATE public.mindmax_meetings SET minutes_note_revision=$2,minutes_note_fingerprint=$3 WHERE id=$1`, meetingID, newRevision, fingerprint)
			return err
		}
		noteTitle = truncate(strings.TrimSuffix(noteTitle, "")+fmt.Sprintf(" (regenerated %s)", time.Now().In(location(tz)).Format("2006-01-02 15:04")), 300)
	}
	fingerprint = noteFingerprint(noteTitle, content) // the sibling's title carries the "(regenerated …)" suffix
	newID, newRevision, err := notes.CreateChild(ctx, tx, owner, workspace, parent, noteTitle, content)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE public.mindmax_meetings SET minutes_note_id=$2,minutes_note_revision=$3,minutes_note_fingerprint=$4 WHERE id=$1`, meetingID, newID, newRevision, fingerprint)
	return err
}
