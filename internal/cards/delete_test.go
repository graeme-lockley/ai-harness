package cards

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *fixture) insertRun(t *testing.T, id, cardID, kind string, outcome any) {
	t.Helper()
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt,
		started_at, ended_at, outcome, exit_code, summary, log, model)
		VALUES (?, ?, ?, 'intake', 'action', ?, 1, '2026-12-20T08:00:00Z', '2026-12-20T08:01:00Z',
		        ?, 0, '', '/runs/log.log', '')`, id, cardID, projectID, kind, outcome)
}

func TestDeleteRemovesDraftAndItsEvents(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 1 {
		t.Fatalf("events before delete = %d", n)
	}
	if err := f.svc.Delete(ctx, c.ID[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, c.ID); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("Get after delete = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 0 {
		t.Errorf("events after delete = %d", n)
	}
}

func TestDeleteRemovesCardInFlow(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	positions := []Position{
		{"intake", Ready},
		{"intake", Doing},
		{"intake", Done},
		{"intake", Published},
	}
	for i, pos := range positions {
		c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Submit(ctx, c.ID); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE cards SET column_id = ?, sub_column = ? WHERE id = ?`, pos.Column, pos.SubColumn, c.ID)
		f.insertRun(t, "flow-run-"+string(rune('a'+i)), c.ID, "action", "ok")
		if err := f.svc.Delete(ctx, c.ID); err != nil {
			t.Fatalf("Delete in %+v = %v", pos, err)
		}
		if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 0 {
			t.Errorf("%+v: card row after delete = %d", pos, n)
		}
		if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 0 {
			t.Errorf("%+v: events after delete = %d", pos, n)
		}
		if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 0 {
			t.Errorf("%+v: runs after delete = %d", pos, n)
		}
	}
}

func TestDeleteRemovesFailedClosedAndStrandedCards(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name, column string
		sub          any
		failed       int
	}{
		{"failed", "intake", Doing, 1},
		{"closed", Closed, nil, 0},
		{"stranded", Stranded, nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			id := f.submitted(t)
			f.exec(t, `UPDATE cards SET column_id = ?, sub_column = ?, failed = ? WHERE id = ?`, tc.column, tc.sub, tc.failed, id)
			f.insertRun(t, "run-1", id, "action", "stuck")
			if err := f.svc.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, id); n != 0 {
				t.Errorf("card row after delete = %d", n)
			}
			if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id); n != 0 {
				t.Errorf("runs after delete = %d", n)
			}
		})
	}
}

func TestDeleteAdvancesSeqAndNotifies(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var notified []string
	f.svc.SetNotifier(func(projectID string) { notified = append(notified, projectID) })
	if err := f.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	after, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Errorf("seq = %d, want > %d", after, before)
	}
	if len(notified) != 1 || notified[0] != projectID {
		t.Errorf("notified = %v", notified)
	}
}

func TestDeleteLogsCardDeleted(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ntitle: Secret draft\n---\nBody that must not be logged\n")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'intake', sub_column = 'doing' WHERE id = ?`, c.ID)
	if err := f.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	recs := f.records(t, "card deleted")
	if len(recs) != 1 || recs[0]["level"] != "INFO" || recs[0]["project"] != "acme/tools" ||
		recs[0]["board"] != "build" || recs[0]["card"] != c.ID || recs[0]["column"] != "intake" {
		t.Errorf("card deleted = %v", recs)
	}
	if len(recs) == 1 {
		for k := range recs[0] {
			switch k {
			case "time", "level", "msg", "project", "board", "card", "column":
			default:
				t.Errorf("unexpected field %q in %v", k, recs[0])
			}
		}
	}
	if strings.Contains(f.logs.String(), "Secret draft") || strings.Contains(f.logs.String(), "must not be logged") {
		t.Error("card content must not be logged")
	}
}

func TestDeleteReleasesWorkspaceAndSlot(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	id := f.at(t, "build")
	if err := f.svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if f.free(t) != 0 || f.freeSlots(t) != 0 {
		t.Fatalf("before delete: free workspaces=%d slots=%d", f.free(t), f.freeSlots(t))
	}
	var all, notified int
	f.svc.SetSlotNotifier(func() { all++ })
	f.svc.SetNotifier(func(string) { notified++ })
	if err := f.svc.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if f.free(t) != 1 || f.freeSlots(t) != 1 {
		t.Errorf("after delete: free workspaces=%d slots=%d", f.free(t), f.freeSlots(t))
	}
	if all != 1 || notified != 1 {
		t.Errorf("wakeAll = %d notify = %d", all, notified)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id); n != 0 {
		t.Errorf("workspace still bound = %d", n)
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["card"] != id || r[0]["slot"] != float64(0) {
		t.Errorf("slot released = %v", r)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["card"] != id || r[0]["workspace"] != "ws1" {
		t.Errorf("workspace released = %v", r)
	}
}

func TestDeleteLeavesRunLogFiles(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	logPath := filepath.Join(t.TempDir(), "runs", "acme", "tools", "log.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("run log\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := f.submitted(t)
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		VALUES ('r1', ?, ?, 'intake', 'action', 'action', 1, 't', ?)`, id, projectID, logPath)
	if err := f.svc.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Errorf("run log file after delete: %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id); n != 0 {
		t.Errorf("runs after delete = %d", n)
	}
}

func TestDeleteRefusesRunningCard(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	if err := f.svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t, id)
	before, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = f.svc.Delete(ctx, id)
	if !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "is running action") {
		t.Fatalf("Delete running = %v, want ErrRunning", err)
	}
	if _, err := f.svc.Get(ctx, id); err != nil {
		t.Errorf("running card after refused delete = %v", err)
	}
	after, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("seq changed from %d to %d on refused delete", before, after)
	}
}

func TestDeleteRefusesCardWithLandHistory(t *testing.T) {
	ctx := context.Background()
	for _, outcome := range []any{"ok", "stuck", "interrupted", nil} {
		f := newFixture(t)
		id := f.submitted(t)
		// An open dependant would refuse with ErrDependedOn; land history must win.
		dep := f.submitted(t)
		f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+id+`"]}`, dep)
		f.insertRun(t, "land-1", id, "land", outcome)
		err := f.svc.Delete(ctx, id)
		if !errors.Is(err, ErrLanded) || !strings.Contains(err.Error(), "has land history") {
			t.Fatalf("Delete with land outcome %v = %v, want ErrLanded", outcome, err)
		}
		if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, id); n != 1 {
			t.Errorf("card row after refusal = %d", n)
		}
		if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id); n != 1 {
			t.Errorf("runs after refusal = %d", n)
		}
	}
}

