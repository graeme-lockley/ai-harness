package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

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
	if from, to := s.Migrated(); from != 0 || to != 12 {
		t.Errorf("first open Migrated = %d, %d; want 0, 12", from, to)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','https://github.com/a/b',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	insertCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 1, 'facts', 't', '{}')`); err != nil {
		t.Fatalf("facts event refused: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 2, 'bogus', 't', '{}')`); err == nil {
		t.Fatal("unknown event kind accepted")
	}
	s.Close()

	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if from, to := s2.Migrated(); from != 12 || to != 12 {
		t.Errorf("reopen Migrated = %d, %d; want 12, 12", from, to)
	}
	var n int
	if err := s2.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("projects count = %d, err = %v", n, err)
	}
	var mode string
	if err := s2.DB().QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, err = %v", mode, err)
	}
}

func TestMigration07_AllowsReworkEvents(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','u',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision)
		 VALUES ('c1','u1','build','story','t','normal','human','t','{}','','plan','ready',0,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 1, 'rework', 't', '{}')`); err != nil {
		t.Fatalf("rework event refused: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 2, 'bogus', 't', '{}')`); err == nil {
		t.Fatal("unknown event kind accepted")
	}
}

func downProvider(t *testing.T, s *Store) *goose.Provider {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectSQLite3, s.DB(), migrationFS)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func insertProjectAndCard(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','u',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	insertCard(t, s)
}

func insertCard(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.DB().ExecContext(context.Background(),
		`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision)
		 VALUES ('c1','u1','build','story','t','normal','human','t','{}','','plan','ready',0,1)`); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationDown_RefusedWithReworkEvents(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 1, 'rework', 't', '{}')`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 5)
	if err == nil || !strings.Contains(err.Error(), "goose down from 7 would delete rework card_events rows: export or delete them, then retry") {
		t.Fatalf("DownTo(5) = %v; want the rework refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 7 {
		t.Fatalf("version = %d, %v; want 7 after a refused downgrade", v, err)
	}
}

func TestMigrationDown_7To5(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	p := downProvider(t, s)
	if _, err := p.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 5 {
		t.Fatalf("version = %d, %v; want 5", v, err)
	}
}

func TestMigrationDown_RefusedWithLandRuns(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		 VALUES ('r1','c1','u1','done','land','land',1,'t','')`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 5)
	if err == nil || !strings.Contains(err.Error(), "goose down from 6 would rewrite land runs as publish runs: export or delete them, then retry") {
		t.Fatalf("DownTo(5) = %v; want the land refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 6 {
		t.Fatalf("version = %d, %v; want 6 after the 7 down succeeded and 6 was refused", v, err)
	}
}

