package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// landReworkBoard has a build agent and a land column that reworks to build.
func landReworkBoard(column string) string {
	return `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/build.md }
  - id: ` + column + `
    wip: 1
    publish: { type: land, timeout: 2m }
    rework: { column: build, limit: 3 }
`
}

// landingRework is a card in column's done with a conflict rework target of build.
func landingRework(t *testing.T, column string) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, landReworkBoard(column))
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: 2, Dir: "/ws", RunLogs: t.TempDir()})
	id := f.at(t, column)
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
	if c.LastRun == nil || c.LastRun.Outcome != execute.Stuck {
		t.Errorf("a failed land is stuck, never unavailable: %+v", c.LastRun)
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

func TestLand_ReworksFailureToBuild(t *testing.T) {
	ctx := context.Background()
	f, id := landingRework(t, "land")
	job := f.dispatch(t, id)
	const summary = "rebase of card-1 onto origin/main conflicts in: docs/codebase-map.md"
	must(t, os.MkdirAll(filepath.Dir(job.Log), 0o755))
	must(t, os.WriteFile(job.Log, []byte("harness: "+summary+"\n"), 0o644))
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: summary})

	c := f.position(t, id)
	if c.Position != (Position{"build", Ready}) || c.Failed || c.Step != 0 || c.Attempts != 0 || c.Slot != nil {
		t.Errorf("reworked land = %+v", c)
	}
	if c.Facts["rework_from"] != "land" || c.Facts["rework_count"] != float64(1) {
		t.Errorf("facts = %v", c.Facts)
	}
	if f.free(t) != 2 {
		t.Errorf("workspace not released: free %d", f.free(t))
	}
	ev := f.events(t, id)
	if len(ev) < 2 || !strings.HasPrefix(ev[len(ev)-2], "transition@") ||
		!strings.Contains(ev[len(ev)-2], `"from":"land","from_sub_column":"done"`) ||
		!strings.Contains(ev[len(ev)-2], `"sub_column":"ready","to":"build"`) ||
		!strings.HasPrefix(ev[len(ev)-1], "rework@") ||
		!strings.Contains(ev[len(ev)-1], `"column":"land","count":1,"to":"build"`) {
		t.Errorf("events = %v", ev)
	}
	for _, e := range ev {
		if strings.HasPrefix(e, "failed@") {
			t.Errorf("reworked land must not record a failed event: %v", ev)
		}
	}
	if r := f.records(t, "card reworked"); len(r) != 1 || r[0]["level"] != "INFO" || r[0]["card"] != id ||
		r[0]["column"] != "land" || r[0]["to"] != "build" || r[0]["count"] != float64(1) {
		t.Errorf("card reworked = %v", r)
	}
	if r := f.records(t, "card moved"); len(r) == 0 || r[len(r)-1]["from"] != "land/done" || r[len(r)-1]["to"] != "build/ready" {
		t.Errorf("card moved = %v", r)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["card"] != id || r[0]["workspace"] != "ws1" {
		t.Errorf("workspace released = %v", r)
	}
	if r := f.records(t, "card failed"); len(r) != 0 {
		t.Errorf("a reworked land must not fail: %v", r)
	}
	if strings.Contains(f.logs.String(), summary) || strings.Contains(f.logs.String(), "docs/codebase-map.md") {
		t.Error("land conflict summary and paths must not be logged")
	}

	must(t, f.svc.Start(ctx, id))
	next := f.dispatch(t, id)
	if next.Kind != execute.KindAgent {
		t.Errorf("build dispatch = %+v", next)
	}
	contains(t, "land rework evidence", next.Appendix,
		"## Sent back from land",
		summary,
		"rebase of card-1 onto origin/main conflicts in: docs/codebase-map.md",
	)
}

