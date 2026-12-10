// Package database owns the SQLite files, the single-writer discipline and the explicit schema migrations.
package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/grejojoby/mindmax/db"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrNoRows is returned by a Scan when a query matched no row.
var ErrNoRows = sql.ErrNoRows

const defaultLockWait = 30 * time.Second

// DB owns one writer connection (every write transaction is BEGIN IMMEDIATE, so writes are serialised) and a
// small read pool. This replaces row locks and advisory locks: under one writer they are not needed.
type DB struct {
	writer, reader *sql.DB
	beforeCommit   CommitHook
	// lockWait bounds how long a migration waits for the write lock (default 30 seconds).
	lockWait time.Duration
}

var memoryCounter atomic.Uint64

// LockBusy reports whether a migration stopped because another process held the write lock for longer than the
// lock wait, typically a Mindmax server that is still running or another migration.
func LockBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY
}

// IsUnique reports a UNIQUE or PRIMARY KEY violation.
func IsUnique(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && (se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}

// IsForeignKey reports a FOREIGN KEY violation.
func IsForeignKey(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}

// Open opens (creating if needed) the database file at path, or a private in-memory database for ":memory:".
// It does not migrate. The parent directory is created with mode 0700 and the file is set to 0600.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	pragmas := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(10000)", "synchronous(FULL)", "journal_mode(WAL)"}}
	var base string
	memory := path == ":memory:"
	if memory {
		// Shared cache so the writer and the readers see one database; the name keeps databases apart.
		base = fmt.Sprintf("file:mindmax-mem-%d-%d?mode=memory&cache=shared&", os.Getpid(), memoryCounter.Add(1))
	} else {
		if strings.ContainsAny(path, "?#") {
			return nil, errors.New("invalid database path")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
		base = "file:" + path + "?"
	}
	wq := cloneValues(pragmas)
	wq.Set("_txlock", "immediate")
	rq := cloneValues(pragmas)
	rq.Add("_pragma", "query_only(1)")

	writer, err := sql.Open("sqlite", base+wq.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxLifetime(0)
	if err = writer.PingContext(ctx); err != nil {
		writer.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if !memory {
		if err = os.Chmod(path, 0o600); err != nil {
			writer.Close()
			return nil, fmt.Errorf("secure database file: %w", err)
		}
	}
	reader, err := sql.Open("sqlite", base+rq.Encode())
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)
	reader.SetConnMaxLifetime(0)
	if err = reader.PingContext(ctx); err != nil {
		writer.Close()
		reader.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &DB{writer: writer, reader: reader}, nil
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// Close releases both pools.
func (d *DB) Close() {
	d.reader.Close()
	d.writer.Close()
}

type migration struct {
	version       int
	sql, checksum string
}

func migrations() ([]migration, error) {
	entries, err := db.SQLite.ReadDir("sqlite")
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	result := make([]migration, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		prefix, _, ok := strings.Cut(name, "_")
		version, err := strconv.Atoi(prefix)
		if !ok || err != nil || version != len(result)+1 || !strings.HasSuffix(name, ".sql") {
			return nil, errors.New("invalid embedded migration sequence")
		}
		contents, err := db.SQLite.ReadFile("sqlite/" + name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(contents)
		result = append(result, migration{version, string(contents), hex.EncodeToString(sum[:])})
	}
	if len(result) == 0 {
		return nil, errors.New("no embedded migrations")
	}
	return result, nil
}

// Status reports, read-only, how many migrations the database has applied and how many this binary ships. A ledger
// that does not match the embedded migrations (edited, missing or newer versions) is an error. A database with no
// ledger yet has applied none.
func (d *DB) Status(ctx context.Context) (applied, latest int, err error) {
	expected, err := migrations()
	if err != nil {
		return 0, 0, err
	}
	tx, err := d.BeginRead(ctx)
	if err != nil {
		return 0, len(expected), fmt.Errorf("database unavailable: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='mindmax_schema_migrations'`).Scan(&exists); err != nil {
		return 0, len(expected), err
	}
	if exists == 0 {
		return 0, len(expected), nil
	}
	applied, err = readLedger(ctx, tx, expected)
	return applied, len(expected), err
}

// Ready checks both connectivity and an exact match with the embedded ledger.
func (d *DB) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	expected, err := migrations()
	if err != nil {
		return err
	}
	tx, err := d.BeginRead(ctx)
	if err != nil {
		return fmt.Errorf("database unavailable: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='mindmax_schema_migrations'`).Scan(&exists); err != nil {
		return fmt.Errorf("read migration ledger: %w", err)
	}
	if exists == 0 {
		return errors.New("database migrations incomplete")
	}
	applied, err := readLedger(ctx, tx, expected)
	if err != nil {
		return err
	}
	if applied != len(expected) {
		return errors.New("database migrations incomplete")
	}
	return tx.Commit()
}

// Migrate applies all pending migrations in one transaction; failure rolls back all changes. It sets no deadline of
// its own: the caller's context can cancel it. Waiting for the write lock is bounded instead (30 seconds), so a server
// still writing makes it fail fast rather than hang.
func (d *DB) Migrate(ctx context.Context) error {
	expected, err := migrations()
	if err != nil {
		return err
	}
	conn, err := d.writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer conn.Close()
	wait := d.lockWait
	if wait <= 0 {
		wait = defaultLockWait
	}
	if _, err = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", wait.Milliseconds())); err != nil {
		return fmt.Errorf("set lock wait: %w", err)
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA busy_timeout = 10000")
	sqlTx, err := conn.BeginTx(ctx, nil) // BEGIN IMMEDIATE: serialises concurrent migrations
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	tx := &Tx{tx: sqlTx}
	defer tx.Rollback()
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS mindmax_schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL) STRICT`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	applied, err := readLedger(ctx, tx, expected)
	if err != nil {
		return err
	}
	for _, m := range expected[applied:] {
		if _, err = tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("apply migration %d: %w", m.version, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO mindmax_schema_migrations (version, checksum) VALUES ($1, $2)`, m.version, m.checksum); err != nil {
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
	}
	return tx.Commit()
}

func readLedger(ctx context.Context, tx *Tx, expected []migration) (int, error) {
	rows, err := tx.Query(ctx, `SELECT version, checksum FROM mindmax_schema_migrations ORDER BY version`)
	if err != nil {
		return 0, fmt.Errorf("read migration ledger: %w", err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var version int
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return 0, err
		}
		if count >= len(expected) || version != expected[count].version || checksum != expected[count].checksum {
			return 0, errors.New("migration ledger does not match embedded migrations")
		}
		count++
	}
	return count, rows.Err()
}