func TestMigrationDown_RefusedWithFactsEvents(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 1, 'facts', 't', '{}')`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 7)
	if err == nil || !strings.Contains(err.Error(), "goose down from 8 would delete facts card_events rows: export or delete them, then retry") {
		t.Fatalf("DownTo(7) = %v; want the facts refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 8 {
		t.Fatalf("version = %d, %v; want 8 after a refused downgrade", v, err)
	}
}

func TestMigrationDown_FactsCleanRuns(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	p := downProvider(t, s)
	if _, err := p.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 7 {
		t.Fatalf("version = %d, %v; want 7", v, err)
	}
}

func TestMigration09_TranscriptColumn(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		 VALUES ('r1','c1','u1','done','action','action',1,'t','')`); err != nil {
		t.Fatal(err)
	}
	var transcript string
	if err := s.DB().QueryRowContext(ctx, `SELECT transcript FROM runs WHERE id = 'r1'`).Scan(&transcript); err != nil || transcript != "" {
		t.Fatalf("transcript default = %q, %v", transcript, err)
	}
	p := downProvider(t, s)
	if _, err := p.DownTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	rows, err := s.DB().QueryContext(ctx, `PRAGMA table_info(runs)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		if name == "transcript" {
			t.Error("transcript column survived the down migration")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestMigration10_UnavailableOutcome(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, summary, log, transcript)
		 VALUES ('r1','c1','u1','build','action','action',1,'t','t','ok','done','l','old')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, summary, log)
		 VALUES ('r2','c1','u1','build','action','action',2,'t','t','unavailable','gateway down','l')`); err != nil {
		t.Fatalf("unavailable outcome refused: %v", err)
	}
	var summary, transcript string
	if err := s.DB().QueryRowContext(ctx, `SELECT summary, transcript FROM runs WHERE id = 'r1'`).Scan(&summary, &transcript); err != nil || summary != "done" || transcript != "old" {
		t.Fatalf("existing row = %q, %q, %v", summary, transcript, err)
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM runs WHERE id = 'r2'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, summary, log)
		 VALUES ('r3','c1','u1','build','action','action',3,'t','t','unavailable','gateway down','l')`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 9)
	if err == nil || !strings.Contains(err.Error(), "goose down from 10 would discard unavailable runs: export or delete them, then retry") {
		t.Fatalf("DownTo(9) = %v; want the unavailable refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 10 {
		t.Fatalf("version = %d, %v; want 10 after a refused downgrade", v, err)
	}
}

func TestOpenMigratesTo11(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	if from, to := s.Migrated(); from != 0 || to != 12 {
		t.Fatalf("Migrated = %d, %d; want 0, 12", from, to)
	}
	insertProjectAndCard(t, s)
	var cols int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('cards') WHERE name = 'parent_id'`).Scan(&cols); err != nil || cols != 1 {
		t.Fatalf("parent_id columns = %d, err = %v; want 1", cols, err)
	}
	var indexes int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'cards_parent'`).Scan(&indexes); err != nil || indexes != 1 {
		t.Fatalf("cards_parent indexes = %d, err = %v; want 1", indexes, err)
	}
	var fks int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_foreign_key_list('cards') WHERE "from" = 'parent_id' AND "table" = 'cards' AND on_delete = 'SET NULL'`).Scan(&fks); err != nil || fks != 1 {
		t.Fatalf("parent_id foreign keys = %d, err = %v; want 1", fks, err)
	}
}

func TestOpenMigratesTo12(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'build', 0), ('u1', 'plan', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO board_state_seeded (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO board_state_seeded (id) VALUES (2)`); err == nil {
		t.Fatal("board_state_seeded accepted id 2")
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'bad', 2)`); err == nil {
		t.Fatal("board_state accepted frozen 2")
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO board_state (project_id, board, frozen) VALUES ('missing', 'build', 1)`); err == nil {
		t.Fatal("board_state accepted a missing project")
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM cards WHERE id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM projects WHERE id = 'u1'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM board_state`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("board_state rows after project delete = %d, err = %v; want 0", n, err)
	}
}

