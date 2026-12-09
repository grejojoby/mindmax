package filetext

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

// DefaultBudget is the default number of extracted characters kept per workspace.
const DefaultBudget = 50_000_000

// Indexer extracts text from attachments that have none yet and stores the outcome. Files whose tool was missing are
// retried once the tool is installed.
type Indexer struct {
	Pool    *database.DB
	Open    func(key string) (*os.File, error)
	Extract Extractor
	// Budget is the most extracted characters kept per workspace; files beyond it are marked over_budget.
	Budget int64
}

type pending struct{ id, owner, workspace, media, key string }

// toolTypes are the stored media types that need an external tool.
var toolTypes = []string{"application/pdf", "image/png", "image/jpeg", "image/gif"}

// RunOnce indexes up to batch files and reports how many it handled.
func (x *Indexer) RunOnce(ctx context.Context, batch int) (int, error) {
	// Files recorded as no_tool come back only for types whose tool is installed now.
	ready := []string{}
	for _, m := range toolTypes {
		if x.Extract.Ready(m) {
			ready = append(ready, m)
		}
	}
	rows, err := x.Pool.Query(ctx, `SELECT a.id,a.owner_id,a.workspace_id,a.media_type,a.storage_key
		FROM mindmax_attachments a JOIN mindmax_notes n ON n.id=a.note_id AND n.owner_id=a.owner_id AND n.workspace_id=a.workspace_id
		LEFT JOIN mindmax_attachment_text t ON t.attachment_id=a.id
		WHERE n.deleted_at IS NULL AND (t.attachment_id IS NULL OR (t.status='no_tool' AND a.media_type IN (SELECT value FROM json_each($1)))) ORDER BY a.created_at,a.id LIMIT 200`, database.JSONList(ready))
	if err != nil {
		return 0, err
	}
	var todo []pending
	for rows.Next() {
		var p pending
		if rows.Scan(&p.id, &p.owner, &p.workspace, &p.media, &p.key) == nil {
			todo = append(todo, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	done := 0
	for _, p := range todo {
		if done >= batch || ctx.Err() != nil {
			break
		}
		if !x.Extract.Ready(p.media) {
			// Unsupported types are recorded once; a missing tool is recorded and retried when it appears.
			status := "unsupported"
			if kind(p.media) != "" {
				status = "no_tool"
			}
			if _, err := x.Pool.Exec(ctx, `INSERT INTO mindmax_attachment_text(attachment_id,owner_id,workspace_id,status) VALUES($1,$2,$3,$4) ON CONFLICT(attachment_id) DO NOTHING`,
				p.id, p.owner, p.workspace, status); err != nil {
				return done, err
			}
			continue
		}
		if err := x.index(ctx, p); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

func (x *Indexer) index(ctx context.Context, p pending) error {
	status, extractor, text := "failed", "", ""
	var used int64
	if err := x.Pool.QueryRow(ctx, `SELECT coalesce(sum(chars),0) FROM mindmax_attachment_text WHERE owner_id=$1 AND workspace_id=$2`, p.owner, p.workspace).Scan(&used); err != nil {
		return err
	}
	budget := x.Budget
	if budget <= 0 {
		budget = DefaultBudget
	}
	if used >= budget {
		status = "over_budget"
	} else if f, err := x.Open(p.key); err == nil {
		text, extractor, err = x.Extract.Extract(ctx, p.media, f)
		f.Close()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrNoTool):
			status = "no_tool"
		case errors.Is(err, ErrUnsupported):
			status = "unsupported"
		case err != nil:
			status, text = "failed", ""
		case text == "":
			status = "empty"
		case used+int64(len([]rune(text))) > budget:
			status, text = "over_budget", ""
		default:
			status = "indexed"
		}
	}
	_, err := x.Pool.Exec(ctx, `INSERT INTO mindmax_attachment_text(attachment_id,owner_id,workspace_id,status,extractor,chars,body,extracted_at) VALUES($1,$2,$3,$4,$5,$6,$7,mm_now())
		ON CONFLICT(attachment_id) DO UPDATE SET status=EXCLUDED.status,extractor=EXCLUDED.extractor,chars=EXCLUDED.chars,body=EXCLUDED.body,extracted_at=EXCLUDED.extracted_at`,
		p.id, p.owner, p.workspace, status, extractor, len([]rune(text)), text)
	return err
}

// Run indexes new files until ctx ends, checking every interval when idle.
func (x *Indexer) Run(ctx context.Context, interval time.Duration) {
	for {
		n, err := x.RunOnce(ctx, 20)
		wait := interval
		if err == nil && n > 0 {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
