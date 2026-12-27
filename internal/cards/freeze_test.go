package cards

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

type freezeCall struct {
	projectID string
	boardID   string
	tx        bool
	db        bool
}

type freezeProbe struct {
	frozen bool
	err    error
	calls  []freezeCall
}

func (p *freezeProbe) Frozen(_ context.Context, q store.Queryer, projectID, boardID string) (bool, error) {
	c := freezeCall{projectID: projectID, boardID: boardID}
	switch q.(type) {
	case *sql.Tx:
		c.tx = true
	case *sql.DB:
		c.db = true
	}
	p.calls = append(p.calls, c)
	if p.err != nil {
		return false, p.err
	}
	return p.frozen, nil
}

func (p *freezeProbe) set(frozen bool) { p.frozen = frozen }

func attachFreeze(f *fixture) *freezeProbe {
	p := &freezeProbe{}
	f.svc.SetFreezeState(p)
	return p
}

func TestService_FrozenDelegatesAndDefaults(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if frozen, err := f.svc.Frozen(ctx, projectID, "build"); frozen || err != nil {
		t.Errorf("unset freeze state = %v, %v", frozen, err)
	}
	p := attachFreeze(f)
	got, err := f.svc.Frozen(ctx, projectID, "build")
	if got || err != nil {
		t.Errorf("active board = %v, %v", got, err)
	}
	if len(p.calls) != 1 || p.calls[0].projectID != projectID || p.calls[0].boardID != "build" || !p.calls[0].db || p.calls[0].tx {
		t.Errorf("Frozen read calls = %+v", p.calls)
	}
	p.set(true)
	got, err = f.svc.Frozen(ctx, projectID, "build")
	if !got || err != nil {
		t.Errorf("frozen board = %v, %v", got, err)
	}
	p.err = errors.New("freeze unavailable")
	if _, err := f.svc.Frozen(ctx, projectID, "build"); !errors.Is(err, p.err) {
		t.Errorf("lookup error = %v", err)
	}
}

func TestFrozen_LookupErrors(t *testing.T) {
	ctx := context.Background()

	f := agentFixture(t, 1)
	p := attachFreeze(f)
	id := f.at(t, "build")
	events := f.events(t, id)
	p.err = errors.New("freeze unavailable")
	if err := f.svc.Start(ctx, id); !errors.Is(err, p.err) || errors.Is(err, ErrFrozen) {
		t.Errorf("Start lookup error = %v", err)
	}
	if c := f.position(t, id); c.Position != (Position{"build", Ready}) || c.Slot != nil || f.freeSlots(t) != 1 || f.free(t) != 1 {
		t.Errorf("Start lookup error changed capacity: %+v free %d slots %d", c, f.free(t), f.freeSlots(t))
	}
	if !reflect.DeepEqual(f.events(t, id), events) {
		t.Errorf("Start lookup error wrote events: %v", f.events(t, id))
	}

	pf := promptFixture(t)
	pp := attachFreeze(pf)
	dispID := pf.doing(t, "build", 0)
	pf.exec(t, `UPDATE cards SET attempts = 1 WHERE id = ?`, dispID)
	dispEvents := pf.events(t, dispID)
	pp.err = errors.New("freeze unavailable")
	if _, err := pf.svc.Dispatch(ctx, dispID); !errors.Is(err, pp.err) || errors.Is(err, ErrFrozen) {
		t.Errorf("Dispatch lookup error = %v", err)
	}
	if c := pf.position(t, dispID); c.Running != "" || c.Failed || pf.count(t, `SELECT COUNT(*) FROM runs`) != 0 || pf.freeSlots(t) != 9 {
		t.Errorf("Dispatch lookup error changed card/capacity: %+v runs %d slots %d", c, pf.count(t, `SELECT COUNT(*) FROM runs`), pf.freeSlots(t))
	}
	if !reflect.DeepEqual(pf.events(t, dispID), dispEvents) {
		t.Errorf("Dispatch lookup error wrote events: %v", pf.events(t, dispID))
	}

	rf, rid := landing(t)
	rp := attachFreeze(rf)
	job := rf.dispatch(t, rid)
	rf.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "failed"})
	restartEvents := rf.events(t, rid)
	rp.err = errors.New("freeze unavailable")
	if _, err := rf.svc.Restart(ctx, rid, RestartRequest{ToAction: true}); !errors.Is(err, rp.err) || errors.Is(err, ErrFrozen) {
		t.Errorf("Restart lookup error = %v", err)
	}
	if c := rf.position(t, rid); c.Position != (Position{"ship", Done}) || !c.Failed || rf.free(t) != 0 {
		t.Errorf("Restart lookup error changed failed card: %+v free %d", c, rf.free(t))
	}
	if !reflect.DeepEqual(rf.events(t, rid), restartEvents) {
		t.Errorf("Restart lookup error wrote events: %v", rf.events(t, rid))
	}
}

