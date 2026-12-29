package cards

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

func TestKinds_LandIsOneString(t *testing.T) {
	if board.Land != execute.KindLand || execute.KindLand != string(api.CardRunKindLand) {
		t.Errorf("land spellings drifted: board=%q execute=%q api=%q", board.Land, execute.KindLand, api.CardRunKindLand)
	}
}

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
	f.svc.SetWorkspaces(Workspaces{Agents: agents, Dir: "/ws", RunLogs: "/runs"})
	return f
}

// exit is a run's exit code, or -1 when it has none.
func exit(r *Run) int {
	if r == nil || r.ExitCode == nil {
		return -1
	}
	return *r.ExitCode
}

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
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

func TestPositions_Enriched(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	f.exec(t, `UPDATE cards SET title = 'Fix it', priority = 'high', facts = '{"pr":"7"}' WHERE id = ?`, id)
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	ref := func() Ref {
		pos, err := f.svc.Positions(ctx, projectID, "build")
		must(t, err)
		return pos[Position{"check", Doing}][0]
	}
	want := Ref{ID: id, Title: "Fix it", Priority: "high", Running: "action", Facts: map[string]any{"pr": "7"},
		LastRun: &RefRun{ID: job.RunID, Column: "check", Step: "action", Kind: "action", Attempt: 1,
			StartedAt: "2026-12-20T09:00:00Z"}, Children: []Family{}}
	if got := ref(); !reflect.DeepEqual(got, want) {
		t.Errorf("running = %+v", got)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	f.exec(t, `UPDATE cards SET step = 2, attempts = 1 WHERE id = ?`, id)
	if got := ref(); got.Running != "" || got.Awaiting != "sign" || got.Attempts != 1 {
		t.Errorf("awaiting = %+v", got)
	}
	f.defs.err = errors.New("not served")
	if got := ref(); got.Awaiting != "" {
		t.Errorf("an unserved board awaits nothing: %+v", got)
	}
}

func TestPositions_LastRun(t *testing.T) {
	ctx := context.Background()
	f := ladderFixture(t)
	id := f.doing(t, "climb", 0)
	ref := func() Ref {
		t.Helper()
		pos, err := f.svc.Positions(ctx, projectID, "build")
		must(t, err)
		return pos[Position{"climb", Doing}][0]
	}
	job := f.dispatch(t, id)
	want := &RefRun{ID: job.RunID, Column: "climb", Step: "action", Kind: "action", Attempt: 1,
		StartedAt: "2026-12-20T09:00:00Z", Model: "litellm/auto"}
	if got := ref().LastRun; !reflect.DeepEqual(got, want) {
		t.Errorf("in flight = %+v, want %+v", got, want)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	got := ref().LastRun
	if got.EndedAt == "" || got.Outcome != execute.OK {
		t.Errorf("finished = %+v", got)
	}
	second := f.dispatch(t, id)
	if got := ref().LastRun; got.ID != second.RunID || got.Step != "unit" || got.Kind != "gate" || got.Attempt != 1 || got.Model != "" {
		t.Errorf("second run = %+v", got)
	}
}

func TestPositions_LastRunAbsentAndAgreesWithGet(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check") // never dispatched, so it has no run
	pos, err := f.svc.Positions(ctx, projectID, "build")
	must(t, err)
	if got := pos[Position{"check", Ready}][0].LastRun; got != nil {
		t.Errorf("never-run last_run = %+v, want nil", got)
	}
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	second := f.dispatch(t, id) // same started_at as the first, so the tie-break decides
	pos, err = f.svc.Positions(ctx, projectID, "build")
	must(t, err)
	c, err := f.svc.Get(ctx, id)
	must(t, err)
	ref := pos[Position{"check", Doing}][0]
	if ref.LastRun == nil || c.LastRun == nil {
		t.Fatalf("last run: ref %+v, card %+v", ref.LastRun, c.LastRun)
	}
	if ref.LastRun.ID != second.RunID || ref.LastRun.ID != c.LastRun.ID {
		t.Errorf("ref %q, card %q, want %q", ref.LastRun.ID, c.LastRun.ID, second.RunID)
	}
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
	if flow, err := f.svc.Flow(ctx, projectID, "build"); err != nil || len(flow) != 1 || !flow[0].Bound {
		t.Errorf("flow = %+v %v", flow, err)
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
		RunID: job.RunID, Project: "acme/tools", Card: id, Step: "action", Kind: execute.KindCommand, Run: "make", Timeout: time.Minute,
		Workspace: "ws1", Dir: "/ws/acme/tools/ws1", Remote: "remote", Freshen: true, Branch: "main",
		Content: before.File, Facts: map[string]any{}, Log: "/runs/acme/tools/" + id + "/" + job.RunID + ".log", Slot: -1,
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
		Facts: map[string]any{"branch": "feat"}, Content: edited, Freshened: true})
	c = f.position(t, id)
	if c.Step != 1 || c.Revision != 2 || c.Priority != "high" || c.ID != id || !strings.HasSuffix(c.Body, "narrowed\n") || c.Facts["branch"] != "feat" {
		t.Errorf("after action: %+v", c)
	}
	if c.Running != "" || c.LastRun.Outcome != execute.OK || exit(c.LastRun) != 0 || c.LastRun.Summary != "built" || c.LastRun.EndedAt == "" {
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
	if len(ev) != 14 || !strings.Contains(ev[3], `"kind":"action"`) || !strings.HasPrefix(ev[4], `run@4 {"column":"check","exit_code":0,"outcome":"ok"`) ||
		!strings.HasPrefix(ev[5], "content@4 {\"notes\":[\"`id` is set by the harness") || !strings.HasSuffix(ev[5], `"revision":2}`) ||
		!strings.HasPrefix(ev[6], `facts@4 {"keys":["branch"],"source":"run"}`) ||
		!strings.HasPrefix(ev[13], `transition@10 {"from":"check","from_sub_column":"done"`) {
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
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 2, Freshened: true})
	if c := f.position(t, id); c.Attempts != 1 || c.Failed || c.Step != 0 || exit(c.LastRun) != 2 {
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

	c, err := f.svc.Restart(ctx, id[:8], RestartRequest{})
	if err != nil || c.Position != (Position{"check", Ready}) || c.Failed || c.Attempts != 0 {
		t.Fatalf("restart = %+v %v", c, err)
	}
	if f.free(t) != 1 {
		t.Error("restart releases the workspace")
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["column"] != "check" {
		t.Errorf("card restarted = %v", r)
	}
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); !errors.Is(err, ErrNotFailed) {
		t.Errorf("restart a card that has not failed: %v", err)
	}
	if _, err := f.svc.Restart(ctx, "abc", RestartRequest{}); !errors.Is(err, ErrCardNotFound) {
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

func TestRun_OneAttemptBudgetPerColumn(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	for range 2 {
		job = f.dispatch(t, id)
		f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	}
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true})
	must(t, err)
	must(t, f.svc.Finish(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"check", Done}) || c.Attempts != 1 {
		t.Fatalf("finishing keeps the column's attempts: %+v", c)
	}
	job = f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: 1})
	if c := f.position(t, id); !c.Failed || c.Attempts != 2 {
		t.Errorf("a failed publish spends the same budget: %+v", c)
	}

	f.exec(t, `UPDATE cards SET failed = 0, sub_column = 'published' WHERE id = ?`, id)
	must(t, f.svc.Pull(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"keep", Ready}) || c.Attempts != 0 {
		t.Errorf("a pull resets attempts: %+v", c)
	}
}