func TestDeleteRefusesWhenAnOpenCardDependsOnIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ndepends_on: [\"" + a.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	err = f.svc.Delete(ctx, a.ID)
	if !errors.Is(err, ErrDependedOn) || !strings.Contains(err.Error(), b.ID) {
		t.Fatalf("Delete with dependant = %v, want ErrDependedOn naming %s", err, b.ID)
	}
	if _, err := f.svc.Get(ctx, a.ID); err != nil {
		t.Errorf("card after refused delete = %v", err)
	}
}

func TestDeleteAllowsWhenOnlyClosedCardsDependOnIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ndepends_on: [\"" + a.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	// Close the dependant directly: the fixture has no verb for a holding column.
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, b.ID)
	if err := f.svc.Delete(ctx, a.ID); err != nil {
		t.Fatalf("Delete with only a closed dependant = %v", err)
	}
	if _, err := f.svc.Get(ctx, a.ID); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("card after delete = %v", err)
	}
}

func TestDeleteRefusesAmbiguousAndUnknownRef(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, "0000000"); !errors.Is(err, ErrAmbiguousCard) {
		t.Errorf("ambiguous = %v", err)
	}
	if err := f.svc.Delete(ctx, "ffff"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown = %v", err)
	}
}

func TestDeleteRefusesWhenTheCardVanishesUnderTheLock(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.insertRun(t, "r1", c.ID, "action", "ok")
	f.exec(t, `CREATE TRIGGER race BEFORE DELETE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	err = f.svc.Delete(ctx, c.ID)
	if !errors.Is(err, ErrCardNotFound) || !strings.Contains(err.Error(), "vanished under the lock") {
		t.Fatalf("vanished delete = %v, want ErrCardNotFound", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after vanished delete = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("events after vanished delete = %d, want rolled back", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("runs after vanished delete = %d, want rolled back", n)
	}
}

func TestDeleteSurfacesDependantLookupFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	// A second row whose fields are not JSON cannot be resolved by the dependant scan.
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, a.ID)
	if err := f.svc.Delete(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "card "+a.ID+" fields") {
		t.Fatalf("Delete with unparsable board row = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
}

func TestDeleteSurfacesWorkspaceReleaseFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO workspaces (project_id, name, dir, card_id) VALUES (?, 'w1', '/tmp/w1', ?)`, projectID, c.ID)
	f.insertRun(t, "r1", c.ID, "action", "ok")
	f.exec(t, `CREATE TRIGGER no_release BEFORE UPDATE ON workspaces BEGIN SELECT RAISE(ABORT, 'release failed'); END`)
	err = f.svc.Delete(ctx, c.ID)
	if err == nil || !strings.Contains(err.Error(), "release failed") {
		t.Fatalf("Delete with release failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("runs after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("workspace binding after refusal = %d", n)
	}
}

func TestDeleteSurfacesLandHistoryLookupFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	old := hasLandRun
	hasLandRun = func(context.Context, *sql.DB, string) (bool, error) { return false, errors.New("land lookup failed") }
	t.Cleanup(func() { hasLandRun = old })
	err = f.svc.Delete(ctx, c.ID)
	if err == nil || !strings.Contains(err.Error(), "land lookup failed") {
		t.Fatalf("Delete with land-history lookup failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
}

func TestDeleteSurfacesRunDeleteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.insertRun(t, "r1", c.ID, "action", "ok")
	f.exec(t, `INSERT INTO workspaces (project_id, name, dir, card_id) VALUES (?, 'w1', '/tmp/w1', ?)`, projectID, c.ID)
	f.exec(t, `CREATE TRIGGER no_runs BEFORE DELETE ON runs BEGIN SELECT RAISE(ABORT, 'run delete nope'); END`)
	err = f.svc.Delete(ctx, c.ID)
	if err == nil || !strings.Contains(err.Error(), "run delete nope") {
		t.Fatalf("Delete with the run delete failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("runs after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("workspace release was not rolled back: %d", n)
	}
}

func TestDeleteSurfacesEventDeleteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.insertRun(t, "r1", c.ID, "action", "ok")
	f.exec(t, `CREATE TRIGGER no_delete_events BEFORE DELETE ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	err = f.svc.Delete(ctx, c.ID)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("Delete with the event delete failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("runs delete was not rolled back: %d", n)
	}
}

func TestDeleteSurfacesCardDeleteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.insertRun(t, "r1", c.ID, "action", "ok")
	f.exec(t, `CREATE TRIGGER no_card_delete BEFORE DELETE ON cards BEGIN SELECT RAISE(ABORT, 'card delete nope'); END`)
	err = f.svc.Delete(ctx, c.ID)
	if err == nil || !strings.Contains(err.Error(), "card delete nope") {
		t.Fatalf("Delete with the card delete failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("runs delete was not rolled back: %d", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 1 {
		t.Errorf("events delete was not rolled back: %d", n)
	}
}