func TestStart_FrozenBoardRefusesAgentColumn(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	p := attachFreeze(f)
	p.set(true)
	id := f.at(t, "build")
	events := f.events(t, id)
	err := f.svc.Start(ctx, id)
	if !errors.Is(err, ErrFrozen) || !strings.Contains(err.Error(), "resume the board first") {
		t.Fatalf("Start on frozen board = %v", err)
	}
	c := f.position(t, id)
	if c.Position != (Position{"build", Ready}) || c.Step != 0 || c.Slot != nil {
		t.Errorf("refused Start moved the card: %+v", c)
	}
	if f.freeSlots(t) != 1 || f.free(t) != 1 || f.count(t, `SELECT COUNT(*) FROM workspaces`) != 0 || f.count(t, `SELECT COUNT(*) FROM runs`) != 0 {
		t.Errorf("refused Start took capacity: slots %d free %d workspaces %d runs %d",
			f.freeSlots(t), f.free(t), f.count(t, `SELECT COUNT(*) FROM workspaces`), f.count(t, `SELECT COUNT(*) FROM runs`))
	}
	if !reflect.DeepEqual(f.events(t, id), events) {
		t.Errorf("refused Start wrote events: %v", f.events(t, id))
	}
	if len(f.records(t, "card moved")) != 0 {
		t.Errorf("refused Start logged a move: %v", f.records(t, "card moved"))
	}
}

func TestStart_FrozenBoardAllowsNonAgentColumns(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	p := attachFreeze(f)
	p.set(true)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"check", Doing}) {
		t.Errorf("command column Start = %+v", c)
	}
	human := f.submitted(t)
	must(t, f.svc.Start(ctx, human))
	if c := f.position(t, human); c.Position != (Position{"intake", Doing}) {
		t.Errorf("human column Start = %+v", c)
	}
	if len(p.calls) != 0 {
		t.Errorf("non-agent columns read freeze state: %+v", p.calls)
	}
}

func TestStart_FrozenCheckUsesActiveTransaction(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	p := attachFreeze(f)
	p.set(true)
	id := f.at(t, "build")
	if err := f.svc.Start(ctx, id); !errors.Is(err, ErrFrozen) {
		t.Fatalf("Start = %v", err)
	}
	if len(p.calls) != 1 || !p.calls[0].tx || p.calls[0].db || p.calls[0].projectID != projectID || p.calls[0].boardID != "build" {
		t.Errorf("Start freeze read = %+v", p.calls)
	}
}

func TestDispatch_FrozenBoardRefusesAgentStep(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	p := attachFreeze(f)
	p.set(true)
	id := f.doing(t, "build", 0)
	events := f.events(t, id)
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrFrozen) || !strings.Contains(err.Error(), "resume the board first") {
		t.Fatalf("Dispatch on frozen board = %v", err)
	}
	c := f.position(t, id)
	if c.Position != (Position{"build", Doing}) || c.Running != "" || c.LastRun != nil || c.Failed || c.Slot != nil {
		t.Errorf("refused Dispatch changed the card: %+v", c)
	}
	if f.freeSlots(t) != 9 || f.count(t, `SELECT COUNT(*) FROM workspaces`) != 0 || f.count(t, `SELECT COUNT(*) FROM runs`) != 0 {
		t.Errorf("refused Dispatch took capacity: slots %d workspaces %d runs %d",
			f.freeSlots(t), f.count(t, `SELECT COUNT(*) FROM workspaces`), f.count(t, `SELECT COUNT(*) FROM runs`))
	}
	if !reflect.DeepEqual(f.events(t, id), events) {
		t.Errorf("refused Dispatch wrote events: %v", f.events(t, id))
	}

	// A retry past the ladder is refused as frozen, not exhausted.
	exhausted := f.doing(t, "build", 0)
	f.exec(t, `UPDATE cards SET attempts = 99 WHERE id = ?`, exhausted)
	if _, err := f.svc.Dispatch(ctx, exhausted); !errors.Is(err, ErrFrozen) {
		t.Errorf("Dispatch past the ladder on frozen board = %v", err)
	}
	if c := f.position(t, exhausted); c.Failed || c.Attempts != 99 || c.Running != "" {
		t.Errorf("frozen exhaustion changed the card: %+v", c)
	}
}