func TestLand_ReworkLimitFailsInPlace(t *testing.T) {
	f, id := landingRework(t, "ship")
	f.exec(t, `UPDATE cards SET facts = '{"branch":"card-1","rework_count":3}' WHERE id = ?`, id)
	job := f.dispatch(t, id)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1,
		Summary: "rebase of card-1 onto origin/main conflicts in: docs/codebase-map.md"})

	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || !c.Failed || c.Attempts != 1 || c.Step != 0 {
		t.Errorf("spent land rework = %+v", c)
	}
	if c.Facts["rework_count"] != float64(3) || c.Facts["rework_from"] != nil {
		t.Errorf("facts = %v", c.Facts)
	}
	if f.free(t) != 1 {
		t.Errorf("a failed land must keep its workspace: free %d", f.free(t))
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ? AND kind = 'rework'`, id); n != 0 {
		t.Errorf("rework events = %d, want 0", n)
	}
	if r := f.records(t, "card reworked"); len(r) != 0 {
		t.Errorf("card reworked = %v, want none", r)
	}
	if r := f.records(t, "card failed"); len(r) != 1 || r[0]["column"] != "ship" || r[0]["attempts"] != float64(1) {
		t.Errorf("card failed = %v", r)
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

func TestComplete_LandedClosesWhenBoardInvalid(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	f.defs.d.Board.Errors = []string{"broken"}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Summary: "landed card-1 at abc",
		Facts: map[string]any{"sha": "abc"}})

	c := f.position(t, id)
	if c.Position != (Position{Column: Closed}) || c.Failed || c.Running != "" || c.Step != 0 {
		t.Errorf("landed on an invalid board = %+v", c)
	}
	if c.Facts["sha"] != "abc" || c.Facts["branch"] != "card-1" || c.LastRun.Outcome != execute.OK || woken != 1 {
		t.Errorf("facts %v last run %+v woken %d", c.Facts, c.LastRun, woken)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ? AND column_id = 'closed' AND sub_column IS NULL`, id); n != 1 {
		t.Error("a closed card must store a NULL sub_column")
	}
	if f.free(t) != 1 {
		t.Error("a closed card releases its workspace")
	}
	ev := f.events(t, id)
	if len(ev) < 2 || !strings.HasSuffix(ev[len(ev)-2], `{"from":"ship","from_sub_column":"done","sub_column":null,"to":"closed"}`) {
		t.Errorf("events = %v", ev)
	}
	if r := f.records(t, "card failed"); len(r) != 0 {
		t.Errorf("a landed card must not fail: %v", r)
	}
	r := f.records(t, "land closed with invalid board")
	if len(r) != 1 || r[0]["level"] != "WARN" || r[0]["project"] != "acme/tools" || r[0]["board"] != "build" ||
		r[0]["card"] != id || r[0]["run_id"] != job.RunID || r[0]["reason"] != "board_invalid" ||
		!strings.Contains(r[0]["err"].(string), "has errors") {
		t.Errorf("land closed with invalid board = %v", r)
	}
	if strings.Contains(f.logs.String(), "Scope") {
		t.Error("card content must not be logged")
	}
}

func TestComplete_LandedClosesWhenColumnGone(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.defs.d.Board.Errors = nil
	f.useBoard(t, buildBoard)
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.OK, ExitCode: 0, Facts: map[string]any{"sha": "abc"}})

	if c := f.position(t, id); c.Position != (Position{Column: Closed}) || c.Failed {
		t.Errorf("landed with the column gone = %+v", c)
	}
	r := f.records(t, "land closed with invalid board")
	if len(r) != 1 || !strings.Contains(r[0]["err"].(string), "card") || r[0]["reason"] != "board_invalid" {
		t.Errorf("land closed with invalid board = %v", r)
	}
}

func TestComplete_FailedLandOnInvalidBoardStillAbandons(t *testing.T) {
	f, id := landing(t)
	job := f.dispatch(t, id)
	f.defs.d.Board.Errors = []string{"broken"}
	f.complete(t, execute.Result{RunID: job.RunID, Outcome: execute.Stuck, ExitCode: -1, Summary: "refused"})

	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || !c.Failed || f.free(t) != 0 {
		t.Errorf("failed land on an invalid board = %+v free %d", c, f.free(t))
	}
	if r := f.records(t, "card failed"); len(r) != 1 {
		t.Errorf("card failed = %v", r)
	}
	if r := f.records(t, "land closed with invalid board"); len(r) != 0 {
		t.Errorf("land closed with invalid board = %v", r)
	}
}

// stubLandConfig answers CheckLandConfig with err and records the arguments.
type stubLandConfig struct {
	err   error
	dirs  []string
	cards []string
}

func (c *stubLandConfig) CheckLandConfig(_ context.Context, dir, branch string) error {
	c.dirs = append(c.dirs, dir)
	c.cards = append(c.cards, branch)
	return c.err
}

