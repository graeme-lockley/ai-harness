package boardstate

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func exec(t *testing.T, s *store.Store, q string, args ...any) {
	t.Helper()
	if _, err := s.DB().ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func insertProject(t *testing.T, s *store.Store, id, name string) {
	t.Helper()
	exec(t, s,
		`INSERT INTO projects (id, name, url, position, state, created_at) VALUES (?, ?, ?, 0, 'serving', 't')`,
		id, name, "https://github.com/"+name)
}

func insertCard(t *testing.T, s *store.Store, id, projectID, board string, runID any) {
	t.Helper()
	exec(t, s,
		`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision, run_id)
		 VALUES (?, ?, ?, 'story', 't', 'normal', 'human', 't', '{}', '', 'doing', 'doing', 0, 1, ?)`,
		id, projectID, board, runID)
}

func mustStates(t *testing.T, svc *Service) map[Key]bool {
	t.Helper()
	got, err := svc.States(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestBoardStateSeedSeedsServedBoardsActiveOnce(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	insertProject(t, s, "u2", "other/tools")
	svc := New(s)
	keys := []Key{{ProjectID: "u1", Board: "build"}, {ProjectID: "u1", Board: "plan"}, {ProjectID: "u2", Board: "build"}}
	if err := svc.Seed(ctx, keys); err != nil {
		t.Fatal(err)
	}
	want := map[Key]bool{
		{ProjectID: "u1", Board: "build"}: false,
		{ProjectID: "u1", Board: "plan"}:  false,
		{ProjectID: "u2", Board: "build"}: false,
	}
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after seed = %v, want %v", got, want)
	}
	var markers int
	if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM board_state_seeded`).Scan(&markers); err != nil || markers != 1 {
		t.Fatalf("markers = %d, %v; want 1", markers, err)
	}
	// A later freeze survives a second seed and the marker prevents seeding new keys.
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.Seed(ctx, append(keys, Key{ProjectID: "u2", Board: "plan"})); err != nil {
		t.Fatal(err)
	}
	want[Key{ProjectID: "u1", Board: "build"}] = true
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after second seed = %v, want %v", got, want)
	}
}

func TestBoardStateSyncTracksFirstSeenBoards(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	insertProject(t, s, "u2", "other/tools")
	svc := New(s)
	// Before the marker exists Sync changes nothing and does not seed.
	if err := svc.Sync(ctx, "u1", []string{"build"}); err != nil {
		t.Fatal(err)
	}
	if got := mustStates(t, svc); len(got) != 0 {
		t.Fatalf("pre-seed sync wrote %v", got)
	}
	if err := svc.Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}, {ProjectID: "u2", Board: "build"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx, "u1", []string{"build", "plan"}); err != nil {
		t.Fatal(err)
	}
	want := map[Key]bool{
		{ProjectID: "u1", Board: "build"}: true,
		{ProjectID: "u1", Board: "plan"}:  true,
		{ProjectID: "u2", Board: "build"}: false,
	}
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after adding a board = %v, want %v", got, want)
	}
	// Disappearance deletes the row; re-adding starts frozen even though it was active before.
	if err := svc.Sync(ctx, "u1", []string{"plan"}); err != nil {
		t.Fatal(err)
	}
	want = map[Key]bool{
		{ProjectID: "u1", Board: "plan"}:  true,
		{ProjectID: "u2", Board: "build"}: false,
	}
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after disappearing board = %v, want %v", got, want)
	}
	if err := svc.Sync(ctx, "u1", []string{"plan", "build"}); err != nil {
		t.Fatal(err)
	}
	want[Key{ProjectID: "u1", Board: "build"}] = true
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after re-adding a board = %v, want %v", got, want)
	}
	// A new project's board starts frozen, while a staying active board keeps false.
	if err := svc.Sync(ctx, "u2", []string{"build", "plan"}); err != nil {
		t.Fatal(err)
	}
	want[Key{ProjectID: "u2", Board: "plan"}] = true
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after syncing u2 = %v, want %v", got, want)
	}
	// No loaded boards removes every row for the project.
	if err := svc.Sync(ctx, "u1", nil); err != nil {
		t.Fatal(err)
	}
	want = map[Key]bool{
		{ProjectID: "u2", Board: "build"}: false,
		{ProjectID: "u2", Board: "plan"}:  true,
	}
	if got := mustStates(t, svc); !reflect.DeepEqual(got, want) {
		t.Fatalf("after syncing no boards = %v, want %v", got, want)
	}
}

func TestBoardStatePersistsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "harness.db")
	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	insertProject(t, s, "u1", "acme/tools")
	svc := New(s)
	if err := svc.Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}, {ProjectID: "u1", Board: "plan"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	svc2 := New(s2)
	want := map[Key]bool{
		{ProjectID: "u1", Board: "build"}: true,
		{ProjectID: "u1", Board: "plan"}:  false,
	}
	if got := mustStates(t, svc2); !reflect.DeepEqual(got, want) {
		t.Fatalf("after reopen = %v, want %v", got, want)
	}
	// The marker survived, so a seed does not reactivate the frozen board and Sync adds new
	// boards frozen.
	if err := svc2.Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc2.Sync(ctx, "u1", []string{"build", "plan", "review"}); err != nil {
		t.Fatal(err)
	}
	want[Key{ProjectID: "u1", Board: "review"}] = true
	if got := mustStates(t, svc2); !reflect.DeepEqual(got, want) {
		t.Fatalf("after reopen sync = %v, want %v", got, want)
	}
}

func TestBoardStateSetReportsStatesAndInFlight(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	insertProject(t, s, "u2", "other/tools")
	insertCard(t, s, "c1", "u1", "build", "run-1")
	insertCard(t, s, "c2", "u1", "build", nil)
	insertCard(t, s, "c3", "u1", "plan", "run-2")
	insertCard(t, s, "c4", "u2", "build", "run-3")
	svc := New(s)
	keys := []Key{
		{ProjectID: "u1", Board: "build"},
		{ProjectID: "u1", Board: "plan"},
		{ProjectID: "u2", Board: "build"},
	}
	got, err := svc.Set(ctx, keys, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Key: keys[0], Frozen: true, InFlight: 1},
		{Key: keys[1], Frozen: true, InFlight: 1},
		{Key: keys[2], Frozen: true, InFlight: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Set = %+v, want %+v", got, want)
	}
	// Resuming one board leaves the rest frozen.
	got, err = svc.Set(ctx, []Key{keys[0]}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []Entry{{Key: keys[0], Frozen: false, InFlight: 1}}) {
		t.Fatalf("resume = %+v", got)
	}
	states := mustStates(t, svc)
	if states[keys[0]] || !states[keys[1]] || !states[keys[2]] {
		t.Fatalf("states = %v", states)
	}
	// Clearing run_id removes the card from the in-flight count.
	exec(t, s, `UPDATE cards SET run_id = NULL WHERE id = 'c1'`)
	got, err = svc.Set(ctx, []Key{keys[0]}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].InFlight != 0 || got[0].Frozen {
		t.Fatalf("after clearing run_id = %+v", got)
	}
	empty, err := svc.Set(ctx, nil, true)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty Set = %v, %v", empty, err)
	}
}

func TestBoardStateSetCommitsNewSeq(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	var committed []int64
	s.SetCommitted(func(seq int64) { committed = append(committed, seq) })
	svc := New(s)
	if seq, err := s.Seq(ctx); err != nil || seq != 0 {
		t.Fatalf("initial seq = %d, %v", seq, err)
	}
	keys := []Key{{ProjectID: "u1", Board: "build"}, {ProjectID: "u1", Board: "plan"}}
	if _, err := svc.Set(ctx, keys[:1], true); err != nil {
		t.Fatal(err)
	}
	if seq, err := s.Seq(ctx); err != nil || seq != 1 {
		t.Fatalf("seq after one key = %d, %v; want 1", seq, err)
	}
	if _, err := svc.Set(ctx, keys, false); err != nil {
		t.Fatal(err)
	}
	if seq, err := s.Seq(ctx); err != nil || seq != 2 {
		t.Fatalf("seq after two keys = %d, %v; want 2", seq, err)
	}
	if !reflect.DeepEqual(committed, []int64{1, 2}) {
		t.Fatalf("committed = %v, want [1 2]", committed)
	}
}

func TestBoardStateSetLeavesCardsAndEventsUntouched(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	insertCard(t, s, "c1", "u1", "build", nil)
	exec(t, s, `UPDATE cards SET facts = '{"branch":"b"}', body = 'card body' WHERE id = 'c1'`)
	exec(t, s, `INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES ('c1', 1, 'created', 't', '{}')`)
	exec(t, s, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, outcome, log) VALUES ('r1','c1','u1','build','action','action',1,'t','ok','l')`)
	cardBefore := ""
	if err := s.DB().QueryRowContext(ctx,
		`SELECT id || '|' || title || '|' || body || '|' || facts || '|' || column_id || '|' || COALESCE(sub_column,'') || '|' || revision || '|' || COALESCE(run_id,'') || '|' || failed || '|' || attempts FROM cards WHERE id = 'c1'`).Scan(&cardBefore); err != nil {
		t.Fatal(err)
	}
	eventsBefore := ""
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) || '|' || COALESCE(MAX(id),0) || '|' || COALESCE(MAX(seq),0) || '|' || COALESCE(MAX(detail),'') FROM card_events`).Scan(&eventsBefore); err != nil {
		t.Fatal(err)
	}
	runsBefore := ""
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) || '|' || COALESCE(MAX(id),'') FROM runs`).Scan(&runsBefore); err != nil {
		t.Fatal(err)
	}
	svc := New(s)
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, false); err != nil {
		t.Fatal(err)
	}
	cardAfter, eventsAfter, runsAfter := "", "", ""
	if err := s.DB().QueryRowContext(ctx,
		`SELECT id || '|' || title || '|' || body || '|' || facts || '|' || column_id || '|' || COALESCE(sub_column,'') || '|' || revision || '|' || COALESCE(run_id,'') || '|' || failed || '|' || attempts FROM cards WHERE id = 'c1'`).Scan(&cardAfter); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) || '|' || COALESCE(MAX(id),0) || '|' || COALESCE(MAX(seq),0) || '|' || COALESCE(MAX(detail),'') FROM card_events`).Scan(&eventsAfter); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) || '|' || COALESCE(MAX(id),'') FROM runs`).Scan(&runsAfter); err != nil {
		t.Fatal(err)
	}
	if cardAfter != cardBefore || eventsAfter != eventsBefore || runsAfter != runsBefore {
		t.Fatalf("freeze changed store inputs:\ncard %q -> %q\nevents %q -> %q\nruns %q -> %q",
			cardBefore, cardAfter, eventsBefore, eventsAfter, runsBefore, runsAfter)
	}
}

func TestBoardStateStoreErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("seed marker query", func(t *testing.T) {
		s := openStore(t)
		exec(t, s, `DROP TABLE board_state_seeded`)
		if err := New(s).Seed(ctx, nil); err == nil {
			t.Fatal("expected seed error")
		}
	})
	t.Run("seed board insert", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `CREATE TRIGGER boom BEFORE INSERT ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if err := New(s).Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}}); err == nil {
			t.Fatal("expected seed insert error")
		}
	})
	t.Run("seed marker insert", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `CREATE TRIGGER boom BEFORE INSERT ON board_state_seeded BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if err := New(s).Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}}); err == nil {
			t.Fatal("expected marker insert error")
		}
	})
	t.Run("seed commit", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `CREATE TABLE commit_guard (pid TEXT REFERENCES projects(id) DEFERRABLE INITIALLY DEFERRED)`)
		exec(t, s, `CREATE TRIGGER commit_fail AFTER INSERT ON board_state BEGIN INSERT INTO commit_guard (pid) VALUES ('missing'); END`)
		if err := New(s).Seed(ctx, []Key{{ProjectID: "u1", Board: "build"}}); err == nil {
			t.Fatal("expected seed commit error")
		}
	})
	t.Run("seed closed store", func(t *testing.T) {
		s := openStore(t)
		s.Close()
		if err := New(s).Seed(ctx, nil); err == nil {
			t.Fatal("expected seed closed-store error")
		}
	})
	t.Run("sync marker query", func(t *testing.T) {
		s := openStore(t)
		exec(t, s, `DROP TABLE board_state_seeded`)
		if err := New(s).Sync(ctx, "u1", nil); err == nil {
			t.Fatal("expected sync marker query error")
		}
	})
	t.Run("sync delete all", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `INSERT INTO board_state_seeded (id) VALUES (1)`)
		exec(t, s, `INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'build', 1)`)
		exec(t, s, `CREATE TRIGGER boom BEFORE DELETE ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if err := New(s).Sync(ctx, "u1", nil); err == nil {
			t.Fatal("expected sync delete error")
		}
	})
	t.Run("sync delete vanished", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `INSERT INTO board_state_seeded (id) VALUES (1)`)
		exec(t, s, `INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'old', 1)`)
		exec(t, s, `CREATE TRIGGER boom BEFORE DELETE ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if err := New(s).Sync(ctx, "u1", []string{"build"}); err == nil {
			t.Fatal("expected sync vanished delete error")
		}
	})
	t.Run("sync insert", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `INSERT INTO board_state_seeded (id) VALUES (1)`)
		exec(t, s, `CREATE TRIGGER boom BEFORE INSERT ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if err := New(s).Sync(ctx, "u1", []string{"build"}); err == nil {
			t.Fatal("expected sync insert error")
		}
	})
	t.Run("sync commit", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `INSERT INTO board_state_seeded (id) VALUES (1)`)
		exec(t, s, `CREATE TABLE commit_guard (pid TEXT REFERENCES projects(id) DEFERRABLE INITIALLY DEFERRED)`)
		exec(t, s, `CREATE TRIGGER commit_fail AFTER INSERT ON board_state BEGIN INSERT INTO commit_guard (pid) VALUES ('missing'); END`)
		if err := New(s).Sync(ctx, "u1", []string{"build"}); err == nil {
			t.Fatal("expected sync commit error")
		}
	})
	t.Run("set insert", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `CREATE TRIGGER boom BEFORE INSERT ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if _, err := New(s).Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
			t.Fatal("expected set insert error")
		}
	})
	t.Run("set update", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `INSERT INTO board_state (project_id, board, frozen) VALUES ('u1', 'build', 0)`)
		exec(t, s, `CREATE TRIGGER boom BEFORE UPDATE ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		if _, err := New(s).Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
			t.Fatal("expected set update error")
		}
	})
	t.Run("set count query", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `ALTER TABLE cards RENAME TO cards_old`)
		if _, err := New(s).Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
			t.Fatal("expected set count query error")
		}
	})
	t.Run("set commit", func(t *testing.T) {
		s := openStore(t)
		insertProject(t, s, "u1", "acme/tools")
		exec(t, s, `CREATE TABLE commit_guard (pid TEXT REFERENCES projects(id) DEFERRABLE INITIALLY DEFERRED)`)
		exec(t, s, `CREATE TRIGGER commit_fail AFTER INSERT ON board_state BEGIN INSERT INTO commit_guard (pid) VALUES ('missing'); END`)
		if _, err := New(s).Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
			t.Fatal("expected set commit error")
		}
	})
	t.Run("states query", func(t *testing.T) {
		s := openStore(t)
		exec(t, s, `DROP TABLE board_state`)
		if _, err := New(s).States(ctx); err == nil {
			t.Fatal("expected states query error")
		}
	})
	t.Run("states scan", func(t *testing.T) {
		s := openStore(t)
		exec(t, s, `DROP TABLE board_state`)
		exec(t, s, `CREATE VIEW board_state AS SELECT 'u1' AS project_id, 'build' AS board, 'bad' AS frozen`)
		if _, err := New(s).States(ctx); err == nil {
			t.Fatal("expected states scan error")
		}
	})
	t.Run("closed store errors", func(t *testing.T) {
		s := openStore(t)
		s.Close()
		svc := New(s)
		if _, err := svc.States(ctx); err == nil {
			t.Error("States on closed store should fail")
		}
		if err := svc.Sync(ctx, "u1", nil); err == nil {
			t.Error("Sync on closed store should fail")
		}
		if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
			t.Error("Set on closed store should fail")
		}
	})
}

func TestBoardStateFrozenReadsFlagAndDefaultsFrozen(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	svc := New(s)
	// No stored row is the safe frozen default, even for a board of a known project.
	if frozen, err := svc.Frozen(ctx, s.DB(), "u1", "build"); err != nil || !frozen {
		t.Fatalf("missing row = %v, %v; want true, nil", frozen, err)
	}
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}, {ProjectID: "u1", Board: "plan"}}, true); err != nil {
		t.Fatal(err)
	}
	if frozen, err := svc.Frozen(ctx, s.DB(), "u1", "build"); err != nil || !frozen {
		t.Fatalf("frozen row = %v, %v; want true, nil", frozen, err)
	}
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, false); err != nil {
		t.Fatal(err)
	}
	// A stored active flag and an active transaction read both report false.
	var inTx bool
	if _, err := s.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		var err error
		inTx, err = svc.Frozen(ctx, tx, "u1", "build")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if inTx {
		t.Error("transaction read = true, want stored false")
	}
	if frozen, err := svc.Frozen(ctx, s.DB(), "u1", "build"); err != nil || frozen {
		t.Fatalf("active row = %v, %v; want false, nil", frozen, err)
	}
	if frozen, err := svc.Frozen(ctx, s.DB(), "u1", "plan"); err != nil || !frozen {
		t.Fatalf("still frozen row = %v, %v; want true, nil", frozen, err)
	}
	exec(t, s, `ALTER TABLE board_state RENAME TO board_state_old`)
	if _, err := svc.Frozen(ctx, s.DB(), "u1", "build"); err == nil {
		t.Fatal("expected read error")
	}
}

func TestFreeze_NotifiesOnFreezeAndResume(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	insertProject(t, s, "u2", "other/tools")
	svc := New(s)
	var got []string
	svc.SetNotifier(func(projectID string) { got = append(got, projectID) })
	keys := []Key{
		{ProjectID: "u1", Board: "build"},
		{ProjectID: "u1", Board: "plan"},
		{ProjectID: "u2", Board: "build"},
	}
	if _, err := svc.Set(ctx, keys, true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"u1", "u2"}) {
		t.Fatalf("freeze notified %v, want each project once", got)
	}
	got = nil
	if _, err := svc.Set(ctx, []Key{keys[0]}, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"u1"}) {
		t.Fatalf("resume notified %v, want [u1]", got)
	}
	got = nil
	if _, err := svc.Set(ctx, nil, true); err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("empty set notified %v", got)
	}
}

func TestFreeze_FailedMutationDoesNotNotify(t *testing.T) {
	ctx := context.Background()
	for name, setup := range map[string]func(*testing.T, *store.Store){
		"insert error": func(t *testing.T, s *store.Store) {
			exec(t, s, `CREATE TRIGGER boom BEFORE INSERT ON board_state BEGIN SELECT RAISE(ABORT, 'boom'); END`)
		},
		"commit error": func(t *testing.T, s *store.Store) {
			exec(t, s, `CREATE TABLE commit_guard (pid TEXT REFERENCES projects(id) DEFERRABLE INITIALLY DEFERRED)`)
			exec(t, s, `CREATE TRIGGER commit_fail AFTER INSERT ON board_state BEGIN INSERT INTO commit_guard (pid) VALUES ('missing'); END`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := openStore(t)
			insertProject(t, s, "u1", "acme/tools")
			setup(t, s)
			svc := New(s)
			var got []string
			svc.SetNotifier(func(projectID string) { got = append(got, projectID) })
			if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err == nil {
				t.Fatal("expected mutation error")
			}
			if len(got) != 0 {
				t.Fatalf("failed mutation notified %v", got)
			}
		})
	}
}

func TestFreeze_NilNotifierNoPanic(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	insertProject(t, s, "u1", "acme/tools")
	svc := New(s)
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, true); err != nil {
		t.Fatal(err)
	}
	svc.SetNotifier(nil)
	if _, err := svc.Set(ctx, []Key{{ProjectID: "u1", Board: "build"}}, false); err != nil {
		t.Fatal(err)
	}
	if frozen, err := svc.Frozen(ctx, s.DB(), "u1", "build"); err != nil || frozen {
		t.Fatalf("after resume = %v, %v; want false, nil", frozen, err)
	}
}
