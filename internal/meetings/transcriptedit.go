package meetings

// Transcript corrections (P4.4). A correction replaces every segment's text and speaker label in one revisioned write:
// renaming, merging and splitting speakers are all label changes. Segment IDs, times and languages never change, so the
// minutes' evidence links stay valid. The provider's original is kept from the first correction and can be restored.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5"
)

type correctionInput struct {
	ExpectedRevision int  `json:"expectedRevision"`
	RestoreOriginal  bool `json:"restoreOriginal"`
	Segments         []struct {
		ID      string `json:"id"`
		Text    string `json:"text"`
		Speaker string `json:"speaker"`
	} `json:"segments"`
}

const maxSpeakerRunes = 40

func (h *Handler) correctTranscript(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in correctionInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	id := strings.ToLower(r.PathValue("id"))
	if !validUUID(id) {
		fail(w, 404, "not_found", "")
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer tx.Rollback(ctx)
	var raw, original []byte
	var revision int
	err = tx.QueryRow(ctx, `SELECT m.transcript, m.transcript_original, m.transcript_revision FROM public.mindmax_meetings m WHERE m.id=$1`+scope+` FOR UPDATE`, id, p.UserID, p.WorkspaceID).Scan(&raw, &original, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if raw == nil {
		fail(w, 409, "no_transcript", "This meeting has no transcript yet.")
		return
	}
	if in.ExpectedRevision != revision {
		fail(w, 409, "conflict", "The transcript was changed elsewhere. Reload it, then make your corrections again.")
		return
	}
	var running bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_meeting_jobs WHERE meeting_id=$1 AND state='running')`, id).Scan(&running); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if running {
		fail(w, 409, "busy", "Minutes are being written from this transcript. Correct it when they are finished.")
		return
	}
	var next []byte
	if in.RestoreOriginal {
		if original == nil || len(in.Segments) > 0 {
			fail(w, 409, "nothing_to_restore", "This transcript has not been corrected.")
			return
		}
		next = original
	} else {
		var t Transcript
		if json.Unmarshal(raw, &t) != nil {
			fail(w, 503, "unavailable", "")
			return
		}
		corrected, ok := applyCorrection(t, in)
		if !ok {
			fail(w, 422, "invalid_correction", "Each line needs text (up to 5,000 characters) and a speaker label of up to 40 characters, for exactly the lines of this transcript.")
			return
		}
		if corrected == nil { // nothing changed
			if m, _, ok := h.meetingOr(w, r, p); ok {
				h.writeMeeting(w, 200, m)
			}
			return
		}
		next = corrected
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_meetings SET transcript_original=CASE WHEN $3 THEN NULL ELSE COALESCE(transcript_original, transcript) END,
		transcript=$2, transcript_revision=transcript_revision+1, updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id, next, in.RestoreOriginal); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if m, _, ok := h.meetingOr(w, r, p); ok {
		h.writeMeeting(w, 200, m)
	}
}

// applyCorrection returns the corrected transcript JSON, nil when nothing changed, or false when the input does not
// match the transcript's lines exactly or breaks a limit.
func applyCorrection(t Transcript, in correctionInput) ([]byte, bool) {
	if len(in.Segments) != len(t.Segments) {
		return nil, false
	}
	changed, total := false, 0
	out := t
	out.Segments = make([]Segment, len(t.Segments))
	for i, s := range t.Segments {
		c := in.Segments[i]
		text, speaker := strings.TrimSpace(c.Text), strings.Join(strings.Fields(c.Speaker), " ")
		n := utf8.RuneCountInString(text)
		if c.ID != s.ID || n == 0 || n > maxSegmentRunes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) ||
			utf8.RuneCountInString(speaker) > maxSpeakerRunes || !utf8.ValidString(speaker) {
			return nil, false
		}
		if total += n; total > maxTranscriptRune {
			return nil, false
		}
		if text != s.Text || speaker != s.Speaker {
			changed = true
		}
		s.Text, s.Speaker = text, speaker
		out.Segments[i] = s
	}
	if !changed {
		return nil, true
	}
	out.EditedAt = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.Marshal(out)
	return raw, err == nil
}
