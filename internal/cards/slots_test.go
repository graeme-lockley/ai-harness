package cards

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// agentBoard has a human entry, an agent column with a human gate and a command publish, and
// an agent column that keeps its output.
const agentBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/implement.md, escalation: [{ model: cheap, attempts: 2 }] }
    gates:
      - { id: sign, type: human }
    publish: { type: command, run: ship }
  - id: polish
    wip: unlimited
    action: { type: agent, prompt: prompts/polish.md }
    publish: { type: keep }
`

func agentFixture(t *testing.T, agents int) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, agentBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: agents, Dir: "/ws", RunLogs: "/runs"})
	return f
}

func (f *fixture) freeSlots(t *testing.T) int {
	t.Helper()
	n, err := f.svc.FreeSlots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// slot is the agent slot a card holds, or -1.
func (f *fixture) slot(t *testing.T, id string) int {
	t.Helper()
	if s := f.position(t, id).Slot; s != nil {
		return *s
	}
	return -1
}

func TestSlots_StartTakesTheLowestFree(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	a, b, c := f.at(t, "build"), f.at(t, "build"), f.at(t, "build")
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, b))
	if f.slot(t, a) != 0 || f.slot(t, b) != 1 || f.freeSlots(t) != 0 {
		t.Errorf("slots a=%d b=%d free=%d", f.slot(t, a), f.slot(t, b), f.freeSlots(t))
	}
	if flow, err := f.svc.Flow(ctx, projectID, "build"); err != nil || !flow[0].Slotted || !flow[0].Bound || flow[1].Slotted {
		t.Errorf("flow = %+v %v", flow, err)
	}
	if err := f.svc.Start(ctx, c); !errors.Is(err, ErrNoSlot) || !strings.Contains(err.Error(), "all 2 agent slots") {
		t.Errorf("start past the slots: %v", err)
	}
	if got := f.position(t, c); got.Position != (Position{"build", Ready}) || got.Slot != nil {
		t.Errorf("refused start moved the card: %+v", got.Position)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces`); n != 2 {
		t.Errorf("a refused start bound a workspace: %d", n)
	}
	r := f.records(t, "slot taken")
	if len(r) != 2 || r[0]["slot"] != float64(0) || r[0]["card"] != a || r[0]["project"] != "acme/tools" || r[1]["slot"] != float64(1) {
		t.Errorf("slot taken = %v", r)
	}

	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, a)
	_, err := f.svc.Restart(ctx, a, RestartRequest{})
	must(t, err)
	if f.slot(t, a) != -1 || f.freeSlots(t) != 1 {
		t.Errorf("restart kept slot %d", f.slot(t, a))
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["slot"] != float64(0) || r[0]["card"] != a {
		t.Errorf("slot released = %v", r)
	}
	must(t, f.svc.Start(ctx, c))
	if f.slot(t, c) != 0 {
		t.Errorf("the lowest free slot is 0, got %d", f.slot(t, c))
	}

	human := f.submitted(t)
	must(t, f.svc.Start(ctx, human))
	if f.slot(t, human) != -1 {
		t.Error("a human column takes no slot")
	}
}

func TestSlots_BurnDown(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	a, b, c := f.at(t, "build"), f.at(t, "build"), f.at(t, "build")
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, b))
	f.svc.SetAgents(1)
	if f.freeSlots(t) != 0 || f.slot(t, b) != 1 {
		t.Errorf("lowering agents kills nothing: free=%d b=%d", f.freeSlots(t), f.slot(t, b))
	}
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, a)
	_, err := f.svc.Restart(ctx, a, RestartRequest{})
	must(t, err)
	if err := f.svc.Start(ctx, c); !errors.Is(err, ErrNoSlot) {
		t.Errorf("one slot is still held over the new limit: %v", err)
	}
	f.svc.SetAgents(3)
	if f.freeSlots(t) != 2 || f.free(t) != 2 {
		t.Errorf("raising agents frees slots and workspaces at once: slots %d workspaces %d", f.freeSlots(t), f.free(t))
	}
	must(t, f.svc.Start(ctx, c))
}

