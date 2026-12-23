package cards

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

func TestRestart_ToActionFromDone(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	var all int
	f.svc.SetSlotNotifier(func() { all++ })
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "no card branch to land: facts.branch is not set"})
	if c := f.position(t, id); c.Position != (Position{"ship", Done}) || !c.Failed {
		t.Fatalf("failed land = %+v", c)
	}
	got, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true})
	must(t, err)
	if got.Position != (Position{"ship", Ready}) || got.Failed || got.Attempts != 0 || got.Step != 0 || f.free(t) != 1 {
		t.Errorf("restart to action = %+v free %d", got, f.free(t))
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["to"] != "action" || r[0]["fact_keys"] == nil ||
		len(r[0]["fact_keys"].([]any)) != 0 {
		t.Errorf("card restarted = %v", r)
	}
	if all != 0 {
		t.Errorf("restart of a card holding no slot woke every project %d times", all)
	}
	if r := f.records(t, "workspace released"); len(r) == 0 {
		t.Error("restart to action must release the workspace")
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], "restart@") ||
		!strings.Contains(ev[len(ev)-1], `"from_sub_column":"done"`) || !strings.Contains(ev[len(ev)-1], `"to":"action"`) {
		t.Errorf("events = %v", ev)
	}

	// ToAction outside done is the same move as a plain restart, and frees the agent slot.
	f2 := agentFixture(t, 1)
	var woken int
	f2.svc.SetSlotNotifier(func() { woken++ })
	id2 := f2.at(t, "build")
	must(t, f2.svc.Start(ctx, id2))
	f2.exec(t, `UPDATE cards SET attempts = 1 WHERE id = ?`, id2)
	job = f2.dispatch(t, id2)
	f2.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	if c := f2.position(t, id2); !c.Failed || c.Position != (Position{"build", Doing}) {
		t.Fatalf("failed action = %+v", c)
	}
	got, err = f2.svc.Restart(ctx, id2, RestartRequest{ToAction: true})
	must(t, err)
	if got.Position != (Position{"build", Ready}) || got.Failed || got.Attempts != 0 || f2.free(t) != 1 {
		t.Errorf("restart outside done = %+v free %d", got, f2.free(t))
	}
	if ev := f2.events(t, id2); !strings.Contains(ev[len(ev)-1], `"from_sub_column":"doing"`) || !strings.Contains(ev[len(ev)-1], `"to":"action"`) {
		t.Errorf("events = %v", ev)
	}
	if r := f2.records(t, "slot released"); len(r) != 1 || woken != 1 {
		t.Errorf("restart to action: slot released = %v wakeAll = %d", r, woken)
	}
}