func TestLandConfigWaitParksOnlyLandPublish(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	checker := &stubLandConfig{err: fmt.Errorf("%w: boards/build.board.yaml: unknown field views; rebuild and restart the server with the new code from branch card-1", execute.ErrLandConfig)}
	f.svc.SetLandConfig(checker)
	eventsBefore := len(f.events(t, id))

	wait, err := f.svc.LandConfigWait(ctx, id)
	if err != nil || !wait {
		t.Fatalf("LandConfigWait = %v, %v; want true, nil", wait, err)
	}
	if len(checker.dirs) != 1 || checker.dirs[0] != "/ws/acme/tools/ws1" || len(checker.cards) != 1 || checker.cards[0] != "card-1" {
		t.Errorf("check = dirs %v cards %v, want /ws/acme/tools/ws1 card-1", checker.dirs, checker.cards)
	}
	c := f.position(t, id)
	if c.Position != (Position{"ship", Done}) || c.Failed || c.Attempts != 0 || c.Running != "" || c.LastRun != nil {
		t.Errorf("parked card = %+v failed %v attempts %d running %q last run %+v", c.Position, c.Failed, c.Attempts, c.Running, c.LastRun)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM runs WHERE card_id = ?`, id); n != 0 {
		t.Errorf("parked card wrote %d runs", n)
	}
	if got := len(f.events(t, id)); got != eventsBefore {
		t.Errorf("parked card events = %d, want unchanged %d", got, eventsBefore)
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 || recs[0]["level"] != "INFO" || recs[0]["card"] != id || recs[0]["column"] != "ship" ||
		recs[0]["step"] != "publish" || recs[0]["reason"] != "config_unloadable" ||
		!strings.Contains(recs[0]["err"].(string), "boards/build.board.yaml: unknown field views") {
		t.Errorf("card waiting = %v", recs)
	}
	if !strings.Contains(recs[0]["err"].(string), "rebuild and restart") {
		t.Errorf("wait log err is missing recovery: %v", recs)
	}

	// Non-candidate steps, failed land cards and a missing checker never call the checker.
	t.Run("ready", func(t *testing.T) {
		f := newFixture(t)
		f.useBoard(t, landBoard)
		checker := &stubLandConfig{err: fmt.Errorf("%w: bad config", execute.ErrLandConfig)}
		f.svc.SetLandConfig(checker)
		id := f.submitted(t)
		f.svc.landWait[id] = true
		if wait, err := f.svc.LandConfigWait(ctx, id); err != nil || wait {
			t.Fatalf("LandConfigWait = %v, %v; want false, nil", wait, err)
		}
		if len(checker.dirs) != 0 || len(f.svc.landWait) != 0 {
			t.Errorf("checker dirs %v landWait %v; want no call and cleared", checker.dirs, f.svc.landWait)
		}
	})
	for _, tc := range []struct {
		name string
		set  func(*fixture, string)
	}{
		{"doing", func(f *fixture, id string) {
			f.exec(t, `UPDATE cards SET sub_column = 'doing', step = 0 WHERE id = ?`, id)
		}},
		{"failed", func(f *fixture, id string) {
			f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, id)
		}},
		{"nil checker", func(f *fixture, id string) {
			f.svc.SetLandConfig(nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, id := landing(t)
			checker := &stubLandConfig{err: fmt.Errorf("%w: bad config", execute.ErrLandConfig)}
			f.svc.SetLandConfig(checker)
			f.svc.landWait[id] = true
			tc.set(f, id)
			got, err := f.svc.LandConfigWait(ctx, id)
			if err != nil || got {
				t.Fatalf("LandConfigWait = %v, %v; want false, nil", got, err)
			}
			if len(checker.dirs) != 0 {
				t.Errorf("checker called for a non-candidate: %v", checker.dirs)
			}
			if len(f.svc.landWait) != 0 {
				t.Errorf("landWait = %v, want cleared", f.svc.landWait)
			}
		})
	}
}

func TestLandConfigWaitLogsOnceAndClearsOnSuccess(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	checker := &stubLandConfig{err: fmt.Errorf("%w: templates/story.yaml: bad schema", execute.ErrLandConfig)}
	f.svc.SetLandConfig(checker)

	for range 2 {
		wait, err := f.svc.LandConfigWait(ctx, id)
		if err != nil || !wait {
			t.Fatalf("LandConfigWait = %v, %v; want true, nil", wait, err)
		}
	}
	if recs := f.records(t, "card waiting"); len(recs) != 1 {
		t.Errorf("card waiting = %v, want logged once", recs)
	}
	if !f.svc.landWait[id] {
		t.Errorf("landWait = %v, want %s parked", f.svc.landWait, id)
	}

	checker.err = nil
	wait, err := f.svc.LandConfigWait(ctx, id)
	if err != nil || wait {
		t.Fatalf("LandConfigWait after success = %v, %v; want false, nil", wait, err)
	}
	if f.svc.landWait[id] {
		t.Errorf("landWait = %v, want success to clear %s", f.svc.landWait, id)
	}
	if len(checker.dirs) != 3 {
		t.Errorf("checker calls = %d, want 3", len(checker.dirs))
	}

	// A non-candidate call clears an existing parked entry without calling the checker.
	checker.err = fmt.Errorf("%w: templates/story.yaml: bad schema", execute.ErrLandConfig)
	if wait, err := f.svc.LandConfigWait(ctx, id); err != nil || !wait {
		t.Fatalf("re-park = %v, %v", wait, err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'intake', sub_column = 'ready', step = 0 WHERE id = ?`, id)
	if wait, err := f.svc.LandConfigWait(ctx, id); err != nil || wait {
		t.Fatalf("non-candidate = %v, %v; want false, nil", wait, err)
	}
	if len(f.svc.landWait) != 0 {
		t.Errorf("landWait = %v, want cleared", f.svc.landWait)
	}
	if len(checker.dirs) != 4 {
		t.Errorf("checker calls = %d, want 4", len(checker.dirs))
	}
}

