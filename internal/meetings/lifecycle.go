package meetings

// Meeting lifecycle (P4.8): source audio expires a workspace-wide number of days after a successful transcript, a
// meeting can keep its audio or delete it at once, and a whole meeting can be deleted. Rows change first, in one
// transaction; audio files are removed after the commit, and files left behind by a crash are removed when the
// server starts (SweepOrphanAudio).

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5"
)

// DefaultAudioRetentionDays applies to workspaces that never saved AI settings.
const DefaultAudioRetentionDays = 30

var errAudioBusy = errors.New("meeting audio is being processed")

// RunLifecycle deletes expired meeting audio and orphaned audio files when it starts and then every hour, until ctx
// ends.
func (h *Handler) RunLifecycle(ctx context.Context) {
	for {
		_, _ = h.ExpireAudio(ctx, time.Now())
		_, _ = h.SweepOrphanAudio(ctx, time.Now().Add(-time.Hour))
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

// expiryCondition selects meetings whose source audio has outlived the workspace's retention at $1. It never
// selects a meeting that is being processed or whose latest transcription failed: that audio may still be needed.
var expiryCondition = `m.audio_deleted_at IS NULL AND m.transcribed_at IS NOT NULL AND NOT m.keep_audio AND (m.source<>'native' OR m.parts IS NOT NULL)
	AND EXISTS(SELECT 1 FROM (SELECT CASE WHEN s.workspace_id IS NULL THEN ` + strconv.Itoa(DefaultAudioRetentionDays) + ` ELSE s.audio_retention_days END AS days
		FROM (SELECT 1) one LEFT JOIN public.mindmax_meeting_settings s ON s.workspace_id=m.workspace_id) r
		WHERE r.days IS NOT NULL AND m.transcribed_at + make_interval(days => r.days) <= $1)
	AND NOT EXISTS(SELECT 1 FROM public.mindmax_meeting_jobs j WHERE j.meeting_id=m.id AND j.state IN ('queued','running'))
	AND NOT EXISTS(SELECT 1 FROM (SELECT kind,state FROM public.mindmax_meeting_jobs j WHERE j.meeting_id=m.id ORDER BY created_at DESC, id LIMIT 1) last
		WHERE last.kind='transcribe' AND last.state='failed')`

// ExpireAudio deletes the source audio of every meeting past its retention at now. It returns how many it deleted.
func (h *Handler) ExpireAudio(ctx context.Context, now time.Time) (int, error) {
	rows, err := h.pool.Query(ctx, `SELECT m.id::text FROM public.mindmax_meetings m WHERE `+expiryCondition+` ORDER BY m.transcribed_at LIMIT 500`, now)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		ok, err := h.deleteAudio(ctx, id, `AND `+expiryCondition, now)
		if err != nil && !errors.Is(err, errAudioBusy) {
			return done, err
		}
		if ok {
			done++
		}
	}
	return done, nil
}

type chunkKey struct{ part, idx int }

// deleteAudio removes one meeting's source audio. extra narrows the row check (with $1 bound to arg) so that the
// decision is re-made under the row lock. It reports whether audio was deleted.
func (h *Handler) deleteAudio(ctx context.Context, id, extra string, arg any) (bool, error) {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var locked string
	err = tx.QueryRow(ctx, `SELECT m.id::text FROM public.mindmax_meetings m WHERE m.id=$2::uuid AND m.audio_deleted_at IS NULL `+extra+` FOR UPDATE`, arg, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_meeting_jobs WHERE meeting_id=$1 AND state IN ('queued','running'))`, id).Scan(&active); err != nil {
		return false, err
	}
	if active {
		return false, errAudioBusy
	}
	keys, err := chunkKeys(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_meeting_chunks WHERE meeting_id=$1`, id); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_meetings SET audio_deleted_at=CURRENT_TIMESTAMP,audio_bytes=0,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, id); err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	h.store.removeChunks(id, keys)
	return true, nil
}