func TestSlots_ReleasedOnPublish(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})
	if f.slot(t, id) != 0 {
		t.Error("a failed attempt keeps the slot")
	}
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	job = f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if c := f.position(t, id); c.Position != (Position{"build", Published}) || c.Slot != nil {
		t.Errorf("published = %+v slot %v", c.Position, c.Slot)
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["slot"] != float64(0) {
		t.Errorf("slot released = %v", r)
	}

	keep := f.at(t, "polish")
	must(t, f.svc.Start(ctx, keep))
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, keep)
	must(t, f.svc.Publish(ctx, keep))
	if f.slot(t, keep) != -1 || f.freeSlots(t) != 1 {
		t.Errorf("keep publish kept slot %d", f.slot(t, keep))
	}
	if r := f.records(t, "slot released"); len(r) != 2 || r[1]["card"] != keep {
		t.Errorf("slot released = %v", r)
	}
}

func TestSlots_DispatchTakesOneWhenNoneIsHeld(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	a, b := f.at(t, "build"), f.at(t, "build")
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id IN (?, ?)`, a, b)
	job := f.dispatch(t, a)
	if f.slot(t, a) != 0 || job.Workspace != "ws1" || job.Slot != 0 {
		t.Errorf("dispatch slot %d job %+v", f.slot(t, a), job)
	}
	if r := f.records(t, "slot taken"); len(r) != 1 || r[0]["card"] != a {
		t.Errorf("slot taken = %v", r)
	}
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: "/runs"})
	f.exec(t, `UPDATE cards SET slot = 1 WHERE id = ?`, f.submitted(t))
	if _, err := f.svc.Dispatch(ctx, b); !errors.Is(err, ErrNoSlot) {
		t.Errorf("dispatch without a free slot: %v", err)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if _, err := f.svc.Answer(ctx, a, AnswerRequest{Pass: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Dispatch(ctx, a); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("a human gate is not dispatched: %v", err)
	}
}

func TestSlots_RequeueReleases(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	var all int
	f.svc.SetSlotNotifier(func() { all++ })
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	f.dispatch(t, id)
	must(t, f.svc.Requeue(ctx))
	if f.slot(t, id) != -1 {
		t.Error("requeue kept the slot")
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["card"] != id {
		t.Errorf("slot released = %v", r)
	}
	if all != 1 {
		t.Errorf("requeue woke every project %d times, want 1", all)
	}
}

func TestSlots_ReleaseWakesEveryProject(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	var all, notified int
	f.svc.SetSlotNotifier(func() { all++ })
	f.svc.SetNotifier(func(string) { notified++ })
	id := f.at(t, "polish")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	must(t, f.svc.Finish(ctx, id))
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["card"] != id || all != 1 {
		t.Errorf("finish: slot released = %v wakeAll = %d", r, all)
	}
	if notified == 0 {
		t.Error("finish must still notify the card's project")
	}

	kept := f.at(t, "polish")
	must(t, f.svc.Start(ctx, kept))
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, kept)
	must(t, f.svc.Publish(ctx, kept))
	if r := f.records(t, "slot released"); len(r) != 2 || r[1]["card"] != kept || all != 2 {
		t.Errorf("publish: slot released = %v wakeAll = %d", r, all)
	}
}

func TestSlots_ReleaseWithoutASlotDoesNotWakeEveryProject(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	var all, notified int
	f.svc.SetSlotNotifier(func() { all++ })
	f.svc.SetNotifier(func(string) { notified++ })

	id := f.submitted(t)
	must(t, f.svc.Start(ctx, id))
	_, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true})
	must(t, err)
	_, err = f.svc.Answer(ctx, id, AnswerRequest{Pass: true})
	must(t, err)
	must(t, f.svc.Finish(ctx, id))
	if all != 0 {
		t.Errorf("human-column finish woke every project %d times", all)
	}
	must(t, f.svc.Publish(ctx, id))
	must(t, f.svc.Pull(ctx, id))
	must(t, f.svc.Start(ctx, id))
	must(t, f.svc.Finish(ctx, id))
	must(t, f.svc.Publish(ctx, id))
	before := notified
	must(t, f.svc.Pull(ctx, id))
	if all != 0 || notified == before {
		t.Errorf("pull into closed: wakeAll = %d notify %d -> %d", all, before, notified)
	}
	if r := f.records(t, "slot released"); len(r) != 0 {
		t.Errorf("slot released = %v", r)
	}
}

func TestSlots_List(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 2)
	if held, err := f.svc.Slots(ctx); err != nil || len(held) != 0 {
		t.Errorf("no slots held = %v %v", held, err)
	}
	a, b := f.at(t, "build"), f.at(t, "build")
	must(t, f.svc.Start(ctx, a))
	must(t, f.svc.Start(ctx, b))
	job := f.dispatch(t, b)
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, log)
	           VALUES ('gate', ?, ?, 'build', 'shape', 'gate', 1, '9999', '9999', 'stuck', '')`, b, projectID)
	held, err := f.svc.Slots(ctx)
	want := []HeldSlot{
		{Slot: 0, Card: a, Project: "acme/tools"},
		{Slot: 1, Card: b, Project: "acme/tools", Running: true, Log: job.Log},
	}
	if err != nil || !reflect.DeepEqual(held, want) {
		t.Errorf("slots = %+v %v", held, err)
	}

	f.exec(t, `UPDATE cards SET slot = 'x' WHERE id = ?`, a)
	if _, err := f.svc.Slots(ctx); err == nil {
		t.Error("a corrupt slot must fail the list")
	}
	f.exec(t, `ALTER TABLE cards RENAME COLUMN slot TO held`)
	if _, err := f.svc.Slots(ctx); err == nil {
		t.Error("slots without the column must fail")
	}
}

