// Package store is the harness store: one SQLite database per server (ADR-0007).
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var embedded embed.FS

var migrationFS, _ = fs.Sub(embedded, "migrations")

var (
	sqlOpen       = sql.Open
	newProvider   = goose.NewProvider
	runMigrations = gooseUp
)

// Queryer is a read seam satisfied by *sql.DB and *sql.Tx, so a caller can read either from
// the open store or inside the transaction that will guard its write.
type Queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Store is an open harness store. Mutations go through Mutate so the global seq advances
// in the same transaction as the change.
type Store struct {
	db          *sql.DB
	path        string
	fromVersion int64
	toVersion   int64
	committed   func(seq int64)
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sqlOpen("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open store %s: %w", path, err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open store %s: %w", path, err)
	}
	from, to, err := runMigrations(ctx, db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate store %s: %w", path, err)
	}
	return &Store{db: db, path: path, fromVersion: from, toVersion: to, committed: func(int64) {}}, nil
}

func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	return "file:" + path + "?" + q.Encode()
}

func gooseUp(ctx context.Context, db *sql.DB) (from, to int64, err error) {
	p, err := newProvider(goose.DialectSQLite3, db, migrationFS)
	if err != nil {
		return 0, 0, err
	}
	from, err = p.GetDBVersion(ctx)
	if err != nil {
		return 0, 0, err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return 0, 0, err
	}
	to = from
	if n := len(results); n > 0 {
		to = results[n-1].Source.Version
	}
	return from, to, nil
}

// Path is the database file path.
func (s *Store) Path() string { return s.path }

// Migrated reports the schema version before and after Open applied migrations.
// They are equal when nothing was applied.
func (s *Store) Migrated() (from, to int64) { return s.fromVersion, s.toVersion }

// DB is for reads by domain resources. Writes go through Mutate.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// SetCommitted registers fn to be told the seq of every mutation once it has committed. fn runs
// on the mutating goroutine, often under a resource's lock, so it must not block.
func (s *Store) SetCommitted(fn func(seq int64)) { s.committed = fn }

// Mutate advances the global seq and runs fn in the same transaction, passing it the new seq so
// history events can record it. It returns the new seq.
func (s *Store) Mutate(ctx context.Context, fn func(tx *sql.Tx, seq int64) error) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRowContext(ctx,
		`UPDATE store_meta SET seq = seq + 1 WHERE id = 1 RETURNING seq`).Scan(&seq); err != nil {
		return 0, fmt.Errorf("advance seq: %w", err)
	}
	if err := fn(tx, seq); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.committed(seq)
	return seq, nil
}

// Seq reads the current global seq.
func (s *Store) Seq(ctx context.Context) (int64, error) {
	var seq int64
	err := s.db.QueryRowContext(ctx, `SELECT seq FROM store_meta WHERE id = 1`).Scan(&seq)
	return seq, err
}