func chunkKeys(ctx context.Context, tx pgx.Tx, id string) ([]chunkKey, error) {
	rows, err := tx.Query(ctx, `SELECT part,idx FROM public.mindmax_meeting_chunks WHERE meeting_id=$1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []chunkKey
	for rows.Next() {
		var k chunkKey
		if err := rows.Scan(&k.part, &k.idx); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (s *Store) removeChunks(meeting string, keys []chunkKey) {
	for _, k := range keys {
		_ = s.root.Remove(chunkName(meeting, k.part, k.idx))
	}
}

// SweepOrphanAudio removes chunk files last modified before olderThan that no database row refers to: files left
// behind when the server stopped between a deletion's commit and the file removal. Recent files are skipped because
// an upload writes its file just before its row.
func (h *Handler) SweepOrphanAudio(ctx context.Context, olderThan time.Time) (int, error) {
	entries, err := os.ReadDir(h.store.dir)
	if err != nil {
		return 0, err
	}
	byMeeting := map[string][]chunkKey{}
	for _, e := range entries {
		// c-<uuid>-<part>-<idx>
		name := e.Name()
		if !strings.HasPrefix(name, "c-") || len(name) < 2+36+4 {
			continue
		}
		if info, err := e.Info(); err != nil || !info.ModTime().Before(olderThan) {
			continue
		}
		id := name[2:38]
		rest := strings.Split(name[38:], "-")
		if !validUUID(id) || len(rest) != 3 || rest[0] != "" {
			continue
		}
		part, e1 := strconv.Atoi(rest[1])
		idx, e2 := strconv.Atoi(rest[2])
		if e1 != nil || e2 != nil {
			continue
		}
		byMeeting[id] = append(byMeeting[id], chunkKey{part, idx})
	}
	removed := 0
	for id, keys := range byMeeting {
		known := map[chunkKey]bool{}
		rows, err := h.pool.Query(ctx, `SELECT part,idx FROM public.mindmax_meeting_chunks WHERE meeting_id=$1`, id)
		if err != nil {
			return removed, err
		}
		for rows.Next() {
			var k chunkKey
			if err := rows.Scan(&k.part, &k.idx); err != nil {
				rows.Close()
				return removed, err
			}
			known[k] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return removed, err
		}
		var orphans []chunkKey
		for _, k := range keys {
			if !known[k] {
				orphans = append(orphans, k)
			}
		}
		h.store.removeChunks(id, orphans)
		removed += len(orphans)
	}
	return removed, nil
}

// ---- Routes ----

// keepAudio sets whether one meeting keeps its audio past the workspace's retention.
func (h *Handler) keepAudio(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		KeepAudio bool `json:"keepAudio"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, _, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	if _, err := h.pool.Exec(r.Context(), `UPDATE public.mindmax_meetings SET keep_audio=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, m.ID, in.KeepAudio); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if m, _, ok = h.meetingOr(w, r, p); ok {
		h.writeMeeting(w, 200, m)
	}
}

// deleteAudioNow deletes one meeting's source audio at the person's request. The transcript and minutes stay.
func (h *Handler) deleteAudioNow(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	m, _, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	if m.Source == "native" && !m.AudioReady {
		fail(w, 409, "no_server_audio", "This meeting's audio stays on the Mac that recorded it.")
		return
	}
	if m.AudioDeletedAt == nil {
		_, err := h.deleteAudio(r.Context(), m.ID, `AND $1::bool`, true)
		if errors.Is(err, errAudioBusy) {
			fail(w, 409, "busy", "The audio is being processed. Delete it when processing has finished.")
			return
		}
		if err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	if m, _, ok = h.meetingOr(w, r, p); ok {
		h.writeMeeting(w, 200, m)
	}
}

// deleteMeeting deletes a meeting: its audio, transcript, minutes and jobs. With ?minutes=trash its minutes note
// (which holds the transcript table) also moves to the trash, where it can still be restored.
func (h *Handler) deleteMeeting(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	id := strings.ToLower(r.PathValue("id"))
	mode := r.URL.Query().Get("minutes")
	if !validUUID(id) || (mode != "trash" && mode != "keep") {
		fail(w, 400, "invalid", "Choose whether to keep the minutes note.")
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer tx.Rollback(ctx)
	var member string
	err = tx.QueryRow(ctx, `SELECT user_id FROM public.mindmax_memberships WHERE user_id=$1 AND workspace_id=$2 FOR UPDATE`, p.UserID, p.WorkspaceID).Scan(&member)
	if err != nil {
		fail(w, 404, "not_found", "")
		return
	}
	var minutesNote *string
	err = tx.QueryRow(ctx, `SELECT m.minutes_note_id::text FROM public.mindmax_meetings m WHERE m.id=$1`+scope+` FOR UPDATE`, id, p.UserID, p.WorkspaceID).Scan(&minutesNote)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "not_found", "")
		return
	}
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	var running bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_meeting_jobs WHERE meeting_id=$1 AND state='running')`, id).Scan(&running); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if running {
		fail(w, 409, "busy", "This meeting is being processed. Delete it when processing has finished.")
		return
	}
	keys, err := chunkKeys(ctx, tx, id)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	// The meeting row goes first: it refers to the minutes note.
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_meetings WHERE id=$1`, id); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	trashed := false
	if mode == "trash" && minutesNote != nil {
		var deleted *time.Time
		err = tx.QueryRow(ctx, `SELECT deleted_at FROM public.mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 FOR UPDATE`, *minutesNote, p.UserID, p.WorkspaceID).Scan(&deleted)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			fail(w, 503, "unavailable", "")
			return
		case deleted == nil:
			mutation := notes.NewID()
			hash := sha256.Sum256([]byte("meeting-delete\x00" + id))
			if _, _, err = notes.Trash(ctx, tx, p.UserID, p.WorkspaceID, *minutesNote, mutation, hash[:]); err != nil {
				fail(w, 503, "unavailable", "")
				return
			}
			trashed = true
		}
	}
	if err = tx.Commit(ctx); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	h.store.removeChunks(id, keys)
	reply(w, 200, map[string]any{"deleted": true, "minutesTrashed": trashed})
}
