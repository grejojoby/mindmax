package meetings

// Budgets (P3.1). Every request that sends data to a provider first reserves its size against the workspace's
// monthly budget for that capability: audio in seconds, text in requests, embeddings in characters. A reservation
// that would exceed the budget sends nothing and fails the job with budget_exceeded; there is never a fallback to
// another provider or model. Reservations are counted even if the request then fails, because the data was sent.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Meter reserves usage before a provider request. A nil Meter (tests) allows everything.
type Meter interface {
	Reserve(ctx context.Context, capability string, units int64) error
}

// Usage is one capability's use this month and its budget (nil: no limit).
type Usage struct {
	Capability string `json:"capability"`
	Units      int64  `json:"units"`
	Requests   int    `json:"requests"`
	Budget     *int64 `json:"budget"`
}

type dbMeter struct {
	pool      *pgxpool.Pool
	workspace string
	budgets   map[string]*int64
	now       func() time.Time
}

func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

var capabilityLabel = map[string]string{"audio": "audio", "text": "transcript text", "embedding": "embedding"}

func budgetExceeded(capability string) error {
	return failure("budget_exceeded", fmt.Sprintf("This month's %s budget in AI settings is used up. Nothing more was sent; the audio and notes are kept. Raise the budget or wait for next month.", capabilityLabel[capability]))
}

// Reserve atomically adds units to this month's usage if the result stays within the budget.
func (m dbMeter) Reserve(ctx context.Context, capability string, units int64) error {
	if units < 0 {
		units = 0
	}
	budget := m.budgets[capability]
	if budget != nil && units > *budget {
		return budgetExceeded(capability)
	}
	now := time.Now
	if m.now != nil {
		now = m.now
	}
	var total int64
	err := m.pool.QueryRow(ctx, `INSERT INTO public.mindmax_ai_usage AS u(workspace_id,month,capability,units,requests) VALUES($1,$2,$3,$4,1)
		ON CONFLICT(workspace_id,month,capability) DO UPDATE SET units=u.units+EXCLUDED.units, requests=u.requests+1
		WHERE $5::bigint IS NULL OR u.units+EXCLUDED.units <= $5::bigint
		RETURNING units`, m.workspace, monthOf(now()), capability, units, budget).Scan(&total)
	if errors.Is(err, pgx.ErrNoRows) {
		return budgetExceeded(capability)
	}
	return err
}

// usageThisMonth lists every capability with its use and budget.
func (h *Handler) usageThisMonth(ctx context.Context, workspace string, s settingsRow) ([]Usage, error) {
	out := []Usage{{Capability: "audio", Budget: s.budget("audio")}, {Capability: "text", Budget: s.budget("text")}, {Capability: "embedding", Budget: s.budget("embedding")}}
	rows, err := h.pool.Query(ctx, `SELECT capability,units,requests FROM public.mindmax_ai_usage WHERE workspace_id=$1 AND month=$2`, workspace, monthOf(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		var units int64
		var requests int
		if err := rows.Scan(&c, &units, &requests); err != nil {
			return nil, err
		}
		for i := range out {
			if out[i].Capability == c {
				out[i].Units, out[i].Requests = units, requests
			}
		}
	}
	return out, rows.Err()
}
