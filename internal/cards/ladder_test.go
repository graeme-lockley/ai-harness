package cards

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
)

// ladderBoard climbs cheap twice, a model server.yaml does not define, then strong; a command
// gate follows the action.
const ladderBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: climb
    wip: unlimited
    action:
      type: agent
      prompt: prompts/implement.md
      escalation: [{ model: cheap, attempts: 2 }, { model: missing }, { model: strong, attempts: 1 }]
    gates:
      - { id: unit, type: command, run: go test }
`

func ladderFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, ladderBoard)
	f.svc.SetWorkspaces(Workspaces{Agents: 9, Dir: t.TempDir(), RunLogs: t.TempDir()})
	f.svc.SetServerConfig(serverconfig.Config{Models: map[string]string{"cheap": "litellm/auto", "strong": "litellm/smart"}})
	return f
}

func TestDispatch_ClimbsTheLadder(t *testing.T) {
	f := ladderFixture(t)
	id := f.doing(t, "climb", 0)
	attempt := func(n int, model, modelErr string) execute.Job {
		t.Helper()
		job := f.dispatch(t, id)
		if job.Step != "action" || job.Model != model || job.ModelError != modelErr {
			t.Fatalf("attempt %d: step %q model %q error %q", n, job.Step, job.Model, job.ModelError)
		}
		if c := f.position(t, id); c.LastRun.Attempt != n || c.LastRun.Model != model {
			t.Errorf("attempt %d: last run %+v", n, c.LastRun)
		}
		return job
	}

	job := attempt(1, "litellm/auto", "")
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})

	job = attempt(2, "litellm/auto", "")
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK})
	gate := f.dispatch(t, id)
	if gate.Step != "unit" || gate.Model != "" {
		t.Fatalf("gate = %+v", gate)
	}
	if c := f.position(t, id); c.LastRun.Model != "" {
		t.Errorf("a command run has no model: %+v", c.LastRun)
	}
	f.complete(t, execute.Result{RunID: gate.RunID, Outcome: execute.Stuck, ExitCode: 1})

	job = attempt(3, "", `model "missing" is not defined in server.yaml`)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, Summary: "no model"})

	job = attempt(4, "litellm/smart", "")
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck})
	if c := f.position(t, id); !c.Failed || c.Attempts != 4 {
		t.Errorf("the ladder's four attempts are used up: %+v", c)
	}
}


func TestComplete_UnavailableCountsNoAttempt(t *testing.T) {
	f := ladderFixture(t)
	id := f.doing(t, "climb", 0)
	woken := 0
	f.svc.SetNotifier(func(string) { woken++ })

	job := f.dispatch(t, id)
	if job.Kind != execute.KindAgent || job.Model != "litellm/auto" || job.Slot != 0 {
		t.Fatalf("job = %+v", job)
	}
	if got := f.slot(t, id); got != 0 {
		t.Fatalf("slot = %d", got)
	}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Unavailable, ExitCode: -1, Summary: "gateway down (UND_ERR_CONNECT_TIMEOUT)"})

	c := f.position(t, id)
	if c.Position != (Position{"climb", Doing}) || c.Step != 0 || c.Attempts != 0 || c.Failed || c.Running != "" {
		t.Errorf("after unavailable = %+v", c)
	}
	if c.LastRun == nil || c.LastRun.Outcome != execute.Unavailable || c.LastRun.Summary != "gateway down (UND_ERR_CONNECT_TIMEOUT)" || c.LastRun.Attempt != 1 {
		t.Errorf("last run = %+v", c.LastRun)
	}
	if got := f.slot(t, id); got != 0 || f.freeSlots(t) != 8 {
		t.Errorf("slot = %d free = %d; the unavailable card keeps its slot", got, f.freeSlots(t))
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id); n != 1 || f.free(t) != 8 {
		t.Errorf("workspace bound = %d free = %d; the unavailable card keeps its workspace", n, f.free(t))
	}
	if woken != 1 {
		t.Errorf("notified = %d, want 1", woken)
	}
	if r := f.records(t, "card failed"); len(r) != 0 {
		t.Errorf("card failed = %v", r)
	}
	if r := f.records(t, "card moved"); len(r) != 0 {
		t.Errorf("card moved = %v", r)
	}
	if r := f.records(t, "slot released"); len(r) != 0 || len(f.records(t, "workspace released")) != 0 {
		t.Errorf("released on unavailable: %v", r)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `run@`) || !strings.Contains(ev[len(ev)-1], `"outcome":"unavailable"`) {
		t.Errorf("events = %v", ev)
	}

	again := f.dispatch(t, id)
	if again.Model != "litellm/auto" || again.Slot != 0 || again.Dir != job.Dir || again.Workspace != job.Workspace {
		t.Errorf("retry = %+v; want the same model, slot and workspace", again)
	}
	if c := f.position(t, id); c.LastRun.Attempt != 1 {
		t.Errorf("retry counted an attempt: %+v", c.LastRun)
	}
}

func TestDispatch_PastTheLadderFails(t *testing.T) {
	ctx := context.Background()
	f := ladderFixture(t)
	id := f.doing(t, "climb", 0)
	f.exec(t, `UPDATE cards SET attempts = 4 WHERE id = ?`, id)
	woken := 0
	f.svc.SetNotifier(func(string) { woken++ })

	_, err := f.svc.Dispatch(ctx, id)
	if !errors.Is(err, ErrLadderExhausted) || !strings.Contains(err.Error(), "past attempt 4 of climb") {
		t.Fatalf("dispatch past the ladder: %v", err)
	}
	c := f.position(t, id)
	if !c.Failed || c.Attempts != 4 || c.LastRun != nil || c.Slot != nil || woken != 1 {
		t.Errorf("exhausted card = %+v woken %d", c, woken)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, id); n != 0 {
		t.Error("no workspace is bound for a run that is not made")
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["level"] != "WARN" || r[0]["column"] != "climb" || r[0]["attempts"] != float64(4) {
		t.Errorf("card failed = %v", r)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], `failed@`) || !strings.Contains(ev[len(ev)-1], `"attempts":4`) {
		t.Errorf("events = %v", ev)
	}
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("dispatch a failed card: %v", err)
	}
}

func TestDispatch_PastTheLadderErrors(t *testing.T) {
	ctx := context.Background()
	f := ladderFixture(t)
	id := f.doing(t, "climb", 0)
	f.exec(t, `UPDATE cards SET attempts = 9 WHERE id = ?`, id)

	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("raced exhaust: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)
	f.exec(t, `CREATE TRIGGER t BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Dispatch(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("exhaust update: %v", err)
	}
	f.exec(t, `DROP TRIGGER t`)
	if c := f.position(t, id); c.Failed {
		t.Error("a failed exhaust leaves the card as it was")
	}
}
