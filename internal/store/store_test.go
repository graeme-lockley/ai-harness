package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpen_MigratesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "harness.db")

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Path() != path {
		t.Errorf("Path = %q", s.Path())
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','https://github.com/a/b',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	var n int
	if err := s2.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("projects count = %d, err = %v", n, err)
	}
	var mode string
	if err := s2.DB().QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, err = %v", mode, err)
	}
}

func TestMutate_AdvancesSeq(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)

	if seq, err := s.Seq(ctx); err != nil || seq != 0 {
		t.Fatalf("initial seq = %d, %v", seq, err)
	}
	seq, err := s.Mutate(ctx, func(tx *sql.Tx) error { return nil })
	if err != nil || seq != 1 {
		t.Fatalf("Mutate seq = %d, %v", seq, err)
	}
	seq, _ = s.Mutate(ctx, func(tx *sql.Tx) error { return nil })
	if seq != 2 {
		t.Fatalf("second Mutate seq = %d", seq)
	}
}

func TestMutate_FnErrorRollsBack(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	boom := errors.New("boom")
	_, err := s.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','u',0,'serving','t')`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if seq, _ := s.Seq(ctx); seq != 0 {
		t.Fatalf("seq = %d, want 0 after rollback", seq)
	}
	var n int
	s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&n)
	if n != 0 {
		t.Fatalf("projects = %d, want 0 after rollback", n)
	}
}

func TestMutate_AdvanceSeqError(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	_, err := s.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TABLE store_meta`)
		return err
	})
	if err == nil {
		t.Fatal("expected advance seq error")
	}
}

func TestMutate_CommitError(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	if _, err := s.DB().ExecContext(ctx, `CREATE TABLE parent (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`CREATE TABLE child (pid INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED)`); err != nil {
		t.Fatal(err)
	}
	_, err := s.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO child (pid) VALUES (42)`)
		return err
	})
	if err == nil {
		t.Fatal("expected commit error from deferred foreign key")
	}
}

func TestClosedStoreErrors(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	s.Close()
	if _, err := s.Mutate(ctx, func(*sql.Tx) error { return nil }); err == nil {
		t.Error("Mutate on closed store should fail")
	}
	if _, err := s.Seq(ctx); err == nil {
		t.Error("Seq on closed store should fail")
	}
}

func TestOpen_SQLOpenError(t *testing.T) {
	orig := sqlOpen
	t.Cleanup(func() { sqlOpen = orig })
	sqlOpen = func(string, string) (*sql.DB, error) { return nil, errors.New("no driver") }
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "x.db")); err == nil {
		t.Fatal("expected error")
	}
}

func TestOpen_PingError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "harness.db")
	if _, err := Open(context.Background(), path); err == nil {
		t.Fatal("expected error opening in a missing directory")
	}
}

func TestOpen_MigrateError(t *testing.T) {
	orig := runMigrations
	t.Cleanup(func() { runMigrations = orig })
	runMigrations = func(context.Context, *sql.DB) error { return errors.New("bad migration") }
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "x.db")); err == nil {
		t.Fatal("expected error")
	}
}

func TestGooseUp_ProviderError(t *testing.T) {
	orig := newProvider
	t.Cleanup(func() { newProvider = orig })
	newProvider = func(goose.Dialect, *sql.DB, fs.FS, ...goose.ProviderOption) (*goose.Provider, error) {
		return nil, errors.New("provider")
	}
	if err := gooseUp(context.Background(), nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestGooseUp_UpError(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := gooseUp(context.Background(), db); err == nil {
		t.Fatal("expected error on closed db")
	}
}
