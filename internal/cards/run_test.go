package cards

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// runBoard has a human entry, a column of command steps with a human gate and a command
// publish, and a command column that keeps its output.
const runBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: check
    wip: unlimited
    action: { type: command, run: make, timeout: 1m, attempts: 2 }
    gates:
      - { id: unit, type: command, run: go test }
      - { id: sign, type: human }
    publish: { type: command, run: ship }
  - id: keep
    wip: unlimited
    action: { type: command, run: make }
    publish: { type: keep }
`

func runFixture(t *testing.T, agents int) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, runBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: agents, Dir: "/ws", Runs: "/runs"})
	return f
}

// at submits a card and places it in column's ready.
func (f *fixture) at(t *testing.T, column string) string {
	t.Helper()
	id := f.submitted(t)
	f.exec(t, `UPDATE cards SET column_id = ? WHERE id = ?`, column, id)
	return id
}

func (f *fixture) dispatch(t *testing.T, id string) execute.Job {
	t.Helper()
	job, err := f.svc.Dispatch(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func (f *fixture) complete(t *testing.T, res execute.Result) {
	t.Helper()
	if err := f.svc.Complete(context.Background(), res); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) free(t *testing.T) int {
	t.Helper()
	n, err := f.svc.FreeWorkspaces(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRun_CommandColumn(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 2)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	id := f.at(t, "check")

	must(t, f.svc.Start(ctx, id))
	if f.free(t) != 1 {
		t.Errorf("free = %d after one bind", f.free(t))
	}
	if c := f.position(t, id); c.Awaiting != "" || c.Running != "" || c.LastRun != nil {
		t.Errorf("a card at a command step awaits no answer: %+v", c)
	}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) {
		t.Errorf("answer at a command step: %v", err)
	}

	before := f.position(t, id)
	job := f.dispatch(t, id)
	want := execute.Job{
		RunID: job.RunID, Card: id, Step: "action", Run: "make", Timeout: time.Minute,
		Workspace: "/ws/acme/tools/ws1", Remote: "remote", Freshen: true, Branch: "main",
		Content: before.File, Facts: map[string]any{}, Log: "/runs/acme/tools/" + id + "/" + job.RunID + ".log",
	}
	if !reflect.DeepEqual(job, want) {
		t.Fatalf("job =\n%+v\nwant\n%+v", job, want)
	}
	c := f.position(t, id)
	if c.Running != "action" || c.LastRun == nil || c.LastRun.Outcome != "" || c.LastRun.ExitCode != nil || c.LastRun.Attempt != 1 {
		t.Errorf("in flight: running %q last %+v", c.Running, c.LastRun)
	}
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("dispatch while running: %v", err)
	}
	if err := f.svc.Finish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "is running action") {
		t.Errorf("finish while running: %v", err)
	}

	edited := strings.Replace(job.Content, "priority: normal", "priority: high", 1)
	edited = strings.Replace(edited, "id: "+id, "id: 99999999-0000-4000-8000-000000000000", 1) + "narrowed\n"
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Summary: "built",
		Facts: map[string]any{"branch": "feat"}, Content: edited})
	c = f.position(t, id)
	if c.Step != 1 || c.Revision != 2 || c.Priority != "high" || c.ID != id || !strings.HasSuffix(c.Body, "narrowed\n") || c.Facts["branch"] != "feat" {
		t.Errorf("after action: %+v", c)
	}
	if c.Running != "" || c.LastRun.Outcome != execute.OK || *c.LastRun.ExitCode != 0 || c.LastRun.Summary != "built" || c.LastRun.EndedAt == "" {
		t.Errorf("last run = %+v", c.LastRun)
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("completing twice: %v", err)
	}

	job = f.dispatch(t, id)
	if job.Step != "unit" || job.Freshen || job.Branch != "feat" || job.Run != "go test" || job.Timeout != 10*time.Minute {
		t.Errorf("gate job = %+v", job)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, Content: job.Content})
	if c := f.position(t, id); c.Step != 2 || c.Awaiting != "sign" || c.Revision != 2 {
		t.Errorf("after gate: step %d awaiting %q revision %d", c.Step, c.Awaiting, c.Revision)
	}
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "not waiting on a command") {
		t.Errorf("dispatch at a human step: %v", err)
	}
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true, Note: "ok"})
	must(t, err)
	must(t, f.svc.Finish(ctx, id))
	if err := f.svc.Publish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "cannot publish by keeping") {
		t.Errorf("keep publish in a command publish column: %v", err)
	}

	job = f.dispatch(t, id)
	if job.Step != "publish" || job.Run != "ship" {
		t.Errorf("publish job = %+v", job)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0})
	if c := f.position(t, id); c.Position != (Position{"check", Published}) || c.LastRun.Kind != KindPublish {
		t.Errorf("after publish: %+v %+v", c.Position, c.LastRun)
	}
	if f.free(t) != 2 {
		t.Errorf("workspace not released: free = %d", f.free(t))
	}
	if woken != 5 {
		t.Errorf("woken = %d (submit, three completes and an answer)", woken)
	}

	ev := f.events(t, id)
	if len(ev) != 13 || !strings.Contains(ev[3], `"kind":"action"`) || !strings.HasPrefix(ev[4], `run@4 {"column":"check","exit_code":0,"outcome":"ok"`) ||
		!strings.HasPrefix(ev[5], `content@4 {"revision":2}`) || !strings.HasPrefix(ev[12], `transition@10 {"from":"check","from_sub_column":"done"`) {
		t.Errorf("events =\n%s", strings.Join(ev, "\n"))
	}
	if r := f.records(t, "workspace bound"); len(r) != 1 || r[0]["workspace"] != "ws1" || r[0]["project"] != "acme/tools" || r[0]["card"] != id {
		t.Errorf("workspace bound = %v", r)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["workspace"] != "ws1" {
		t.Errorf("workspace released = %v", r)
	}
	if r := f.records(t, "run started"); len(r) != 3 || r[0]["step"] != "action" || r[0]["workspace"] != "ws1" || r[0]["attempt"] != float64(1) || r[0]["run_id"] == nil {
		t.Errorf("run started = %v", r)
	}
	if r := f.records(t, "run finished"); len(r) != 3 || r[0]["outcome"] != "ok" || r[0]["exit_code"] != float64(0) || r[0]["duration_ms"] == nil {
		t.Errorf("run finished = %v", r)
	}
	if r := f.records(t, "card edited"); len(r) != 1 || r[0]["revision"] != float64(2) {
		t.Errorf("card edited = %v", r)
	}
	if strings.Contains(f.logs.String(), "narrowed") || strings.Contains(f.logs.String(), "built") {
		t.Error("card content and run summaries must not be logged")
	}
}

func TestRun_KeepPublishReleases(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "keep")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	must(t, f.svc.Finish(ctx, id))
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("dispatch in done of a keep column: %v", err)
	}
	must(t, f.svc.Publish(ctx, id))
	if f.free(t) != 1 || len(f.records(t, "workspace released")) != 1 {
		t.Errorf("keep publish did not release: free %d", f.free(t))
	}
}

func TestRun_AttemptsFailAndRestart(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))

	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 2})
	if c := f.position(t, id); c.Attempts != 1 || c.Failed || c.Step != 0 || *c.LastRun.ExitCode != 2 {
		t.Errorf("first failure: %+v", c)
	}
	job = f.dispatch(t, id)
	if job.Step != "action" || job.Freshen {
		t.Errorf("retry = %+v", job)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	job = f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "timed out"})
	c := f.position(t, id)
	if !c.Failed || c.Attempts != 2 || c.Step != 0 || c.Awaiting != "" || c.LastRun.ExitCode != nil || c.LastRun.Attempt != 2 {
		t.Fatalf("exhausted: %+v %+v", c, c.LastRun)
	}
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("dispatch a failed card: %v", err)
	}
	if err := f.svc.Finish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "has failed") {
		t.Errorf("finish a failed card: %v", err)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["level"] != "WARN" || r[0]["attempts"] != float64(2) || r[0]["column"] != "check" {
		t.Errorf("card failed = %v", r)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `failed@`) {
		t.Errorf("events = %v", ev)
	}
	if f.free(t) != 0 {
		t.Error("a failed card keeps its workspace")
	}

	c, err := f.svc.Restart(ctx, id[:8])
	if err != nil || c.Position != (Position{"check", Ready}) || c.Failed || c.Attempts != 0 {
		t.Fatalf("restart = %+v %v", c, err)
	}
	if f.free(t) != 1 {
		t.Error("restart releases the workspace")
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["column"] != "check" {
		t.Errorf("card restarted = %v", r)
	}
	if _, err := f.svc.Restart(ctx, id); !errors.Is(err, ErrNotFailed) {
		t.Errorf("restart a card that has not failed: %v", err)
	}
	if _, err := f.svc.Restart(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("restart unknown: %v", err)
	}
}

func TestRun_PublishFailureRetriesPublish(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	if c := f.position(t, id); c.Position != (Position{"check", Done}) || c.Attempts != 1 || c.Failed {
		t.Errorf("after a failed publish: %+v", c)
	}
	if job = f.dispatch(t, id); job.Step != "publish" {
		t.Errorf("retry = %+v", job)
	}
}

func TestAnswer_Fail(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.submitted(t)
	must(t, f.svc.Start(ctx, id))
	c, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: false, Note: "too vague", Facts: map[string]string{"why": "vague"}})
	if err != nil || !c.Failed || c.Attempts != 1 || c.Awaiting != "" || c.Facts["why"] != "vague" {
		t.Fatalf("fail = %+v %v", c, err)
	}
	ev := f.events(t, id)
	if !strings.Contains(ev[len(ev)-2], `"outcome":"fail"`) || !strings.HasPrefix(ev[len(ev)-1], `failed@`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card answered"); len(r) != 1 || r[0]["outcome"] != "fail" {
		t.Errorf("card answered = %v", r)
	}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) {
		t.Errorf("answer a failed card: %v", err)
	}
	if _, err := f.svc.Restart(ctx, id); err != nil {
		t.Fatal(err)
	}
	if c := f.position(t, id); c.Position != (Position{"intake", Ready}) {
		t.Errorf("restart = %+v", c.Position)
	}

	// With attempts left, a failed human gate goes back to the action.
	id = f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	f.exec(t, `UPDATE cards SET step = 2 WHERE id = ?`, id)
	c, err = f.svc.Answer(ctx, id, AnswerRequest{Pass: false, Note: "no"})
	if err != nil || c.Failed || c.Attempts != 1 || c.Step != 0 {
		t.Errorf("fail with attempts left = %+v %v", c, err)
	}
}

func TestRun_WorkspaceCap(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	a, b := f.at(t, "check"), f.at(t, "check")
	must(t, f.svc.Start(ctx, a))
	if err := f.svc.Start(ctx, b); !errors.Is(err, ErrNoWorkspace) || !strings.Contains(err.Error(), "1 of 1") {
		t.Errorf("start past the cap: %v", err)
	}
	if c := f.position(t, b); c.Position != (Position{"check", Ready}) {
		t.Errorf("refused start moved the card: %+v", c.Position)
	}
	f.exec(t, `UPDATE workspaces SET freshen = 0`)
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, a)
	_, err := f.svc.Restart(ctx, a)
	must(t, err)
	must(t, f.svc.Start(ctx, b))
	if job := f.dispatch(t, b); job.Workspace != "/ws/acme/tools/ws1" || !job.Freshen {
		t.Errorf("reused workspace = %+v", job)
	}

	none := runFixture(t, 0)
	if err := none.svc.Start(ctx, none.at(t, "check")); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("no agents: %v", err)
	}
	human := none.submitted(t)
	must(t, none.svc.Start(ctx, human))
	if n, _ := none.st.DB().Query(`SELECT 1 FROM workspaces`); n.Next() {
		t.Error("a human column bound a workspace")
	}
}

func TestRequeue(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 2)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	a, idle := f.at(t, "check"), f.at(t, "check")
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, idle))
	job := f.dispatch(t, a)
	woken = 0

	must(t, f.svc.Requeue(ctx))
	c := f.position(t, a)
	if c.Position != (Position{"check", Ready}) || c.Running != "" || c.LastRun.Outcome != Interrupted || c.LastRun.EndedAt == "" {
		t.Errorf("requeued = %+v %+v", c.Position, c.LastRun)
	}
	if c := f.position(t, idle); c.Position != (Position{"check", Doing}) {
		t.Errorf("a card without a run is left alone: %+v", c.Position)
	}
	if f.free(t) != 1 || woken != 1 {
		t.Errorf("free %d woken %d", f.free(t), woken)
	}
	if r := f.records(t, "run interrupted"); len(r) != 1 || r[0]["run_id"] != job.RunID || r[0]["level"] != "WARN" {
		t.Errorf("run interrupted = %v", r)
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("late result for an interrupted run: %v", err)
	}
	must(t, f.svc.Requeue(ctx))
}

func TestComplete_HarvestRefused(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, Content: "---\n: [\n"})
	if c := f.position(t, id); c.Step != 1 || c.Revision != 1 {
		t.Errorf("after a bad card file: %+v", c)
	}
	if r := f.records(t, "card harvest refused"); len(r) != 1 || r[0]["level"] != "WARN" {
		t.Errorf("harvest refused = %v", r)
	}
	if branch(map[string]any{"branch": 3}) != "main" {
		t.Error("a non-string branch fact means main")
	}
}

func TestRun_Errors(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 2)
	if _, err := f.svc.Dispatch(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("dispatch unknown: %v", err)
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: "nope"}); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("complete unknown run: %v", err)
	}
	id := f.at(t, "check")
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id = ?`, id)
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("dispatch without a workspace: %v", err)
	}
	f.exec(t, `UPDATE cards SET sub_column = 'ready' WHERE id = ?`, id)
	must(t, f.svc.Start(ctx, id))

	trigger := func(name, body string) func() {
		f.exec(t, `CREATE TRIGGER `+name+` `+body)
		return func() { f.exec(t, `DROP TRIGGER `+name) }
	}
	fails := func(what string, err error, want error) {
		t.Helper()
		if err == nil || (want != nil && !errors.Is(err, want)) || (want == nil && !strings.Contains(err.Error(), "nope")) {
			t.Errorf("%s: %v", what, err)
		}
	}
	abort := `BEGIN SELECT RAISE(ABORT, 'nope'); END`
	ignore := `BEGIN SELECT RAISE(IGNORE); END`

	drop := trigger("t", `BEFORE INSERT ON runs `+abort)
	_, err := f.svc.Dispatch(ctx, id)
	fails("insert run", err, nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	_, err = f.svc.Dispatch(ctx, id)
	fails("raced dispatch", err, ErrWrongPosition)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+abort)
	_, err = f.svc.Dispatch(ctx, id)
	fails("dispatch card update", err, nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	_, err = f.svc.Dispatch(ctx, id)
	fails("dispatch freshen update", err, nil)
	drop()

	job := f.dispatch(t, id)
	drop = trigger("t", `BEFORE UPDATE ON runs `+abort)
	fails("complete run update", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}), nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	fails("raced complete", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}), ErrWrongPosition)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+abort)
	fails("complete card update", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}), nil)
	drop()
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	f.exec(t, `UPDATE runs SET kind = 'publish' WHERE id = ?`, job.RunID)
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	fails("complete release", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}), nil)
	drop()
	f.defs.d.Board.Errors = []string{"broken"}
	fails("complete on an invalid board", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}), ErrInvalidBoard)
	f.defs.d.Board.Errors = nil

	// Restart and keep publish.
	f.exec(t, `UPDATE cards SET failed = 1, run_id = NULL WHERE id = ?`, id)
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	_, err = f.svc.Restart(ctx, id)
	fails("raced restart", err, ErrNotFailed)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+abort)
	_, err = f.svc.Restart(ctx, id)
	fails("restart update", err, nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	_, err = f.svc.Restart(ctx, id)
	fails("restart release", err, nil)
	f.exec(t, `UPDATE cards SET column_id = 'keep', failed = 0 WHERE id = ?`, id)
	fails("keep publish release", f.svc.Publish(ctx, id), nil)
	drop()

	// Binding.
	other := f.at(t, "check")
	f.exec(t, `UPDATE workspaces SET card_id = NULL`)
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	fails("bind idle", f.svc.Start(ctx, other), nil)
	drop()
	f.exec(t, `DELETE FROM workspaces`)
	drop = trigger("t", `BEFORE INSERT ON workspaces `+abort)
	fails("bind new", f.svc.Start(ctx, other), nil)
	drop()

	// Requeue.
	must(t, f.svc.Start(ctx, other))
	job = f.dispatch(t, other)
	drop = trigger("t", `BEFORE UPDATE ON runs `+abort)
	fails("requeue run update", f.svc.Requeue(ctx), nil)
	drop()
	f.exec(t, `UPDATE cards SET column_id = 'draft', sub_column = NULL WHERE id = ?`, other)
	if err := f.svc.Requeue(ctx); err == nil {
		t.Error("a corrupt in-flight card must fail requeue")
	}
	f.exec(t, `UPDATE runs SET attempt = 'x' WHERE id = ?`, job.RunID)
	if _, err := f.svc.Get(ctx, other); err == nil {
		t.Error("a corrupt run must fail get")
	}
	f.exec(t, `UPDATE runs SET attempt = 1 WHERE id = ?`, job.RunID)

	f.exec(t, `DROP TABLE workspaces`)
	if _, err := f.svc.FreeWorkspaces(ctx, projectID); err == nil {
		t.Error("free workspaces without the table must fail")
	}
	if err := f.svc.Start(ctx, f.at(t, "check")); err == nil {
		t.Error("bind without the table must fail")
	}
	f.exec(t, `UPDATE cards SET column_id = 'check', sub_column = 'doing', run_id = NULL WHERE id = ?`, other)
	if _, err := f.svc.Dispatch(ctx, other); err == nil || errors.Is(err, ErrNoWorkspace) {
		t.Errorf("dispatch without the table: %v", err)
	}
	f.exec(t, `DROP TABLE runs`)
	if err := f.svc.Requeue(ctx); err == nil {
		t.Error("requeue without the runs table must fail")
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID}); err == nil || errors.Is(err, ErrWrongPosition) {
		t.Errorf("complete without the runs table: %v", err)
	}
}