func TestRestart_PublishRetryKeepsWorkspace(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	var all int
	f.svc.SetSlotNotifier(func() { all++ })
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	job = f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	if c := f.position(t, id); c.Position != (Position{"check", Done}) || !c.Failed {
		t.Fatalf("exhausted publish = %+v", c)
	}
	before := f.free(t)
	got, err := f.svc.Restart(ctx, id, RestartRequest{})
	must(t, err)
	if got.Position != (Position{"check", Done}) || got.Failed || got.Attempts != 0 || f.free(t) != before {
		t.Errorf("publish retry = %+v free %d", got, f.free(t))
	}
	if len(f.records(t, "workspace released")) != 0 {
		t.Error("a publish retry keeps the workspace")
	}
	if all != 0 {
		t.Errorf("a publish retry held no slot but woke every project %d times", all)
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["to"] != "publish" || r[0]["sub_column"] != Done {
		t.Errorf("card restarted = %v", r)
	}
	if ev := f.events(t, id); !strings.Contains(ev[len(ev)-1], `"to":"publish"`) {
		t.Errorf("events = %v", ev)
	}
	again := f.dispatch(t, id)
	if again.Step != "publish" || again.Dir != job.Dir || again.Kind != execute.KindCommand {
		t.Errorf("redispatch = %+v", again)
	}
}

func TestRestart_FactsAreMerged(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	f.exec(t, `UPDATE cards SET facts = '{"branch":"card-1","keep":"yes"}' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1})
	const secret = "fact-value-that-must-not-be-logged"
	got, err := f.svc.Restart(ctx, id, RestartRequest{Facts: map[string]string{"branch": "card-2", "token": secret}})
	must(t, err)
	if got.Facts["branch"] != "card-2" || got.Facts["keep"] != "yes" || got.Facts["token"] != secret || got.Position != (Position{"ship", Done}) {
		t.Errorf("facts = %v position %+v", got.Facts, got.Position)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-2], `restart@`) || !strings.Contains(ev[len(ev)-2], `"to":"publish"`) ||
		strings.Contains(ev[len(ev)-2], `"facts"`) ||
		!strings.HasPrefix(ev[len(ev)-1], `facts@`) || !strings.Contains(ev[len(ev)-1], `"keys":["branch","token"]`) ||
		!strings.Contains(ev[len(ev)-1], `"source":"restart"`) {
		t.Errorf("events = %v", ev)
	}
	recs := f.records(t, "card restarted")
	if len(recs) != 1 || recs[0]["to"] != "publish" || !reflect.DeepEqual(recs[0]["fact_keys"], []any{"branch", "token"}) {
		t.Errorf("card restarted = %v", recs)
	}
	if strings.Contains(f.logs.String(), secret) || strings.Contains(f.logs.String(), "card-2") {
		t.Error("the restart log must carry fact keys only, never values")
	}

	// Facts merge on a restart outside done in the same write that clears failed.
	f2 := runFixture(t, 1)
	id2 := f2.at(t, "check")
	f2.exec(t, `UPDATE cards SET facts = '{"old":"kept"}' WHERE id = ?`, id2)
	must(t, f2.svc.Start(ctx, id2))
	f2.exec(t, `UPDATE cards SET attempts = 1 WHERE id = ?`, id2)
	job = f2.dispatch(t, id2)
	f2.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	got, err = f2.svc.Restart(ctx, id2, RestartRequest{Facts: map[string]string{"branch": "card-9"}})
	must(t, err)
	if got.Position != (Position{"check", Ready}) || got.Facts["old"] != "kept" || got.Facts["branch"] != "card-9" || f2.free(t) != 1 {
		t.Errorf("restart with facts = %+v free %d", got, f2.free(t))
	}
	if r := f2.records(t, "card restarted"); len(r) != 1 || r[0]["to"] != "action" || !reflect.DeepEqual(r[0]["fact_keys"], []any{"branch"}) {
		t.Errorf("card restarted = %v", r)
	}
	if ev := f2.events(t, id2); !strings.HasPrefix(ev[len(ev)-2], `restart@`) || strings.Contains(ev[len(ev)-2], `"facts"`) ||
		!strings.HasPrefix(ev[len(ev)-1], `facts@`) || !strings.Contains(ev[len(ev)-1], `"keys":["branch"]`) ||
		!strings.Contains(ev[len(ev)-1], `"source":"restart"`) {
		t.Errorf("events = %v", ev)
	}
}

func TestRestart_Errors(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	other := f.at(t, "intake")
	if _, err := f.svc.Restart(ctx, "abc", RestartRequest{}); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	if _, err := f.svc.Restart(ctx, other, RestartRequest{}); !errors.Is(err, ErrNotFailed) {
		t.Errorf("not failed: %v", err)
	}
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1})

	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE ON cards WHEN NEW.facts != OLD.facts BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Restart(ctx, id, RestartRequest{Facts: map[string]string{"branch": "card-2"}}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("fact merge update: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)

	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true}); !errors.Is(err, ErrNotFailed) {
		t.Errorf("raced restart to action: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)

	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE ON workspaces BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("requeue release: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)

	if c := f.position(t, id); !c.Failed || c.Position != (Position{"ship", Done}) || f.free(t) != 0 {
		t.Errorf("failed restarts changed the card: %+v free %d", c, f.free(t))
	}
}

func TestRestart_ColumnGone(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	id := f.submitted(t)
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, id)
	f.useBoard(t, "id: build\nversion: 1\nentry: check\ncolumns:\n  - id: check\n    wip: 1\n")
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); !errors.Is(err, ErrWrongPosition) ||
		!strings.Contains(err.Error(), "intake") || !strings.Contains(err.Error(), `board "build"`) ||
		!strings.Contains(err.Error(), "harness move") {
		t.Errorf("column gone: %v", err)
	}
	if c := f.position(t, id); !c.Failed || c.Position != (Position{"intake", Ready}) {
		t.Errorf("refused restart changed the card: %+v", c)
	}

	f.defs.d.Board.Errors = []string{"broken"}
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); err != nil {
		t.Errorf("invalid board still restarts: %v", err)
	}
	f.defs.d.Board.Errors = nil
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, id)
	f.defs.err = errors.New("gone")
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); err != nil {
		t.Errorf("unloadable board still restarts: %v", err)
	}
	f.defs.err = nil
}
