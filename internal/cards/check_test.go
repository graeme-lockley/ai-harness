package cards

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

// checkBoard has a card gate after a human action, after a command action, and in a column
// with no action.
const checkBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: shape, type: card, require: { fields: [estimate], sections: [Scope] } }
  - id: make
    wip: unlimited
    action: { type: command, run: make, attempts: 2 }
    gates:
      - { id: done, type: card, require: { sections: [Scope] } }
  - id: open
    wip: unlimited
    gates:
      - { id: ready, type: card, require: { sections: [Scope] } }
`

const scoped = "---\nestimate: m\n---\n## Scope\n\nThe change.\n"

func checkFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, checkBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: "/runs"})
	return f
}

func TestCheck_HumanAction(t *testing.T) {
	ctx := context.Background()
	f := checkFixture(t)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	id := f.at(t, "intake")
	must(t, f.svc.Start(ctx, id))
	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "not at a card gate") {
		t.Errorf("check at the human action: %v", err)
	}
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true})
	must(t, err)
	if c := f.position(t, id); c.Awaiting != "" {
		t.Errorf("a card gate awaits no answer: %q", c.Awaiting)
	}

	woken = 0
	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Step != 0 || c.Attempts != 0 || c.Failed || c.Awaiting != "action" {
		t.Errorf("after a failed check: %+v", c)
	}
	want := Run{ID: c.LastRun.ID, Column: "intake", Step: "shape", Kind: KindGate, Attempt: 1, StartedAt: c.LastRun.StartedAt,
		EndedAt: c.LastRun.StartedAt, Outcome: execute.Stuck, Summary: "field \"estimate\" is missing\nsection \"Scope\" is empty"}
	if !reflect.DeepEqual(*c.LastRun, want) {
		t.Errorf("gate run =\n%+v\nwant\n%+v", *c.LastRun, want)
	}
	ev := f.events(t, id)
	if last := ev[len(ev)-1]; last != `run@4 {"attempt":1,"column":"intake","kind":"gate","outcome":"stuck","run_id":"`+c.LastRun.ID+
		`","step":"shape","unmet":["field \"estimate\" is missing","section \"Scope\" is empty"]}` {
		t.Errorf("run event = %s", last)
	}
	if r := f.records(t, "card checked"); len(r) != 1 || r[0]["card"] != id || r[0]["column"] != "intake" || r[0]["step"] != "shape" ||
		r[0]["outcome"] != "stuck" || r[0]["unmet"] != float64(2) {
		t.Errorf("card checked = %v", r)
	}
	if woken != 1 {
		t.Errorf("woken = %d", woken)
	}

	_, err = f.svc.Edit(ctx, id, scoped)
	must(t, err)
	_, err = f.svc.Answer(ctx, id, AnswerRequest{Pass: true})
	must(t, err)
	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); c.Step != 2 || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" || c.LastRun.Attempt != 1 {
		t.Errorf("after a passed check: %+v %+v", c, c.LastRun)
	}
	if ev := f.events(t, id); !strings.HasSuffix(ev[len(ev)-1], `"outcome":"ok","run_id":"`+f.ids[len(f.ids)-1]+`","step":"shape"}`) {
		t.Errorf("run event = %s", ev[len(ev)-1])
	}
	must(t, f.svc.Finish(ctx, id))
}

func TestCheck_CommandAction(t *testing.T) {
	ctx := context.Background()
	f := checkFixture(t)
	id := f.at(t, "make")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	var req requirements.Requirements
	if err := json.Unmarshal([]byte(job.Requirements), &req); err != nil || len(req.Gates) != 1 || req.Gates[0].ID != "done" || req.Unmet != nil {
		t.Errorf("first requirements = %s %v", job.Requirements, err)
	}
	if _, err := f.svc.Edit(ctx, id, scoped); !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "is running action") {
		t.Errorf("edit while running: %v", err)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0})

	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Step != 0 || c.Attempts != 1 || c.Failed || c.LastRun.Summary != `section "Scope" is empty` {
		t.Errorf("after a failed check: %+v %+v", c, c.LastRun)
	}
	job = f.dispatch(t, id)
	req = requirements.Requirements{}
	if err := json.Unmarshal([]byte(job.Requirements), &req); err != nil || !reflect.DeepEqual(req.Unmet, []string{`done: section "Scope" is empty`}) {
		t.Errorf("retry requirements = %s %v", job.Requirements, err)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0})
	other := f.at(t, "make")
	must(t, f.svc.Start(ctx, other))
	if job := f.dispatch(t, other); job.Requirements == "" || strings.Contains(job.Requirements, "unmet") {
		t.Errorf("another card's requirements = %s", job.Requirements)
	}

	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); !c.Failed || c.Attempts != 2 {
		t.Errorf("attempts used up: %+v", c)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["card"] != id {
		t.Errorf("card failed = %v", r)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `failed@`) {
		t.Errorf("events = %v", ev)
	}
	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("check a failed card: %v", err)
	}
}

func TestCheck_NoAction(t *testing.T) {
	ctx := context.Background()
	f := checkFixture(t)
	f.defs.d.Templates = map[string]template.Loaded{}
	id := f.at(t, "open")
	must(t, f.svc.Start(ctx, id))
	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); !c.Failed || c.Attempts != 1 || c.LastRun.Summary != `template "story" is not defined` {
		t.Errorf("after check: %+v %+v", c, c.LastRun)
	}
}

func TestCheck_Errors(t *testing.T) {
	ctx := context.Background()
	f := checkFixture(t)
	if err := f.svc.Check(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	id := f.at(t, "open")
	must(t, f.svc.Start(ctx, id))

	f.exec(t, `CREATE TRIGGER no_runs BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Check(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("run insert failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_runs; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Check(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("card update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update; CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("raced check: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Check(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event failure: %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs`); n != 0 {
		t.Errorf("runs = %d after failures", n)
	}
}
