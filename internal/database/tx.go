package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Tx wraps one SQL transaction. Write transactions run BEGIN IMMEDIATE on the single writer connection.
type Tx struct {
	tx           *sql.Tx
	ctx          context.Context
	beforeCommit CommitHook
}

// CommitHook coordinates durable storage with the writer transaction. The
// returned finalizer runs even when the hook fails. Register before serving.
type CommitHook func(context.Context, *Tx) (finish func(committed bool) error, err error)

func (d *DB) SetCommitHook(hook CommitHook) { d.beforeCommit = hook }

func (t *Tx) Exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, q, args...)
}
func (t *Tx) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, q, args...)
}
func (t *Tx) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, q, args...)
}
func (t *Tx) Commit() error {
	if t.beforeCommit == nil {
		return t.tx.Commit()
	}
	finish, err := t.beforeCommit(t.ctx, t)
	if err == nil {
		err = t.tx.Commit()
	} else {
		_ = t.tx.Rollback()
	}
	if finish != nil {
		err = errors.Join(err, finish(err == nil))
	}
	return err
}
func (t *Tx) Rollback() error { return t.tx.Rollback() }

// Begin starts a write transaction on the writer (BEGIN IMMEDIATE). Callers must Commit or Rollback.
func (d *DB) Begin(ctx context.Context) (*Tx, error) {
	tx, err := d.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx, ctx: ctx, beforeCommit: d.beforeCommit}, nil
}

// BeginRead starts a read snapshot transaction on the reader pool.
func (d *DB) BeginRead(ctx context.Context) (*Tx, error) {
	tx, err := d.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// Write runs fn in a write transaction: commit on nil, rollback otherwise (also on panic).
func (d *DB) Write(ctx context.Context, fn func(tx *Tx) error) error {
	tx, err := d.Begin(ctx)
	if err != nil {
		return err
	}
	return finish(tx, fn)
}

// Read runs fn in a read-only snapshot transaction.
func (d *DB) Read(ctx context.Context, fn func(tx *Tx) error) error {
	tx, err := d.BeginRead(ctx)
	if err != nil {
		return err
	}
	return finish(tx, fn)
}

func finish(tx *Tx, fn func(tx *Tx) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
	}()
	if err = fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Exec runs one statement on the writer.
func (d *DB) Exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	if d.beforeCommit == nil {
		return d.writer.ExecContext(ctx, q, args...)
	}
	var result sql.Result
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		result, err = tx.Exec(ctx, q, args...)
		return err
	})
	return result, err
}

// Query runs one statement on the reader pool.
func (d *DB) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return d.reader.QueryContext(ctx, q, args...)
}

// QueryRow runs one statement on the reader pool.
func (d *DB) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return d.reader.QueryRowContext(ctx, q, args...)
}

// Collect scans every row with scan and closes rows.
func Collect[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) ([]T, error) {
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

const tsLayout = "2006-01-02T15:04:05.000Z"

// TS formats t as the canonical UTC text stored in timestamp columns.
func TS(t time.Time) string { return t.UTC().Format(tsLayout) }

// JSONList encodes ids as a JSON array for IN (SELECT value FROM json_each(?)).
func JSONList(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// Time scans and stores a timestamp column as canonical UTC text. NULL scans as an error; use NullTime for it.
type Time struct{ time.Time }

func (t *Time) Scan(v any) error {
	var n NullTime
	if err := n.Scan(v); err != nil {
		return err
	}
	if !n.Valid {
		return fmt.Errorf("database: NULL timestamp")
	}
	t.Time = n.Time
	return nil
}

// Value implements driver.Valuer.
func (t Time) Value() (driver.Value, error) { return TS(t.Time), nil }

// NullTime is the null-safe variant of Time.
type NullTime struct {
	Time  time.Time
	Valid bool
}

func (t *NullTime) Scan(v any) error {
	var s string
	switch x := v.(type) {
	case nil:
		*t = NullTime{}
		return nil
	case string:
		s = x
	case []byte:
		s = string(x)
	case time.Time:
		*t = NullTime{x.UTC(), true}
		return nil
	default:
		return fmt.Errorf("database: cannot scan %T into a timestamp", v)
	}
	parsed, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fmt.Errorf("database: invalid timestamp %q", s)
	}
	*t = NullTime{parsed.UTC(), true}
	return nil
}

// Value implements driver.Valuer.
func (t NullTime) Value() (driver.Value, error) {
	if !t.Valid {
		return nil, nil
	}
	return TS(t.Time), nil
}
