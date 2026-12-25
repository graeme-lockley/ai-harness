package cards

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

const reworkBoard = `id: build
version: 1
entry: plan
columns:
  - id: plan
    wip: unlimited
    action: { type: agent, prompt: prompts/plan.md }
  - id: release
    wip: unlimited
    action: { type: agent, prompt: prompts/release.md }
    gates:
      - { id: sign, type: human }
    rework: { column: plan }
  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/build.md, attempts: 2 }
    rework: { column: plan }
  - id: rebase
    wip: unlimited
    action: { type: command, run: make }
    rework: { column: build, limit: 2 }
  - id: review
    wip: unlimited
    action: { type: agent, prompt: prompts/review.md }
    gates:
      - { id: quality, type: card, require: { sections: [Scope] } }
    rework: { column: build }
  - id: tight
    wip: 1
    action: { type: command, run: make }
  - id: bounce
    wip: unlimited
    action: { type: command, run: make }
    rework: { column: tight }
`

func reworkFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, reworkBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 3, Dir: "/ws", RunLogs: "/runs"})
	return f
}

func TestAnswer_FailReworksToEarlierColumn(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	var all int
	f.svc.SetSlotNotifier(func() { all++ })
	id := f.at(t, "release")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if c := f.position(t, id); c.Awaiting != "sign" || f.free(t) != 2 {
		t.Fatalf("before answer: %+v free %d", c, f.free(t))
	}
	before := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id)

	c, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: false, Note: "too vague"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Position != (Position{"plan", Ready}) || c.Step != 0 || c.Attempts != 0 || c.Failed || c.Slot != nil {
		t.Errorf("reworked card = %+v", c)
	}
	if c.Facts["rework_from"] != "release" || c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	if f.free(t) != 3 {
		t.Errorf("workspace not released: free %d", f.free(t))
	}
	if f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id) != before {
		t.Error("rework must not discard the run history")
	}
	ev := f.events(t, id)
	if len(ev) < 3 || !strings.HasPrefix(ev[len(ev)-2], "transition@") || !strings.Contains(ev[len(ev)-2], `"from":"release","from_sub_column":"doing"`) ||
		!strings.Contains(ev[len(ev)-2], `"sub_column":"ready","to":"plan"`) ||
		!strings.HasPrefix(ev[len(ev)-1], `rework@`) || !strings.Contains(ev[len(ev)-1], `"column":"release","count":1,"to":"plan"`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card reworked"); len(r) != 1 || r[0]["level"] != "INFO" || r[0]["card"] != id ||
		r[0]["column"] != "release" || r[0]["to"] != "plan" || r[0]["count"] != float64(1) {
		t.Errorf("card reworked = %v", r)
	}
	if r := f.records(t, "card moved"); len(r) == 0 || r[len(r)-1]["from"] != "release/doing" || r[len(r)-1]["to"] != "plan/ready" {
		t.Errorf("card moved = %v", r)
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["slot"] != float64(0) || all != 1 {
		t.Errorf("slot released = %v wakeAll = %d", r, all)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["card"] != id || r[0]["workspace"] != "ws1" {
		t.Errorf("workspace released = %v", r)
	}
	if r := f.records(t, "card answered"); len(r) != 1 || r[0]["column"] != "release" || r[0]["outcome"] != "fail" {
		t.Errorf("card answered = %v", r)
	}
}

func TestCheck_FailedCardGateReworks(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "review")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if c := f.position(t, id); c.Step != 1 || c.Slot == nil {
		t.Fatalf("before check: %+v", c)
	}

	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Position != (Position{"build", Ready}) || c.Step != 0 || c.Attempts != 0 || c.Failed || c.Slot != nil {
		t.Errorf("reworked card = %+v", c)
	}
	if c.Facts["rework_from"] != "review" || c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	if f.free(t) != 3 {
		t.Errorf("workspace not released: free %d", f.free(t))
	}
	if c.LastRun == nil || c.LastRun.Column != "review" || c.LastRun.Outcome != execute.Stuck ||
		c.LastRun.Summary != `section "Scope" is empty` {
		t.Errorf("the failed gate run is kept: %+v", c.LastRun)
	}
	ev := f.events(t, id)
	if !strings.HasPrefix(ev[len(ev)-2], "transition@") || !strings.HasPrefix(ev[len(ev)-1], `rework@`) ||
		!strings.Contains(ev[len(ev)-1], `"column":"review","count":1,"to":"build"`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card reworked"); len(r) != 1 || r[0]["column"] != "review" || r[0]["to"] != "build" || r[0]["count"] != float64(1) {
		t.Errorf("card reworked = %v", r)
	}
	if r := f.records(t, "card checked"); len(r) != 1 || r[0]["column"] != "review" || r[0]["step"] != "quality" {
		t.Errorf("card checked = %v", r)
	}
}

func TestComplete_StuckActionReworks(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1, Summary: "failed build"})
	if c := f.position(t, id); c.Attempts != 1 || c.Failed || c.Position.Column != "build" {
		t.Fatalf("first stuck stays to retry: %+v", c)
	}
	f.exec(t, `UPDATE workspaces SET freshen = 0`)
	job = f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1, Summary: "still broken"})
	c := f.position(t, id)
	if c.Position != (Position{"plan", Ready}) || c.Step != 0 || c.Attempts != 0 || c.Failed || c.Slot != nil {
		t.Errorf("reworked card = %+v", c)
	}
	if c.Facts["rework_from"] != "build" || c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	if f.free(t) != 3 {
		t.Errorf("workspace not released: free %d", f.free(t))
	}
	ev := f.events(t, id)
	if !strings.HasPrefix(ev[len(ev)-2], "transition@") || !strings.HasPrefix(ev[len(ev)-1], `rework@`) ||
		!strings.Contains(ev[len(ev)-1], `"column":"build","count":1,"to":"plan"`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card reworked"); len(r) != 1 || r[0]["column"] != "build" || r[0]["to"] != "plan" || r[0]["count"] != float64(1) {
		t.Errorf("card reworked = %v", r)
	}
	if r := f.records(t, "card moved"); len(r) == 0 || r[len(r)-1]["from"] != "build/doing" || r[len(r)-1]["to"] != "plan/ready" {
		t.Errorf("card moved = %v", r)
	}
	if strings.Contains(f.logs.String(), "failed build") || strings.Contains(f.logs.String(), "still broken") {
		t.Error("run summaries must not be logged")
	}
}

