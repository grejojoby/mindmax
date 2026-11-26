// Package database manages the PostgreSQL pool and explicit schema migrations.
package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store owns a bounded PostgreSQL connection pool.
type Store struct {
	pool *pgxpool.Pool
	// lockWait bounds how long a migration waits for any lock (default 30 seconds).
	lockWait time.Duration
}

// NeedsVectorExtension reports whether a migration stopped because the pgvector extension is missing and this role
// may not create it (or the server does not have it installed). A database admin must run, once:
// CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
func NeedsVectorExtension(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "42501" || pg.Code == "58P01" || pg.Code == "0A000") && strings.Contains(pg.Message, `extension "vector"`)
}

// LockBusy reports whether a migration stopped because another connection held a lock it needed for longer than
// the lock wait, typically a Mindmax server that is still running or another migration.
func LockBusy(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "55P03"
}

// Open configures a pool without waiting for PostgreSQL to become available.
// A URL must specify a TCP host, user, password and database. Only sslmode
// (disable, require, or verify-full) is accepted as a query parameter. Ambient PostgreSQL
// environment settings are rejected to avoid silently changing the destination.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	for _, item := range os.Environ() {
		name, value, _ := strings.Cut(item, "=")
		if strings.HasPrefix(name, "PG") && value != "" {
			return nil, errors.New("ambient PostgreSQL settings are not supported")
		}
	}
	u, err := url.Parse(databaseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "/") || strings.Contains(u.Hostname(), ",") || u.User == nil || u.User.Username() == "" || u.Path == "" || u.Path == "/" || u.Fragment != "" {
		return nil, errors.New("invalid database URL")
	}
	password, ok := u.User.Password()
	if !ok || password == "" {
		return nil, errors.New("database URL requires a password")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid database URL")
	}
	for k, v := range q {
		if k != "sslmode" || len(v) != 1 || (v[0] != "disable" && v[0] != "require" && v[0] != "verify-full") {
			return nil, errors.New("unsupported database URL option")
		}
	}
	if q.Get("sslmode") == "" {
		q.Set("sslmode", "verify-full")
	}
	q.Set("passfile", "/dev/null")
	q.Set("sslcert", "")
	q.Set("sslkey", "")
	q.Set("sslrootcert", "")
	q.Set("connect_timeout", "5")
	u.RawQuery = q.Encode()
	config, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("invalid database URL")
	}
	config.MaxConns = 4
	config.MinConns = 0
	config.ConnConfig.RuntimeParams["search_path"] = "pg_catalog"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, errors.New("configure database pool")
	}
	return &Store{pool: pool}, nil
}

// Close releases all pooled connections.
func (s *Store) Close() { s.pool.Close() }

type migration struct {
	version       int
	sql, checksum string
}

func migrations() ([]migration, error) {
	entries, err := db.Migrations.ReadDir("migrations")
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
		contents, err := db.Migrations.ReadFile("migrations/" + name)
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
func (s *Store) Status(ctx context.Context) (applied, latest int, err error) {
	expected, err := migrations()
	if err != nil {
		return 0, 0, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return 0, len(expected), fmt.Errorf("database unavailable: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT pg_catalog.to_regclass('public.mindmax_schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, len(expected), err
	}
	if !exists {
		return 0, len(expected), nil
	}
	applied, err = readLedger(ctx, tx, expected)
	return applied, len(expected), err
}

// Ready checks both connectivity and an exact match with the embedded ledger.
func (s *Store) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	expected, err := migrations()
	if err != nil {
		return err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("database unavailable: %w", err)
	}
	defer tx.Rollback(ctx)
	applied, err := readLedger(ctx, tx, expected)
	if err != nil {
		return err
	}
	if applied != len(expected) {
		return errors.New("database migrations incomplete")
	}
	return tx.Commit(ctx)
}

// Migrate serializes migrations in one transaction; failure rolls back all changes. It sets no deadline of its own:
// a migration that rewrites a large table takes as long as the data needs (the Phase 3 upgrade took 44 seconds
// at 100,000 notes in docs/evaluations/search-app-scale.md), and the caller's context can cancel it. Waiting for a
// lock is bounded instead, so a server still using the tables makes it fail fast rather than hang.
func (s *Store) Migrate(ctx context.Context) error {
	expected, err := migrations()
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer tx.Rollback(ctx)
	wait := s.lockWait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	if _, err = tx.Exec(ctx, fmt.Sprintf("SET LOCAL lock_timeout = %d", wait.Milliseconds())); err != nil {
		return fmt.Errorf("set lock wait: %w", err)
	}
	if _, err = tx.Exec(ctx, "SELECT pg_catalog.pg_advisory_xact_lock(721988273101)"); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.mindmax_schema_migrations (version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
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
		if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations (version, checksum) VALUES ($1, $2)`, m.version, m.checksum); err != nil {
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
	}
	return tx.Commit(ctx)
}

func readLedger(ctx context.Context, tx pgx.Tx, expected []migration) (int, error) {
	rows, err := tx.Query(ctx, `SELECT version, checksum FROM public.mindmax_schema_migrations ORDER BY version`)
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