func TestMigrationDown_RefusedWithFrozenBoards(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','u',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'build', 0), ('u1', 'plan', 1)`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 11)
	if err == nil || !strings.Contains(err.Error(), "goose down from 12 would discard frozen boards: resume every frozen board, then retry") {
		t.Fatalf("DownTo(11) = %v; want the frozen-board refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 12 {
		t.Fatalf("version = %d, %v; want 12 after a refused downgrade", v, err)
	}
	var tables int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('board_state', 'board_state_seeded')`).Scan(&tables); err != nil || tables != 2 {
		t.Fatalf("board state tables after refused down = %d, err = %v; want 2", tables, err)
	}
}

func TestMigrationDown_BoardStateClean(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('u1','a/b','u',0,'serving','t')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'build', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `INSERT INTO board_state_seeded (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	if _, err := p.DownTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 11 {
		t.Fatalf("version = %d, %v; want 11", v, err)
	}
	var tables int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('board_state', 'board_state_seeded')`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("board state tables after clean down = %d, err = %v; want 0", tables, err)
	}
}

func TestMigrationDown_RefusedWithParentLinks(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision, parent_id)
		 VALUES ('c2','u1','build','story','child','normal','human','t','{}','','plan','ready',1,1,'c1')`); err != nil {
		t.Fatal(err)
	}
	p := downProvider(t, s)
	_, err := p.DownTo(ctx, 10)
	if err == nil || !strings.Contains(err.Error(), "goose down from 11 would discard parent links: clear them, then retry") {
		t.Fatalf("DownTo(10) = %v; want the parent refusal", err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 11 {
		t.Fatalf("version = %d, %v; want 11 after a refused downgrade", v, err)
	}
}

func TestMigrationDown_ParentClean(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	p := downProvider(t, s)
	if _, err := p.DownTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if v, err := p.GetDBVersion(ctx); err != nil || v != 10 {
		t.Fatalf("version = %d, %v; want 10", v, err)
	}
	var cols int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('cards') WHERE name = 'parent_id'`).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("parent_id columns after down = %d, err = %v; want 0", cols, err)
	}
	var indexes int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'cards_parent'`).Scan(&indexes); err != nil || indexes != 0 {
		t.Fatalf("cards_parent indexes after down = %d, err = %v; want 0", indexes, err)
	}
}

func TestParentForeignKeySetsNullOnDelete(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	insertProjectAndCard(t, s)
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision, parent_id)
		 VALUES ('c2','u1','build','story','child','normal','human','t','{}','','plan','ready',1,1,'c1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM cards WHERE id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	var parent sql.NullString
	if err := s.DB().QueryRowContext(ctx, `SELECT parent_id FROM cards WHERE id = 'c2'`).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if parent.Valid {
		t.Fatalf("parent_id = %q, want NULL after parent delete", parent.String)
	}
}

func TestMutate_AdvancesSeq(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)

	if seq, err := s.Seq(ctx); err != nil || seq != 0 {
		t.Fatalf("initial seq = %d, %v", seq, err)
	}
	var seen int64
	seq, err := s.Mutate(ctx, func(_ *sql.Tx, seq int64) error { seen = seq; return nil })
	if err != nil || seq != 1 || seen != 1 {
		t.Fatalf("Mutate seq = %d (fn saw %d), %v", seq, seen, err)
	}
	var committed []int64
	s.SetCommitted(func(seq int64) { committed = append(committed, seq) })
	seq, _ = s.Mutate(ctx, func(tx *sql.Tx, _ int64) error { return nil })
	if seq != 2 {
		t.Fatalf("second Mutate seq = %d", seq)
	}
	s.Mutate(ctx, func(*sql.Tx, int64) error { return errors.New("boom") })
	if len(committed) != 1 || committed[0] != 2 {
		t.Fatalf("committed = %v, want only the committed seq 2", committed)
	}
}

func TestMutate_FnErrorRollsBack(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	boom := errors.New("boom")
	_, err := s.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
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
	if _, err := s.DB().ExecContext(ctx, `DROP TABLE store_meta`); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err := s.Mutate(ctx, func(*sql.Tx, int64) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("expected advance seq error before fn; err=%v called=%v", err, called)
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
	_, err := s.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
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
	if _, err := s.Mutate(ctx, func(*sql.Tx, int64) error { return nil }); err == nil {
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
	runMigrations = func(context.Context, *sql.DB) (int64, int64, error) { return 0, 0, errors.New("bad migration") }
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
	if _, _, err := gooseUp(context.Background(), nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestGooseUp_VersionError(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, _, err := gooseUp(context.Background(), db); err == nil {
		t.Fatal("expected error on closed db")
	}
}

func TestGooseUp_UpError(t *testing.T) {
	orig := migrationFS
	t.Cleanup(func() { migrationFS = orig })
	migrationFS = fstest.MapFS{"00001_bad.sql": {Data: []byte("-- +goose Up\nNOT SQL;\n")}}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, _, err := gooseUp(context.Background(), db); err == nil {
		t.Fatal("expected error from a bad migration")
	}
}