func TestRun_FreshenKeptUntilAFreshenSucceeds(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "fetch refused"})
	if job = f.dispatch(t, id); !job.Freshen {
		t.Error("a run whose setup failed before freshening leaves the freshen pending")
	}
}

func TestDispatch_BindsAWorkspaceWhenNoneIsHeld(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id, other := f.at(t, "check"), f.at(t, "check")
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id IN (?, ?)`, id, other)
	job := f.dispatch(t, id)
	if job.Workspace != "ws1" || job.Dir != "/ws/acme/tools/ws1" || !job.Freshen {
		t.Errorf("job = %+v", job)
	}
	if r := f.records(t, "workspace bound"); len(r) != 1 || r[0]["card"] != id || r[0]["workspace"] != "ws1" {
		t.Errorf("workspace bound = %v", r)
	}
	if _, err := f.svc.Dispatch(ctx, other); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("dispatch with every workspace bound: %v", err)
	}
	if flow, _ := f.svc.Flow(ctx, projectID, "build"); len(flow) != 2 || flow[1].ID != other || flow[1].Bound {
		t.Errorf("flow = %+v", flow)
	}
}

func TestRun_WorkspacesPerProject(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	const otherID = "6e492a7c-bb12-46a1-bf88-c96427f02a34"
	f.exec(t, `INSERT INTO projects (id, name, url, position, state, created_at)
		VALUES (?, 'acme/other', 'https://github.com/acme/other', 1, 'serving', 't')`, otherID)
	a, b := f.at(t, "check"), f.at(t, "check")
	f.exec(t, `UPDATE cards SET project_id = ? WHERE id = ?`, otherID, b)
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, b))
	if job := f.dispatch(t, b); job.Dir != "/ws/acme/other/ws1" || job.Project != "acme/other" {
		t.Errorf("other project's job = %+v", job)
	}
	if n, _ := f.svc.FreeWorkspaces(ctx, otherID); n != 0 || f.free(t) != 0 {
		t.Errorf("free = %d and %d", f.free(t), n)
	}
}

func TestComplete_AbandonsARunItsBoardNoLongerPlaces(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	woken = 0
	f.defs.d.Board.Errors = []string{"broken"}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Facts: map[string]any{"x": "y"}})
	f.defs.d.Board.Errors = nil

	c := f.position(t, id)
	if !c.Failed || c.Running != "" || c.Step != 0 || c.Facts["x"] != nil || c.LastRun.Outcome != execute.OK || woken != 1 {
		t.Errorf("abandoned = %+v %+v woken %d", c, c.LastRun, woken)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-2], `run@`) || !strings.HasPrefix(ev[len(ev)-1], `failed@`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["level"] != "WARN" || r[0]["run_id"] != job.RunID ||
		!strings.Contains(r[0]["err"].(string), "has errors") {
		t.Errorf("card failed = %v", r)
	}
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); err != nil || f.free(t) != 1 {
		t.Errorf("restart after abandon: %v, free %d", err, f.free(t))
	}
}

func TestComplete_AbandonErrors(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.defs.err = errors.New("gone")
	for _, tc := range []struct {
		name, trigger string
		want          error
	}{
		{"run update", `BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'nope'); END`, nil},
		{"raced", `BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`, ErrWrongPosition},
		{"card update", `BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`, nil},
	} {
		f.exec(t, `CREATE TRIGGER t `+tc.trigger)
		err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK})
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) || tc.want == nil && !strings.Contains(err.Error(), "nope") {
			t.Errorf("%s: %v", tc.name, err)
		}
		f.exec(t, `DROP TRIGGER t`)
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
	if !strings.Contains(ev[len(ev)-3], `"outcome":"fail"`) || !strings.HasPrefix(ev[len(ev)-2], `facts@`) || !strings.HasPrefix(ev[len(ev)-1], `failed@`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card answered"); len(r) != 1 || r[0]["outcome"] != "fail" {
		t.Errorf("card answered = %v", r)
	}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) {
		t.Errorf("answer a failed card: %v", err)
	}
	if _, err := f.svc.Restart(ctx, id, RestartRequest{}); err != nil {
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
	_, err := f.svc.Restart(ctx, a, RestartRequest{})
	must(t, err)
	must(t, f.svc.Start(ctx, b))
	if job := f.dispatch(t, b); job.Dir != "/ws/acme/tools/ws1" || !job.Freshen {
		t.Errorf("reused workspace = %+v", job)
	}

	none := runFixture(t, 0)
	if err := none.svc.Start(ctx, none.at(t, "check")); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("no agents: %v", err)
	}
	human := none.submitted(t)
	must(t, none.svc.Start(ctx, human))
	if n := none.count(t, `SELECT COUNT(*) FROM workspaces`); n != 0 {
		t.Errorf("a human column bound %d workspaces", n)
	}
}

func TestComplete_UnavailableNotInterruptedOnRequeue(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	id := f.doing(t, "build", 0)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Unavailable, Summary: "gateway down"})

	must(t, f.svc.Requeue(ctx))
	c := f.position(t, id)
	if c.Position != (Position{"build", Doing}) || c.Running != "" || c.Step != 0 || c.Attempts != 0 || c.Failed {
		t.Errorf("an unavailable card after restart = %+v", c)
	}
	if c.LastRun == nil || c.LastRun.Outcome != execute.Unavailable || c.LastRun.Summary != "gateway down" {
		t.Errorf("last run after restart = %+v", c.LastRun)
	}
	if r := f.records(t, "run interrupted"); len(r) != 0 {
		t.Errorf("an unavailable card was interrupted: %v", r)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id); n != 1 || f.slot(t, id) != 0 {
		t.Errorf("workspace %d slot %d; an unavailable card keeps both across restart", n, f.slot(t, id))
	}
}

func TestRequeue(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 3)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	a, idle := f.at(t, "check"), f.at(t, "check")
	for _, id := range []string{a, idle} {
		must(t, f.svc.Start(ctx, id))
	}
	job := f.dispatch(t, a)
	woken = 0

	must(t, f.svc.Requeue(ctx))
	c := f.position(t, a)
	if c.Position != (Position{"check", Ready}) || c.Running != "" || c.Attempts != 0 ||
		c.LastRun.Outcome != Interrupted || c.LastRun.EndedAt == "" || c.LastRun.ExitCode != nil ||
		c.LastRun.Summary != interruptReason {
		t.Errorf("requeued = %+v %+v", c.Position, c.LastRun)
	}
	if c := f.position(t, idle); c.Position != (Position{"check", Doing}) {
		t.Errorf("a card without a run is left alone: %+v", c.Position)
	}
	if f.free(t) != 2 || woken != 1 {
		t.Errorf("free %d woken %d", f.free(t), woken)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, a); n != 0 {
		t.Errorf("the requeued card still holds a workspace")
	}
	if r := f.records(t, "run interrupted"); len(r) != 1 || r[0]["run_id"] != job.RunID || r[0]["level"] != "WARN" {
		t.Errorf("run interrupted = %v", r)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["card"] != a {
		t.Errorf("workspace released = %v", r)
	}
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("late result for an interrupted run: %v", err)
	}
	must(t, f.svc.Requeue(ctx))
}

func TestRequeue_InterruptedCommandPublishStaysInDone(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	if job.Step != "publish" {
		t.Fatalf("dispatched = %+v", job)
	}
	moved := len(f.records(t, "card moved"))
	must(t, f.svc.Requeue(ctx))
	c := f.position(t, id)
	if c.Position != (Position{"check", Done}) || c.Running != "" || c.Failed ||
		c.LastRun.ID != job.RunID || c.LastRun.Kind != KindPublish || c.LastRun.Outcome != Interrupted ||
		c.LastRun.EndedAt == "" || c.LastRun.ExitCode != nil || c.LastRun.Summary != interruptReason {
		t.Errorf("after requeue = %+v last %+v", c.Position, c.LastRun)
	}
	if f.free(t) != 0 || f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id) != 1 {
		t.Errorf("an interrupted publish keeps its workspace: free %d", f.free(t))
	}
	if r := f.records(t, "run interrupted"); len(r) != 1 || r[0]["kind"] != KindPublish || r[0]["run_id"] != job.RunID {
		t.Errorf("run interrupted = %v", r)
	}
	if len(f.records(t, "card moved")) != moved || len(f.records(t, "workspace released")) != 0 {
		t.Error("an interrupted publish neither moves nor releases")
	}
	if again := f.dispatch(t, id); again.Step != "publish" || again.Run != "ship" || again.Dir != job.Dir {
		t.Errorf("redispatch = %+v", again)
	}
}

func TestRequeueRecordsInterruptReason(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	must(t, f.svc.Requeue(ctx))
	var summary string
	if err := f.st.DB().QueryRow(`SELECT COALESCE(summary, '') FROM runs WHERE id = ?`, job.RunID).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if summary != interruptReason {
		t.Errorf("stored summary = %q, want %q", summary, interruptReason)
	}
}

func TestComplete_HarvestKeepsDeclaredTextFieldsAsWritten(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	tp, errs := template.Parse("story", []byte(resolvedTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, Content: "---\ndepends_on: [18360400]\n---\nbody\n"})
	c := f.position(t, id)
	if !reflect.DeepEqual(c.Fields, map[string]any{"depends_on": []any{"18360400"}}) {
		t.Errorf("harvested fields = %#v", c.Fields)
	}
	if !strings.Contains(c.File, `"18360400"`) {
		t.Errorf("file = %q", c.File)
	}
}

func TestComplete_HarvestRecoversUnquotedPRTitle(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	tp, errs := template.Parse("story", []byte("---\nid: story\nversion: 1\nfields:\n  - { name: pr_title, type: string }\nsections:\n  - { heading: Scope }\n---\n"))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	const title = "feat(ui): open cards as tabs"
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, Content: "---\npr_title: " + title + "\n---\nbody\n"})
	c := f.position(t, id)
	if !reflect.DeepEqual(c.Fields, map[string]any{"pr_title": title}) {
		t.Errorf("harvested fields = %#v", c.Fields)
	}
	if r := f.records(t, "card harvest refused"); len(r) != 0 {
		t.Errorf("harvest refused = %v", r)
	}
	parsed, body, err := cardfile.Parse([]byte(c.File))
	if err != nil {
		t.Fatalf("rendered card does not parse: %v\n%s", err, c.File)
	}
	if got := parsed.FieldsAs(map[string]bool{"pr_title": true})["pr_title"]; got != title || body != "body\n" {
		t.Errorf("rendered card = %#v body %q\n%s", got, body, c.File)
	}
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

	job := f.dispatch(t, id)
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	fails("complete freshen update", f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK, Freshened: true}), nil)
	drop()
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

	f.exec(t, `UPDATE cards SET failed = 1, run_id = NULL WHERE id = ?`, id)
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	_, err = f.svc.Restart(ctx, id, RestartRequest{})
	fails("raced restart in done", err, ErrNotFailed)
	drop()
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id = ?`, id)
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	_, err = f.svc.Restart(ctx, id, RestartRequest{})
	fails("raced restart", err, ErrNotFailed)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+abort)
	_, err = f.svc.Restart(ctx, id, RestartRequest{})
	fails("restart update", err, nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	_, err = f.svc.Restart(ctx, id, RestartRequest{})
	fails("restart release", err, nil)
	f.exec(t, `UPDATE cards SET column_id = 'keep', sub_column = 'done', failed = 0 WHERE id = ?`, id)
	fails("keep publish release", f.svc.Publish(ctx, id), nil)
	drop()

	other := f.at(t, "check")
	f.exec(t, `UPDATE workspaces SET card_id = NULL`)
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	fails("bind idle", f.svc.Start(ctx, other), nil)
	drop()
	f.exec(t, `DELETE FROM workspaces`)
	drop = trigger("t", `BEFORE INSERT ON workspaces `+abort)
	fails("bind new", f.svc.Start(ctx, other), nil)
	drop()

	must(t, f.svc.Start(ctx, other))
	job = f.dispatch(t, other)
	drop = trigger("t", `BEFORE UPDATE ON runs `+abort)
	fails("requeue run update", f.svc.Requeue(ctx), nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+ignore)
	fails("raced requeue", f.svc.Requeue(ctx), ErrWrongPosition)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON cards `+abort)
	fails("requeue card update", f.svc.Requeue(ctx), nil)
	drop()
	drop = trigger("t", `BEFORE UPDATE ON workspaces `+abort)
	fails("requeue release", f.svc.Requeue(ctx), nil)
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

func TestComplete_CardUnreadable(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.exec(t, `UPDATE cards SET fields = 'x' WHERE id = ?`, id)
	if err := f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK}); err == nil || errors.Is(err, ErrWrongPosition) {
		t.Errorf("complete for an unreadable card: %v", err)
	}
}

func TestAnswer_InvalidBoard(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.submitted(t)
	must(t, f.svc.Start(ctx, id))
	f.defs.d.Board.Errors = []string{"broken"}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: false}); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("answer on an invalid board: %v", err)
	}
	f.defs.d.Board.Errors = nil
	if c := f.position(t, id); c.Attempts != 0 || c.Failed {
		t.Errorf("a refused answer changed the card: %+v", c)
	}
}

func TestRuns(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	id := f.at(t, "check")

	empty, err := f.svc.Runs(ctx, id)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("no runs = %v %v, want an empty non-nil slice", empty, err)
	}
	if _, err := f.svc.Runs(ctx, "ffff"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}

	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model)
		VALUES ('r-old', ?, ?, 'check', 'unit', 'gate', 1, '2026-12-20T08:00:00Z', '2026-12-20T08:01:00Z', 'ok', 0, 'secret summary', '/host/old.log', '')`, id, projectID)
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log, model)
		VALUES ('r-new', ?, ?, 'check', 'action', 'action', 2, '2026-12-20T09:00:00Z', '', 'p/m')`, id, projectID)
	zero := 0
	want := []RunItem{
		{ID: "r-new", Column: "check", Step: "action", Kind: "action", Attempt: 2, StartedAt: "2026-12-20T09:00:00Z", Model: "p/m"},
		{ID: "r-old", Column: "check", Step: "unit", Kind: "gate", Attempt: 1, StartedAt: "2026-12-20T08:00:00Z",
			EndedAt: "2026-12-20T08:01:00Z", Outcome: "ok", ExitCode: &zero, HasLog: true},
	}
	got, err := f.svc.Runs(ctx, id[:8])
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("runs = %+v %v, want %+v", got, err, want)
	}

	// An older row that cannot be scanned fails the list; the latest (clean) row still gets the card.
	f.exec(t, `UPDATE runs SET attempt = 'x' WHERE id = 'r-old'`)
	if _, err := f.svc.Runs(ctx, id); err == nil {
		t.Error("a corrupt older run must fail the list")
	}
	f.exec(t, `UPDATE runs SET attempt = 1 WHERE id = 'r-old'`)

	old := queryRunItems
	queryRunItems = func(context.Context, *sql.DB, string) (*sql.Rows, error) {
		return nil, errors.New("locked")
	}
	t.Cleanup(func() { queryRunItems = old })
	if _, err := f.svc.Runs(ctx, id); err == nil {
		t.Error("a failed query must fail the list")
	}
	queryRunItems = old

	f.st.Close()
	if _, err := f.svc.Runs(ctx, id); err == nil {
		t.Error("a closed store must fail the list")
	}
}

// mergeBoard has a command action, a command gate and a land publish so one card can see a
// gate result's facts merge and then land's later sha overwrite.
const mergeBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: ship
    wip: 1
    action: { type: command, run: make, timeout: 1m }
    gates:
      - { id: unit, type: command, run: go test }
    publish: { type: land, timeout: 2m }
`

