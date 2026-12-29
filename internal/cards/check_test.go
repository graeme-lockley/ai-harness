package cards

import (
	"context"
	"database/sql"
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

	_, err = f.svc.Edit(ctx, id, EditRequest{Content: scoped})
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
	if _, err := f.svc.Edit(ctx, id, EditRequest{Content: scoped}); !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "is running action") {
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

// headerBoard has a card gate requiring the header title.
const headerBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: shape
    wip: unlimited
    gates:
      - { id: shape, type: card, require: { header: [title] } }
`

func TestCheck_TitleRequiredByCardGate(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, headerBoard)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'shape' WHERE id = ?`, c.ID)
	must(t, f.svc.Start(ctx, c.ID))
	must(t, f.svc.Check(ctx, c.ID))
	if got := f.position(t, c.ID); got.Step != 1 || got.LastRun == nil || got.LastRun.Outcome != execute.OK {
		t.Errorf("titled card = %+v %+v", got, got.LastRun)
	}

	legacy, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'shape', title = '' WHERE id = ?`, legacy.ID)
	must(t, f.svc.Start(ctx, legacy.ID))
	must(t, f.svc.Check(ctx, legacy.ID))
	got := f.position(t, legacy.ID)
	if got.LastRun == nil || got.LastRun.Outcome != execute.Stuck || got.LastRun.Summary != "title: missing" {
		t.Errorf("legacy card = %+v %+v", got, got.LastRun)
	}
}

// depsBoard has a deps column whose only step is a dependency card gate.
const depsBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: deps
    wip: unlimited
    gates:
      - { id: dependencies, type: card, require: { closed: [depends_on] } }
`

func depsFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, depsBoard)
	return f
}

// inDeps creates a card at deps/doing with the given body content.
func (f *fixture) inDeps(t *testing.T, content string) string {
	t.Helper()
	c, err := f.svc.New(context.Background(), NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(content)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'deps' WHERE id = ?`, c.ID)
	must(t, f.svc.Start(context.Background(), c.ID))
	return c.ID
}

func TestCheck_WaitsOnOpenDependency(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	dep, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	id := f.inDeps(t, "---\ndepends_on: [\""+dep.ID[:8]+"\"]\n---\nbody\n")
	before := f.position(t, id)
	runsBefore := f.count(t, `SELECT COUNT(*) FROM runs`)
	eventsBefore := f.events(t, id)

	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWaiting) {
		t.Fatalf("check = %v, want ErrWaiting", err)
	}
	after := f.position(t, id)
	if after.Step != before.Step || after.Attempts != before.Attempts || after.Failed || after.Position != before.Position ||
		after.LastRun != nil || after.Running != "" {
		t.Errorf("waiting changed the card: before %+v after %+v", before, after)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs`); n != runsBefore {
		t.Errorf("runs = %d, want %d", n, runsBefore)
	}
	if got := f.events(t, id); !reflect.DeepEqual(got, eventsBefore) {
		t.Errorf("events changed: %v -> %v", eventsBefore, got)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || recs[0]["card"] != id || recs[0]["column"] != "deps" || recs[0]["step"] != "dependencies" ||
		recs[0]["waiting"] != float64(1) || recs[0]["reason"] != "waiting on "+dep.ID || recs[0]["level"] != "INFO" {
		t.Errorf("card waiting = %v", recs)
	}
	if r := f.records(t, "card checked"); len(r) != 0 {
		t.Errorf("card checked = %v", r)
	}
}

func TestCheck_PassesWhenDepsClosed(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	dep, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, dep.ID)
	id := f.inDeps(t, "---\ndepends_on: [\""+dep.ID[:8]+"\"]\n---\nbody\n")
	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Step != 1 || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" {
		t.Errorf("after pass: %+v %+v", c, c.LastRun)
	}
	if r := f.records(t, "card waiting"); len(r) != 0 {
		t.Errorf("card waiting = %v", r)
	}
}

