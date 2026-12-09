package semantic

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/meetings"
)

// Indexer drains the embedding queue. Config and Embed come from the AI settings (meetings.Handler); tests replace them.
type Indexer struct {
	Pool   *database.DB
	Config func(ctx context.Context, workspace string) (meetings.ProviderConfig, error)
	Embed  func(ctx context.Context, cfg meetings.ProviderConfig, inputs []string) ([][]float32, error)
	Lease  time.Duration // how long a claimed note is hidden from other workers
}

const batch = 32

type claimed struct {
	note, owner, workspace string
	enqueued               database.Time
	attempts               int
}

// RunOnce indexes at most one note. It reports whether it found work.
func (ix *Indexer) RunOnce(ctx context.Context) (bool, error) {
	lease := ix.Lease
	if lease == 0 {
		lease = 5 * time.Minute
	}
	var c claimed
	// One write transaction: the single writer makes the claim atomic, so two workers never take the same note.
	err := ix.Pool.Write(ctx, func(tx *database.Tx) error {
		return tx.QueryRow(ctx, `UPDATE mindmax_embedding_queue SET not_before=$1, attempts=attempts+1
			WHERE note_id=(SELECT note_id FROM mindmax_embedding_queue WHERE not_before<=mm_now() ORDER BY enqueued_at LIMIT 1)
			RETURNING note_id, owner_id, workspace_id, enqueued_at, attempts`, database.TS(time.Now().Add(lease))).Scan(&c.note, &c.owner, &c.workspace, &c.enqueued, &c.attempts)
	})
	if errors.Is(err, database.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := ix.index(ctx, c); err != nil {
		code := meetings.ErrorCode(err)
		// Waiting for consent or settings is not a failure: check again in a while, without counting attempts.
		wait, msg := backoff(c.attempts), err.Error()
		if code == "consent_required" || code == "not_configured" || code == "budget_exceeded" {
			wait = time.Hour
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		_, _ = ix.Pool.Exec(context.WithoutCancel(ctx), `UPDATE mindmax_embedding_queue SET not_before=$2, last_error=$3, attempts=CASE WHEN $4 THEN 0 ELSE attempts END WHERE note_id=$1 AND enqueued_at=$5`,
			c.note, database.TS(time.Now().Add(wait)), msg, code == "consent_required" || code == "not_configured" || code == "budget_exceeded", database.TS(c.enqueued.Time))
		return true, nil
	}
	return true, nil
}

func backoff(attempts int) time.Duration {
	d := time.Minute << min(attempts, 10)
	return min(d, 12*time.Hour)
}

func (ix *Indexer) index(ctx context.Context, c claimed) error {
	var title, text string
	var revision int64
	var deleted database.NullTime
	err := ix.Pool.QueryRow(ctx, `SELECT title, mm_note_text(content), revision, deleted_at FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3`, c.note, c.owner, c.workspace).Scan(&title, &text, &revision, &deleted)
	if errors.Is(err, database.ErrNoRows) || (err == nil && deleted.Valid) {
		// A trashed or vanished note leaves the index (trash keeps the note, so restoring re-queues it).
		return ix.write(ctx, c, revision, nil, "")
	}
	if err != nil {
		return err
	}
	chunks := Split(title, text)
	if len(chunks) == 0 {
		return ix.write(ctx, c, revision, nil, "")
	}
	cfg, err := ix.Config(ctx, c.workspace)
	if err != nil {
		return err
	}
	// Reuse every stored vector whose chunk text and model are unchanged, wherever it was in the note.
	known := map[string][]float32{}
	rows, err := ix.Pool.Query(ctx, `SELECT content_hash, embedding FROM mindmax_note_chunks WHERE note_id=$1 AND model=$2`, c.note, cfg.Model)
	if err != nil {
		return err
	}
	for rows.Next() {
		var h, raw []byte
		if err := rows.Scan(&h, &raw); err != nil {
			rows.Close()
			return err
		}
		v, err := decodeVector(raw)
		if err != nil {
			rows.Close()
			return err
		}
		known[hex.EncodeToString(h)] = v
	}
	rows.Close()
	vectors := make([][]float32, len(chunks))
	var todo []int
	for i, ch := range chunks {
		if v, ok := known[hex.EncodeToString(ch.Hash[:])]; ok {
			vectors[i] = v
		} else {
			todo = append(todo, i)
		}
	}
	for start := 0; start < len(todo); start += batch {
		part := todo[start:min(start+batch, len(todo))]
		inputs := make([]string, len(part))
		for j, i := range part {
			inputs[j] = chunks[i].Text
		}
		got, err := ix.Embed(ctx, cfg, inputs)
		if err != nil {
			return err
		}
		for j, i := range part {
			vectors[i] = got[j]
		}
	}
	out := make([]row, len(chunks))
	for i, ch := range chunks {
		out[i] = row{ch, vectors[i]}
	}
	return ix.write(ctx, c, revision, out, cfg.Model)
}

type row struct {
	chunk  Chunk
	vector []float32
}

// write replaces the note's chunks only if the note is still at the revision that was embedded, and removes the
// queue entry only if no newer change re-queued it. A stale result is dropped; the newer change is indexed next.
func (ix *Indexer) write(ctx context.Context, c claimed, revision int64, rows []row, model string) error {
	tx, err := ix.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	var deleted database.NullTime
	err = tx.QueryRow(ctx, `SELECT revision, deleted_at FROM mindmax_notes WHERE id=$1`, c.note).Scan(&current, &deleted)
	if err != nil && !errors.Is(err, database.ErrNoRows) {
		return err
	}
	if err == nil && (current != revision || (rows != nil && deleted.Valid)) {
		// Stale: release the claim so the queued newer change runs now.
		_, err = tx.Exec(ctx, `UPDATE mindmax_embedding_queue SET not_before=mm_now() WHERE note_id=$1`, c.note)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err = tx.Exec(ctx, `DELETE FROM mindmax_note_chunks WHERE note_id=$1`, c.note); err != nil {
		return err
	}
	for i, r := range rows {
		if _, err = tx.Exec(ctx, `INSERT INTO mindmax_note_chunks(note_id,owner_id,workspace_id,chunk_index,content_hash,text,model,embedding,note_revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			c.note, c.owner, c.workspace, i, r.chunk.Hash[:], r.chunk.Text, model, encodeVector(Normalize(r.vector)), revision); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM mindmax_embedding_queue WHERE note_id=$1 AND enqueued_at=$2`, c.note, c.enqueued); err != nil {
		return err
	}
	return tx.Commit()
}

// Run drains the queue until ctx ends, resting when there is nothing due.
func (ix *Indexer) Run(ctx context.Context) {
	for {
		found, err := ix.RunOnce(ctx)
		wait := time.Duration(0)
		if err != nil || !found {
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