func TestDispatch_FrozenCheckUsesActiveTransaction(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	p := attachFreeze(f)
	p.set(true)
	id := f.doing(t, "build", 0)
	if _, err := f.svc.Dispatch(ctx, id); !errors.Is(err, ErrFrozen) {
		t.Fatalf("Dispatch = %v", err)
	}
	if len(p.calls) != 1 || !p.calls[0].tx || p.calls[0].db || p.calls[0].projectID != projectID || p.calls[0].boardID != "build" {
		t.Errorf("Dispatch freeze read = %+v", p.calls)
	}
}

func TestDispatch_FrozenBoardAllowsCommandAndLand(t *testing.T) {
	ctx := context.Background()

	f := runFixture(t, 1)
	p := attachFreeze(f)
	p.set(true)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	if job.Step != "action" || job.Kind != execute.KindCommand || job.Run != "make" {
		t.Errorf("command job on frozen board = %+v", job)
	}

	lf, lid := landing(t)
	lp := attachFreeze(lf)
	lp.set(true)
	landJob := lf.dispatch(t, lid)
	if landJob.Kind != execute.KindLand || landJob.Step != "publish" || landJob.Branch != "card-1" {
		t.Errorf("land job on frozen board = %+v", landJob)
	}
	if len(p.calls) != 0 || len(lp.calls) != 0 {
		t.Errorf("non-agent dispatch read freeze state: %+v %+v", p.calls, lp.calls)
	}
}

func TestDispatch_FrozenBoardAllowsCommandGate(t *testing.T) {
	ctx := context.Background()
	f := runFixture(t, 1)
	p := attachFreeze(f)
	id := f.at(t, "check")
	must(t, f.svc.Start(ctx, id))
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0})
	p.set(true)
	job = f.dispatch(t, id)
	if job.Step != "unit" || job.Run != "go test" || job.Kind != execute.KindCommand {
		t.Errorf("command gate job on frozen board = %+v", job)
	}
	if len(p.calls) != 0 {
		t.Errorf("command gate dispatch read freeze state: %+v", p.calls)
	}
}

func TestComplete_FrozenBoardAcceptsInFlightAgentRun(t *testing.T) {
	ctx := context.Background()
	f := promptFixture(t)
	p := attachFreeze(f)
	id := f.doing(t, "build", 0)
	job := f.dispatch(t, id)
	before := len(p.calls)
	p.set(true)
	must(t, f.svc.Complete(ctx, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0}))
	c := f.position(t, id)
	if c.Step != 1 || c.Running != "" || c.LastRun == nil || c.LastRun.Outcome != execute.OK || c.Slot == nil {
		t.Errorf("in-flight run on frozen board = %+v last %+v", c, c.LastRun)
	}
	if len(p.calls) != before {
		t.Errorf("Complete read freeze state: %+v", p.calls[before:])
	}
}

func TestRestart_FrozenBoardRefused(t *testing.T) {
	ctx := context.Background()

	f, id := landing(t)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "failed land"})
	p := attachFreeze(f)
	p.set(true)
	events := f.events(t, id)
	_, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true})
	if !errors.Is(err, ErrFrozen) || !strings.Contains(err.Error(), "resume the board first") {
		t.Fatalf("Restart on frozen board = %v", err)
	}
	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || !c.Failed || c.Attempts != 1 || f.free(t) != 0 {
		t.Errorf("refused Restart changed failed card: %+v free %d", c, f.free(t))
	}
	if !reflect.DeepEqual(f.events(t, id), events) {
		t.Errorf("refused Restart wrote events: %v", f.events(t, id))
	}
	if len(f.records(t, "card restarted")) != 0 || len(f.records(t, "workspace released")) != 0 {
		t.Errorf("refused Restart logged work: %v %v", f.records(t, "card restarted"), f.records(t, "workspace released"))
	}
	if len(p.calls) != 1 || !p.calls[0].tx {
		t.Errorf("Restart freeze read = %+v", p.calls)
	}

	// The rule is board-wide: a failed card in a command column is refused too.
	cf := runFixture(t, 1)
	cp := attachFreeze(cf)
	cmdID := cf.at(t, "check")
	must(t, cf.svc.Start(ctx, cmdID))
	cf.exec(t, `UPDATE cards SET sub_column = 'doing', failed = 1, attempts = 2 WHERE id = ?`, cmdID)
	cp.set(true)
	if _, err := cf.svc.Restart(ctx, cmdID, RestartRequest{}); !errors.Is(err, ErrFrozen) {
		t.Errorf("Restart of command-column failure on frozen board = %v", err)
	}
	if c := cf.position(t, cmdID); !c.Failed {
		t.Errorf("refused command-column Restart cleared failure: %+v", c)
	}
}