func TestCheck_WaitsOnUnknownDependency(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	id := f.inDeps(t, "---\ndepends_on: [\"nope\"]\n---\nbody\n")
	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWaiting) {
		t.Fatalf("check = %v, want ErrWaiting", err)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || recs[0]["reason"] != `unknown dependency "nope"` || recs[0]["waiting"] != float64(1) {
		t.Errorf("card waiting = %v", recs)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs`); n != 0 {
		t.Errorf("runs = %d", n)
	}
}

func TestCheck_WaitsOnStoredNumericDependency(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	id := f.inDeps(t, "body\n")
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":[1.83604e+07]}`, id)
	if err := f.svc.Check(ctx, id); !errors.Is(err, ErrWaiting) {
		t.Fatalf("check = %v, want ErrWaiting", err)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || recs[0]["reason"] != `unknown dependency "1.83604e+07"` || recs[0]["waiting"] != float64(1) {
		t.Errorf("card waiting = %v", recs)
	}
}

func TestCheck_FailsOnStoredNumericDependency(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	id := f.inPlan(t, "body\n")
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":[1.83604e+07]}`, id)
	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.LastRun == nil || c.LastRun.Outcome != execute.Stuck || c.LastRun.Summary != `depends_on: unknown dependency "1.83604e+07"` {
		t.Errorf("last run = %+v", c.LastRun)
	}
}

func TestCheck_WaitsOnCycle(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	a := f.inDeps(t, "body\n")
	b := f.inDeps(t, "---\ndepends_on: [\""+a+"\"]\n---\nbody\n")
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`, `{"depends_on":["`+b+`"]}`, a)
	if err := f.svc.Check(ctx, a); !errors.Is(err, ErrWaiting) {
		t.Fatalf("check = %v, want ErrWaiting", err)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || !strings.Contains(recs[0]["reason"].(string), "dependency cycle:") || recs[0]["waiting"] != float64(1) {
		t.Errorf("card waiting = %v", recs)
	}
}

func TestCheck_NoDependsOnPasses(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	id := f.inDeps(t, "body\n")
	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); c.Step != 1 || c.LastRun == nil || c.LastRun.Outcome != execute.OK {
		t.Errorf("after pass: %+v", c)
	}
}

func TestCheck_DepStateError(t *testing.T) {
	ctx := context.Background()
	f := depsFixture(t)
	other := f.inDeps(t, "body\n")
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, other)
	id := f.inDeps(t, "body\n")
	if err := f.svc.Check(ctx, id); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Errorf("check with corrupt fields = %v", err)
	}
}

// childrenBoard has a holding column whose only step is a children-closed card gate.
const childrenBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: holding
    wip: unlimited
    gates:
      - { id: children-closed, type: card, require: { children_closed: true } }
`

func childrenFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, childrenBoard)
	return f
}

// inHolding creates a card at holding/doing, at its children-closed gate.
func (f *fixture) inHolding(t *testing.T) string {
	t.Helper()
	c, err := f.svc.New(context.Background(), NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'holding' WHERE id = ?`, c.ID)
	must(t, f.svc.Start(context.Background(), c.ID))
	return c.ID
}

func TestCheck_WaitsOnOpenChild(t *testing.T) {
	ctx := context.Background()
	f := childrenFixture(t)
	parent := f.inHolding(t)
	child := f.mustNew(t, NewRequest{Board: "build", Template: "story", Submit: true, Parent: parent, Content: withTitle(defaultTitleContent)})
	f.exec(t, `UPDATE cards SET board = 'ideas', column_id = 'delivering', sub_column = 'doing' WHERE id = ?`, child.ID)
	before := f.position(t, parent)
	runsBefore := f.count(t, `SELECT COUNT(*) FROM runs`)
	eventsBefore := f.events(t, parent)

	if err := f.svc.Check(ctx, parent); !errors.Is(err, ErrWaiting) {
		t.Fatalf("check = %v, want ErrWaiting", err)
	}
	after := f.position(t, parent)
	if after.Step != before.Step || after.Attempts != before.Attempts || after.Failed || after.Position != before.Position ||
		after.LastRun != nil || after.Running != "" {
		t.Errorf("waiting changed the card: before %+v after %+v", before, after)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs`); n != runsBefore {
		t.Errorf("runs = %d, want %d", n, runsBefore)
	}
	if got := f.events(t, parent); !reflect.DeepEqual(got, eventsBefore) {
		t.Errorf("events changed: %v -> %v", eventsBefore, got)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || recs[0]["card"] != parent || recs[0]["column"] != "holding" || recs[0]["step"] != "children-closed" ||
		recs[0]["waiting"] != float64(1) || recs[0]["reason"] != "children open" || recs[0]["level"] != "INFO" {
		t.Errorf("card waiting = %v", recs)
	}
	if r := f.records(t, "card checked"); len(r) != 0 {
		t.Errorf("card checked = %v", r)
	}
}

func TestCheck_PassesWhenChildrenClosed(t *testing.T) {
	ctx := context.Background()
	f := childrenFixture(t)
	parent := f.inHolding(t)
	child := f.mustNew(t, NewRequest{Board: "build", Template: "story", Submit: true, Parent: parent, Content: withTitle(defaultTitleContent)})
	f.exec(t, `UPDATE cards SET board = 'ideas', column_id = 'closed', sub_column = NULL WHERE id = ?`, child.ID)
	must(t, f.svc.Check(ctx, parent))
	c := f.position(t, parent)
	if c.Step != 1 || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" {
		t.Errorf("after pass: %+v %+v", c, c.LastRun)
	}
	if r := f.records(t, "card waiting"); len(r) != 0 {
		t.Errorf("card waiting = %v", r)
	}
}

