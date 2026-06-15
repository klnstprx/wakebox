// Package store is the waitlist's tiny persistence layer: one table, one
// purpose. It deliberately mirrors the relay's privacy posture — we keep the
// email and a coarse source tag, nothing more (no IP, no user-agent, no
// fingerprint). The landing page's whole pitch is "we don't hoard your data";
// the waitlist must not quietly contradict it.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, keeps CGO_ENABLED=0
)

// Store wraps the SQLite handle. Safe for concurrent use.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the waitlist database at path and ensures the
// schema exists. WAL + a busy timeout keep the single writer from tripping over
// concurrent reads (the /healthz count query, mostly).
func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(on)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One writer is plenty for a waitlist and sidesteps SQLITE_BUSY entirely.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS waitlist (
		    email      TEXT PRIMARY KEY,
		    created_at DATETIME NOT NULL,
		    source     TEXT
		);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Store{db: db}, nil
}

// Close releases the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// ErrAlreadyOn is returned by Add when the email is already on the list. It's a
// benign, idempotent outcome — the caller reports "you're on the list" either
// way and never reveals which case it was (no membership oracle).
var ErrAlreadyOn = errors.New("already on the waitlist")

// Add inserts email (already normalized by the caller) with a source tag.
// Returns ErrAlreadyOn if it was a duplicate so the handler can tell a fresh
// signup from a repeat without a separate SELECT.
func (s *Store) Add(ctx context.Context, email, source string) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO waitlist (email, created_at, source) VALUES (?, ?, ?)`,
		email, time.Now().UTC().Format(time.RFC3339), source)
	if err != nil {
		return fmt.Errorf("insert: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAlreadyOn
	}
	return nil
}

// Count returns the number of distinct signups. Used by /healthz and handy for
// a launch-readiness signal.
func (s *Store) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM waitlist`).Scan(&n)
	return n, err
}