func TestRestart_AfterResumeSucceeds(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "failed land"})
	p := attachFreeze(f)
	p.set(true)
	if _, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true}); !errors.Is(err, ErrFrozen) {
		t.Fatalf("Restart while frozen = %v", err)
	}
	p.set(false)
	got, err := f.svc.Restart(ctx, id, RestartRequest{ToAction: true})
	must(t, err)
	if got.Position != (Position{"ship", Ready}) || got.Failed || got.Attempts != 0 || f.free(t) != 1 {
		t.Errorf("Restart after resume = %+v free %d", got, f.free(t))
	}
	if r := f.records(t, "card restarted"); len(r) != 1 || r[0]["to"] != "action" {
		t.Errorf("card restarted = %v", r)
	}
	if ev := f.events(t, id); !strings.HasPrefix(ev[len(ev)-1], "restart@") {
		t.Errorf("events = %v", ev)
	}
	if len(p.calls) != 2 || !p.calls[0].tx || !p.calls[1].tx {
		t.Errorf("Restart freeze reads = %+v", p.calls)
	}
}

const freezeVerbsBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: shape, type: card, require: { sections: [Scope] } }
    publish: { type: keep }
  - id: check
    wip: unlimited
    action: { type: command, run: make }
    publish: { type: keep }
`

func TestFrozenBoard_NonAgentVerbsContinue(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, freezeVerbsBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: "/runs"})
	p := attachFreeze(f)
	p.set(true)

	firstContent := "---\ntitle: Frozen\n---\n## Scope\n\nFirst.\n"
	secondContent := "---\ntitle: Frozen\n---\n## Scope\n\nSecond.\n"
	draft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(firstContent)})
	must(t, err)
	if _, err := f.svc.Edit(ctx, draft.ID, EditRequest{Content: secondContent}); err != nil {
		t.Errorf("Edit on frozen board = %v", err)
	}
	got, err := f.svc.Submit(ctx, draft.ID)
	must(t, err)
	if got.Position != (Position{"intake", Ready}) {
		t.Fatalf("Submit on frozen board = %+v", got.Position)
	}
	id := draft.ID

	must(t, f.svc.Start(ctx, id))
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); err != nil {
		t.Errorf("Answer on frozen board = %v", err)
	}
	if err := f.svc.Check(ctx, id); err != nil {
		t.Errorf("Check card gate on frozen board = %v", err)
	}
	must(t, f.svc.Finish(ctx, id))
	must(t, f.svc.Publish(ctx, id))
	must(t, f.svc.Pull(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"check", Ready}) {
		t.Fatalf("Pull on frozen board = %+v", c.Position)
	}
	must(t, f.svc.Start(ctx, id))
	if job := f.dispatch(t, id); job.Step != "action" || job.Run != "make" {
		t.Errorf("command Dispatch on frozen board = %+v", job)
	}

	if _, err := f.svc.Get(ctx, id); err != nil {
		t.Errorf("Get on frozen board = %v", err)
	}
	if _, err := f.svc.Positions(ctx, projectID, "build"); err != nil {
		t.Errorf("Positions on frozen board = %v", err)
	}
	if _, err := f.svc.Flow(ctx, projectID, "build"); err != nil {
		t.Errorf("Flow on frozen board = %v", err)
	}
	if _, err := f.svc.Runs(ctx, id); err != nil {
		t.Errorf("Runs on frozen board = %v", err)
	}

	strandedCard := f.submitted(t)
	f.useBoard(t, "id: build\nversion: 1\nentry: check\ncolumns:\n  - id: check\n    wip: unlimited\n    action: { type: command, run: make }\n    publish: { type: keep }\n")
	if err := f.svc.Strand(ctx, strandedCard); err != nil {
		t.Errorf("Strand on frozen board = %v", err)
	}
	f.useBoard(t, freezeVerbsBoard)
	if _, err := f.svc.Move(ctx, strandedCard, "check"); err != nil {
		t.Errorf("Move on frozen board = %v", err)
	}
	if c := f.position(t, strandedCard); c.Position != (Position{"check", Ready}) {
		t.Errorf("Move on frozen board = %+v", c.Position)
	}

	trash, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	must(t, err)
	if err := f.svc.Delete(ctx, trash.ID); err != nil {
		t.Errorf("Delete on frozen board = %v", err)
	}
	if len(p.calls) != 0 {
		t.Errorf("non-agent verbs read freeze state: %+v", p.calls)
	}
}