func TestRework_BoundedAtLimit(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "release")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	c, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: false, Note: "first"})
	must(t, err)
	if c.Position.Column != "plan" || c.Facts["rework_count"] != float64(1) {
		t.Fatalf("first hop = %+v facts %v", c.Position, c.Facts)
	}

	// Put the card back at the same human step for a second exhaustion.
	f.exec(t, `UPDATE cards SET column_id = 'release', sub_column = 'doing', step = 1, attempts = 0, failed = 0 WHERE id = ?`, id)
	c, err = f.svc.Answer(ctx, id, AnswerRequest{Pass: false, Note: "second"})
	must(t, err)
	if c.Position != (Position{"release", Doing}) || !c.Failed || c.Attempts != 1 {
		t.Errorf("second exhaustion must fail in place: %+v", c)
	}
	if c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `failed@`) || !strings.Contains(ev[len(ev)-1], `"attempts":1,"column":"release"`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "rework refused"); len(r) != 0 {
		t.Errorf("a spent limit is not a full target: %v", r)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["column"] != "release" || r[0]["attempts"] != float64(1) {
		t.Errorf("card failed = %v", r)
	}

	c, err = f.svc.Restart(ctx, id, RestartRequest{})
	must(t, err)
	if c.Position != (Position{"release", Ready}) || c.Failed || c.Attempts != 0 {
		t.Errorf("restart = %+v", c)
	}
	if c.Facts["rework_count"] != float64(1) || c.Facts["rework_from"] != "release" {
		t.Errorf("restart must keep the rework facts: %v", c.Facts)
	}
}

func TestRework_TargetFullFailsInPlace(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	blocker := f.at(t, "tight")
	_ = blocker
	id := f.at(t, "bounce")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})

	c := f.position(t, id)
	if c.Position != (Position{"bounce", Doing}) || !c.Failed || c.Attempts != 1 {
		t.Errorf("full target must fail in place: %+v", c)
	}
	if _, ok := c.Facts["rework_from"]; ok {
		t.Errorf("no rework facts on refusal: %v", c.Facts)
	}
	if _, ok := c.Facts["rework_count"]; ok {
		t.Errorf("no rework facts on refusal: %v", c.Facts)
	}
	if f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id) != 1 {
		t.Error("a refused rework keeps its workspace")
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `failed@`) || strings.Contains(strings.Join(ev, "\n"), "rework@") {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "rework refused"); len(r) != 1 || r[0]["level"] != "WARN" || r[0]["card"] != id ||
		r[0]["column"] != "bounce" || r[0]["to"] != "tight" {
		t.Errorf("rework refused = %v", r)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["card"] != id {
		t.Errorf("card failed = %v", r)
	}

	c, err := f.svc.Restart(ctx, id, RestartRequest{})
	must(t, err)
	if c.Position != (Position{"bounce", Ready}) || c.Failed || c.Attempts != 0 {
		t.Errorf("restart = %+v", c)
	}
	if f.free(t) != 3 {
		t.Errorf("restart releases the workspace: free %d", f.free(t))
	}
}