func TestCheck_PassesWithNoChildren(t *testing.T) {
	ctx := context.Background()
	f := childrenFixture(t)
	parent := f.inHolding(t)
	must(t, f.svc.Check(ctx, parent))
	c := f.position(t, parent)
	if c.Step != 1 || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" {
		t.Errorf("after pass: %+v %+v", c, c.LastRun)
	}
	if r := f.records(t, "card waiting"); len(r) != 0 {
		t.Errorf("card waiting = %v", r)
	}
}

func TestCheck_ChildrenReadError(t *testing.T) {
	ctx := context.Background()
	f := childrenFixture(t)
	parent := f.inHolding(t)
	prev := openChildren
	openChildren = func(context.Context, *sql.DB, string, string) (map[string]int, error) {
		return nil, errors.New("children boom")
	}
	t.Cleanup(func() { openChildren = prev })
	if err := f.svc.Check(ctx, parent); err == nil || !strings.Contains(err.Error(), "children boom") {
		t.Fatalf("check = %v, want children boom", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs`); n != 0 {
		t.Errorf("runs = %d", n)
	}
	if r := f.records(t, "card checked"); len(r) != 0 {
		t.Errorf("card checked = %v", r)
	}
}

// resolvedBoard has a plan column whose shape card gate demands that depends_on resolves.
const resolvedBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: plan
    wip: unlimited
    action: { type: command, run: make, attempts: 2 }
    gates:
      - { id: shape, type: card, require: { resolved: [depends_on] } }
`

// resolvedTemplate declares depends_on so the shape gate has a list field to resolve.
const resolvedTemplate = "---\nid: story\nversion: 1\nfields:\n  - { name: depends_on, type: list }\nsections:\n  - { heading: Scope }\n---\n"

func resolvedFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, resolvedBoard)
	tp, errs := template.Parse("story", []byte(resolvedTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: "/runs"})
	return f
}

// inPlan creates a card at plan/doing, at step 1 (the shape card gate after the action).
func (f *fixture) inPlan(t *testing.T, content string) string {
	t.Helper()
	c, err := f.svc.New(context.Background(), NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(content)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'plan' WHERE id = ?`, c.ID)
	must(t, f.svc.Start(context.Background(), c.ID))
	f.exec(t, `UPDATE cards SET step = 1 WHERE id = ?`, c.ID)
	return c.ID
}

func TestCheck_FailsOnUnknownDependency(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	id := f.inPlan(t, "---\ndepends_on: [\"zzzz\"]\n---\nbody\n")
	if err := f.svc.Check(ctx, id); err != nil {
		t.Fatalf("check = %v, want nil (never ErrWaiting)", err)
	}
	c := f.position(t, id)
	if c.Step != 0 || c.Attempts != 1 || c.Failed {
		t.Errorf("after a failed check: %+v", c)
	}
	if c.LastRun == nil || c.LastRun.Outcome != execute.Stuck || c.LastRun.Summary != `depends_on: unknown dependency "zzzz"` {
		t.Errorf("last run = %+v", c.LastRun)
	}
	recs := f.records(t, "card checked")
	if len(recs) != 1 || recs[0]["outcome"] != execute.Stuck || recs[0]["unmet"] != float64(1) {
		t.Errorf("card checked = %v", recs)
	}
}

func TestCheck_FailsOnAmbiguousDependency(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	for _, id := range []string{
		"000000aa-0000-4000-8000-000000000001",
		"000000aa-0000-4000-8000-000000000002",
	} {
		if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
			Content: withTitle("---\nid: \"" + id + "\"\n---\nbody\n")}); err != nil {
			t.Fatal(err)
		}
	}
	id := f.inPlan(t, "---\ndepends_on: [\"000000aa\"]\n---\nbody\n")
	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); c.LastRun == nil || c.LastRun.Summary != `depends_on: ambiguous dependency "000000aa"` {
		t.Errorf("last run = %+v", c.LastRun)
	}
}

func TestCheck_FailsOnSelfDependency(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	id := f.inPlan(t, "---\nid: \"2d8e06e3-0000-4000-8000-000000000000\"\ndepends_on: [\"2d8e06e3\"]\n---\nbody\n")
	must(t, f.svc.Check(ctx, id))
	if c := f.position(t, id); c.LastRun == nil || c.LastRun.Summary != `depends_on: dependency "2d8e06e3" is the card itself` {
		t.Errorf("last run = %+v", c.LastRun)
	}
}

func TestCheck_PassesWithResolvedOpenDependency(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	dep, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle("body\n")})
	if err != nil {
		t.Fatal(err)
	}
	id := f.inPlan(t, "---\ndepends_on: [\""+dep.ID[:8]+"\"]\n---\nbody\n")
	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Step != 2 || c.Attempts != 0 || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" {
		t.Errorf("after pass: %+v %+v", c, c.LastRun)
	}
}

func TestCheck_FailsOnDependencyCycle(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	id := f.inPlan(t, "---\nid: \"aaaa1111-0000-4000-8000-000000000000\"\ndepends_on: [\"bbbb2222\"]\n---\nbody\n")
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\nid: \"bbbb2222-0000-4000-8000-000000000000\"\ndepends_on: [\"aaaa1111\"]\n---\nbody\n")}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Check(ctx, id); err != nil {
		t.Fatalf("check = %v, want nil (never ErrWaiting)", err)
	}
	c := f.position(t, id)
	if c.Step != 0 || c.Attempts != 1 || c.Failed {
		t.Errorf("after a failed check: %+v", c)
	}
	want := "depends_on: dependency cycle: aaaa1111-0000-4000-8000-000000000000 → bbbb2222-0000-4000-8000-000000000000 → aaaa1111-0000-4000-8000-000000000000"
	if c.LastRun == nil || c.LastRun.Outcome != execute.Stuck || c.LastRun.Summary != want {
		t.Errorf("last run = %+v, want %q", c.LastRun, want)
	}
	recs := f.records(t, "card checked")
	if len(recs) != 1 || recs[0]["outcome"] != execute.Stuck || recs[0]["unmet"] != float64(1) {
		t.Errorf("card checked = %v", recs)
	}
}

const resolvedRelatedBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: plan
    wip: unlimited
    action: { type: command, run: make, attempts: 2 }
    gates:
      - { id: shape, type: card, require: { resolved: [related] } }
`

const resolvedRelatedTemplate = "---\nid: story\nversion: 1\nfields:\n  - { name: depends_on, type: list }\n  - { name: related, type: list }\nsections:\n  - { heading: Scope }\n---\n"

func TestCheck_ResolvedOtherFieldSkipsCycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, resolvedRelatedBoard)
	tp, errs := template.Parse("story", []byte(resolvedRelatedTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: "/runs"})

	id := f.inPlan(t, "---\nid: \"aaaa1111-0000-4000-8000-000000000000\"\ndepends_on: [\"bbbb2222\"]\nrelated: [\"bbbb2222\"]\n---\nbody\n")
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\nid: \"bbbb2222-0000-4000-8000-000000000000\"\ndepends_on: [\"aaaa1111\"]\n---\nbody\n")}); err != nil {
		t.Fatal(err)
	}
	must(t, f.svc.Check(ctx, id))
	c := f.position(t, id)
	if c.Step != 2 || c.Attempts != 0 || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.LastRun.Summary != "" {
		t.Errorf("after pass: %+v %+v", c, c.LastRun)
	}
}

func TestCheck_ResolvedReadError(t *testing.T) {
	ctx := context.Background()
	f := resolvedFixture(t)
	other, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle("body\n")})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, other.ID)
	id := f.inPlan(t, "---\ndepends_on: [\""+other.ID[:8]+"\"]\n---\nbody\n")
	if err := f.svc.Check(ctx, id); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Errorf("check with corrupt fields = %v", err)
	}
}
