package cards

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// landBoard has a human entry and a column that only lands.
const landBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: ship
    wip: 1
    publish: { type: land, timeout: 2m }
`

// landing is a card in ship's done, bound to a workspace, on branch card-1.
func landing(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, landBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 1, Dir: "/ws", RunLogs: "/runs"})
	id := f.at(t, "ship")
	must(t, f.svc.Start(context.Background(), id))
	f.exec(t, `UPDATE cards SET sub_column = 'done', facts = '{"branch":"card-1"}' WHERE id = ?`, id)
	return f, id
}

func TestLand_DispatchAndLand(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	if job.Kind != execute.KindLand || job.Step != "publish" || job.Branch != "card-1" || job.Timeout.Minutes() != 2 || job.Dir != "/ws/acme/tools/ws1" {
		t.Errorf("job = %+v", job)
	}
	if c := f.position(t, id); c.Running != "publish" || c.LastRun.Kind != execute.KindLand {
		t.Errorf("running = %+v %+v", c.Running, c.LastRun)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Summary: "landed card-1 at abc"})
	c := f.position(t, id)
	if c.Position != (Position{"ship", Published}) || c.Failed || c.LastRun.Summary != "landed card-1 at abc" {
		t.Errorf("landed = %+v %+v", c.Position, c.LastRun)
	}
	if f.free(t) != 1 {
		t.Error("a landed card keeps its workspace")
	}
}

func TestLand_PublishesWithShaFact(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Summary: "landed card-1 at abc",
		Facts: map[string]any{"sha": "abc"}})
	c := f.position(t, id)
	if c.Position != (Position{"ship", Published}) || c.Failed {
		t.Errorf("landed = %+v failed %v", c.Position, c.Failed)
	}
	if c.Facts["sha"] != "abc" || c.Facts["branch"] != "card-1" {
		t.Errorf("facts = %v", c.Facts)
	}
}

func TestLand_RecordsFactsEvent(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Facts: map[string]any{"sha": "abc"}})
	ev := f.events(t, id)
	last := ev[len(ev)-1]
	if !strings.HasPrefix(last, `facts@`) || !strings.Contains(last, `"keys":["sha"]`) || !strings.Contains(last, `"source":"run"`) {
		t.Errorf("land facts event = %q in %v", last, ev)
	}
}

func TestLand_FailureRestartsAtPublish(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1,
		Summary: "rebase of card-1 onto origin/main conflicts in: a.go"})
	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || !c.Failed || c.Attempts != 1 {
		t.Errorf("failed land = %+v failed %v attempts %d", c.Position, c.Failed, c.Attempts)
	}
	if f.free(t) != 0 {
		t.Error("a failed land must keep its workspace for the fix")
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["column"] != "ship" {
		t.Errorf("card failed = %v", r)
	}
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("a failed land must not run again until restarted: %v", err)
	}

	got, err := f.svc.Restart(ctx, id, RestartRequest{})
	must(t, err)
	if got.Position != (Position{"ship", Done}) || got.Failed || got.Attempts != 0 {
		t.Errorf("restarted = %+v", got)
	}
	if f.free(t) != 0 {
		t.Error("a restart in done keeps the workspace")
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["sub_column"] != Done {
		t.Errorf("card restarted = %v", r)
	}
	if r := f.records(t, "workspace released"); len(r) != 0 {
		t.Errorf("workspace released = %v", r)
	}
	if ev := f.events(t, id); ev[len(ev)-1] != `restart@5 {"column":"ship","from_sub_column":"done","to":"publish"}` {
		t.Errorf("events = %v", ev)
	}
	if again := f.dispatch(t, id); again.Kind != execute.KindLand || again.Dir != job.Dir {
		t.Errorf("redispatch = %+v", again)
	}
}

func TestLand_RestartWithBranchFactRedispatches(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	f.exec(t, `UPDATE cards SET facts = '{}' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "no card branch to land: facts.branch is not set"})
	if c := f.position(t, id); !c.Failed || c.Position != (Position{"ship", Done}) {
		t.Fatalf("failed land without branch = %+v", c)
	}
	got, err := f.svc.Restart(ctx, id, RestartRequest{Facts: map[string]string{"branch": "card-1"}})
	must(t, err)
	if got.Position != (Position{"ship", Done}) || got.Facts["branch"] != "card-1" || got.Failed {
		t.Errorf("restarted = %+v facts %v", got, got.Facts)
	}
	again := f.dispatch(t, id)
	if again.Branch != "card-1" || again.Kind != execute.KindLand || again.Dir != job.Dir {
		t.Errorf("redispatch = %+v", again)
	}
}

func TestLand_InterruptedLandStaysInDone(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	job := f.dispatch(t, id)
	moved := len(f.records(t, "card moved"))
	must(t, f.svc.Requeue(ctx))
	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || c.Running != "" || c.Failed || c.LastRun.Outcome != Interrupted {
		t.Errorf("after requeue = %+v running %q %+v", c.Position, c.Running, c.LastRun)
	}
	if f.free(t) != 0 {
		t.Error("an interrupted land keeps its workspace")
	}
	if r := f.records(t, "run interrupted"); len(r) != 1 || r[0]["kind"] != execute.KindLand || r[0]["run_id"] != job.RunID {
		t.Errorf("run interrupted = %v", r)
	}
	if len(f.records(t, "card moved")) != moved || len(f.records(t, "workspace released")) != 0 {
		t.Error("an interrupted land neither moves nor releases")
	}
	if again := f.dispatch(t, id); !reflect.DeepEqual([]string{again.Kind, again.Dir}, []string{execute.KindLand, job.Dir}) {
		t.Errorf("redispatch = %+v", again)
	}
}