func TestComplete_CommandGateFactsMergeKeepsBranchAndLandRewritesSHA(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, mergeBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 1, Dir: "/ws", RunLogs: "/runs"})
	id := f.at(t, "ship")
	f.exec(t, `UPDATE cards SET facts = '{"branch":"card-9"}' WHERE id = ?`, id)
	must(t, f.svc.Start(ctx, id))

	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0})

	job = f.dispatch(t, id)
	if job.Step != "unit" {
		t.Fatalf("second dispatch step = %q, want unit", job.Step)
	}
	firstSHA := strings.Repeat("a", 40)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Facts: map[string]any{"sha": firstSHA}})
	c := f.position(t, id)
	if !reflect.DeepEqual(c.Facts, map[string]any{"branch": "card-9", "sha": firstSHA}) {
		t.Fatalf("after command gate facts = %v, want branch kept and sha merged", c.Facts)
	}

	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	job = f.dispatch(t, id)
	if job.Kind != execute.KindLand || job.Step != "publish" {
		t.Fatalf("publish job = %+v, want land", job)
	}
	landSHA := strings.Repeat("b", 40)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Summary: "landed", Facts: map[string]any{"sha": landSHA}})
	c = f.position(t, id)
	if !reflect.DeepEqual(c.Facts, map[string]any{"branch": "card-9", "sha": landSHA}) {
		t.Errorf("after land facts = %v, want branch kept and sha rewritten", c.Facts)
	}
}