func TestLandConfigWaitIgnoresNonConfigErrorsAndMissingWorkspace(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	f.exec(t, `DELETE FROM workspaces WHERE card_id = ?`, id)
	checker := &stubLandConfig{err: errors.New("fetch origin: network down")}
	f.svc.SetLandConfig(checker)
	wait, err := f.svc.LandConfigWait(ctx, id)
	if err != nil || wait {
		t.Fatalf("LandConfigWait without workspace = %v, %v; want false, nil", wait, err)
	}
	if len(checker.dirs) != 0 {
		t.Errorf("checker called without a workspace: %v", checker.dirs)
	}
	if recs := f.records(t, "card waiting"); len(recs) != 0 {
		t.Errorf("missing workspace logged waiting: %v", recs)
	}

	f.exec(t, `INSERT INTO workspaces (project_id, name, dir, card_id) VALUES (?, 'ws1', '/ws/acme/tools/ws1', ?)`, projectID, id)
	wait, err = f.svc.LandConfigWait(ctx, id)
	if err != nil || wait {
		t.Fatalf("LandConfigWait with network error = %v, %v; want false, nil", wait, err)
	}
	if len(checker.dirs) != 1 || len(f.svc.landWait) != 0 {
		t.Errorf("network error dirs %v landWait %v; want one call and not parked", checker.dirs, f.svc.landWait)
	}
	if recs := f.records(t, "card waiting"); len(recs) != 0 {
		t.Errorf("network error logged waiting: %v", recs)
	}
	if job := f.dispatch(t, id); job.Kind != execute.KindLand {
		t.Errorf("normal land dispatch = %+v", job)
	}
}

func TestLandConfigWaitPropagatesErrors(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	checker := &stubLandConfig{err: fmt.Errorf("%w: bad config", execute.ErrLandConfig)}
	f.svc.SetLandConfig(checker)
	if _, err := f.svc.LandConfigWait(ctx, "no-such-card"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card error = %v, want ErrCardNotFound", err)
	}
	if len(checker.dirs) != 0 {
		t.Errorf("checker called for unknown card: %v", checker.dirs)
	}

	old := landWorkspaceDir
	t.Cleanup(func() { landWorkspaceDir = old })
	landWorkspaceDir = func(context.Context, *sql.DB, string) (string, bool, error) {
		return "", false, errors.New("workspace lookup failed")
	}
	if wait, err := f.svc.LandConfigWait(ctx, id); wait || err == nil || !strings.Contains(err.Error(), "workspace lookup failed") {
		t.Errorf("workspace lookup error = %v, %v; want false with lookup error", wait, err)
	}
	if len(checker.dirs) != 0 {
		t.Errorf("checker called after workspace lookup error: %v", checker.dirs)
	}
}