func TestSlots_Errors(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	id := f.at(t, "build")
	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE OF slot ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Start(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("take slot: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)
	f.exec(t, `ALTER TABLE cards RENAME COLUMN slot TO held`)
	if _, err := f.svc.FreeSlots(ctx); err == nil {
		t.Error("free slots without the column must fail")
	}
}

func TestSlots_ReleasedWhenACardReachesDone(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	if f.slot(t, id) != 0 || f.freeSlots(t) != 0 {
		t.Fatalf("start held slot %d free %d", f.slot(t, id), f.freeSlots(t))
	}
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); err != nil {
		t.Fatal(err)
	}
	if f.slot(t, id) != 0 {
		t.Fatal("a card still in doing keeps its slot")
	}
	must(t, f.svc.Finish(ctx, id))
	if got := f.position(t, id); got.Position != (Position{"build", Done}) || got.Slot != nil {
		t.Errorf("done = %+v slot %v", got.Position, got.Slot)
	}
	if f.freeSlots(t) != 1 {
		t.Errorf("free slots at done = %d, want 1", f.freeSlots(t))
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["slot"] != float64(0) ||
		r[0]["card"] != id || r[0]["project"] != "acme/tools" {
		t.Errorf("slot released = %v", r)
	}
}

func TestSlots_FailedPublishHoldsNoSlot(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	var all int
	f.svc.SetSlotNotifier(func() { all++ })
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); err != nil {
		t.Fatal(err)
	}
	must(t, f.svc.Finish(ctx, id))
	for i := 0; i < 2; i++ {
		job = f.dispatch(t, id)
		f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, Summary: "ship failed"})
	}
	c := f.position(t, id)
	if c.Position != (Position{"build", Done}) || !c.Failed || c.Slot != nil {
		t.Errorf("failed publish = %+v slot %v failed %v", c.Position, c.Slot, c.Failed)
	}
	if f.freeSlots(t) != 1 {
		t.Errorf("a failed publish in done holds a slot: free = %d", f.freeSlots(t))
	}
	if f.free(t) != 0 {
		t.Errorf("a failed publish in done must keep its workspace bound: free workspaces = %d", f.free(t))
	}
	if r := f.records(t, "slot released"); len(r) != 1 || all != len(r) {
		t.Errorf("slot released = %v wakeAll = %d", r, all)
	}
}