func TestRework_LogsInfoWithoutNote(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	id := f.at(t, "release")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	const note = "secret human note that must stay out of logs"
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Note: note})
	must(t, err)
	if strings.Contains(f.logs.String(), note) {
		t.Error("the failure note must not be logged")
	}
	if r := f.records(t, "card reworked"); len(r) != 1 ||
		r[0]["level"] != "INFO" || r[0]["card"] != id || r[0]["column"] != "release" ||
		r[0]["to"] != "plan" || r[0]["count"] != float64(1) {
		t.Errorf("card reworked = %v", r)
	}
	for _, msg := range []string{"card reworked", "card answered", "card moved"} {
		for _, rec := range f.records(t, msg) {
			if _, ok := rec["note"]; ok {
				t.Errorf("%s logged a note: %v", msg, rec)
			}
			if _, ok := rec["facts"]; ok {
				t.Errorf("%s logged fact values: %v", msg, rec)
			}
			if _, ok := rec["body"]; ok {
				t.Errorf("%s logged the body: %v", msg, rec)
			}
		}
	}
}

func TestRework_Errors(t *testing.T) {
	ctx := context.Background()
	f := reworkFixture(t)
	f.svc.SetWorkspaces(Workspaces{Agents: 20, Dir: "/ws", RunLogs: "/runs"})
	setup := func(t *testing.T) string {
		t.Helper()
		id := f.at(t, "release")
		must(t, f.svc.Start(ctx, id))
		job := f.dispatch(t, id)
		f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
		return id
	}

	// reworkTo's second definitions lookup fails.
	id := setup(t)
	f.defs.lookups, f.defs.failLookupAt = 0, 3
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Note: "x"}); err == nil || !strings.Contains(err.Error(), "lookup failed") {
		t.Errorf("lookup failure: %v", err)
	}
	f.defs.failLookupAt = 0
	if c := f.position(t, id); c.Position.Column != "release" || c.Failed {
		t.Errorf("a failed transaction leaves the card as it was: %+v", c)
	}

	// countColumn fails during rework.
	old := countColumn
	countColumn = func(context.Context, *sql.Tx, string, string, string) (int, error) {
		return 0, errors.New("count failed")
	}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Note: "x"}); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("count failure: %v", err)
	}
	countColumn = old

	// The rework UPDATE is ignored: the card moved.
	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards WHEN NEW.column_id <> OLD.column_id BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Note: "x"}); !errors.Is(err, ErrNotAwaitingAnswer) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("raced rework: %v", err)
	}
	f.exec(t, `DROP TRIGGER race`)

	// The rework UPDATE aborts.
	f.exec(t, `CREATE TRIGGER no_update BEFORE UPDATE ON cards WHEN NEW.column_id <> OLD.column_id BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Note: "x"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("rework update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update`)

	// A full target's failed-in-place UPDATE is ignored and aborts.
	block := f.at(t, "tight")
	_ = block
	bounce := f.at(t, "bounce")
	must(t, f.svc.Start(ctx, bounce))
	job := f.dispatch(t, bounce)
	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards WHEN NEW.failed = 1 AND NEW.column_id = OLD.column_id BEGIN SELECT RAISE(IGNORE); END`)
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.Stuck}); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("raced full refusal: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_update BEFORE UPDATE ON cards WHEN NEW.failed = 1 AND NEW.column_id = OLD.column_id BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.Stuck}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("full refusal update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update`)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})
	if c := f.position(t, bounce); !c.Failed {
		t.Errorf("after errors the card fails in place: %+v", c)
	}

	// Check and Complete propagate a rework failure.
	review := f.at(t, "review")
	must(t, f.svc.Start(ctx, review))
	rjob := f.dispatch(t, review)
	f.complete(t, execute.Result{RunID: rjob.RunID, Outcome: execute.OK})
	countColumn = func(context.Context, *sql.Tx, string, string, string) (int, error) {
		return 0, errors.New("count failed")
	}
	if err := f.svc.Check(ctx, review); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("check count failure: %v", err)
	}
	countColumn = old

	build := f.at(t, "build")
	must(t, f.svc.Start(ctx, build))
	job = f.dispatch(t, build)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	job = f.dispatch(t, build)
	countColumn = func(context.Context, *sql.Tx, string, string, string) (int, error) {
		return 0, errors.New("count failed")
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.Stuck}); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("complete count failure: %v", err)
	}
	countColumn = old

	// Releasing the workspace fails during rework.
	f.exec(t, `CREATE TRIGGER no_release BEFORE UPDATE ON workspaces BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Check(ctx, review); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("release failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_release`)
}
