package coordinator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

func parse(t *testing.T, yaml string) board.Board {
	t.Helper()
	b, errs := board.ParseBoard("build", []byte(yaml))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	return b
}

// twoHuman is intake (human action and gate) then review (human action, wip 1), then closed.
const twoHuman = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: sign, type: human }
  - id: review
    wip: 1
    action: { type: human }
`

// withCheck adds a command column with a human gate and a command publish after review.
const withCheck = twoHuman + `  - id: check
    wip: unlimited
    action: { type: command, run: make }
    gates:
      - { id: sign, type: human }
    publish: { type: command, run: ship }
`

// withCardGate is a human column with a card gate after its human gate.
const withCardGate = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: shape, type: card, require: { sections: [Scope] } }
`

// withDepsGate adds a deps column whose single gate requires closed dependencies.
const withDepsGate = `id: build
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

// withChildrenGate adds a delivering column whose single gate waits on closed children.
const withChildrenGate = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: delivering
    wip: unlimited
    gates:
      - { id: children-closed, type: card, require: { children_closed: true } }
`

// withStartWait adds a plan column whose ready cards wait for depends_on plans to publish.
const withStartWait = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: plan
    wip: unlimited
    wait: { published: [depends_on] }
    action: { type: agent, prompt: prompts/plan.md }
    publish: { type: keep }
`

func fc(id, priority, column, sub string, rank, step int) cards.FlowCard {
	return cards.FlowCard{ID: id, Priority: priority, Position: cards.Position{Column: column, SubColumn: sub}, Rank: rank, Step: step}
}

func TestNextMove(t *testing.T) {
	b := parse(t, twoHuman)
	agent := parse(t, twoHuman+"  - id: build\n    wip: 1\n    action: { type: human }\n    gates:\n      - { id: judge, type: llm }\n")
	cases := []struct {
		name  string
		b     board.Board
		flow  []cards.FlowCard
		want  Move
		found bool
	}{
		{"empty", b, nil, Move{}, false},
		{"start a ready card", b, []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}, Move{Start, "a"}, true},
		{"doing with steps left waits", b, []cards.FlowCard{fc("a", "normal", "intake", "doing", 0, 1)}, Move{}, false},
		{"finish before anything else", b, []cards.FlowCard{
			fc("r", "high", "intake", "ready", 0, 0), fc("p", "high", "intake", "published", 0, 0),
			fc("d", "normal", "intake", "done", 0, 0), fc("a", "normal", "intake", "doing", 0, 2),
		}, Move{Finish, "a"}, true},
		{"publish before pull", b, []cards.FlowCard{fc("p", "high", "intake", "published", 0, 0), fc("d", "normal", "intake", "done", 0, 0)}, Move{Publish, "d"}, true},
		{"pull before start", b, []cards.FlowCard{fc("r", "high", "intake", "ready", 0, 0), fc("p", "normal", "intake", "published", 0, 0)}, Move{Pull, "p"}, true},
		{"last column pulls into closed", b, []cards.FlowCard{fc("p", "normal", "review", "published", 0, 0)}, Move{Pull, "p"}, true},
		{"a full next column holds published work", b, []cards.FlowCard{
			fc("p", "high", "intake", "published", 0, 0), fc("x", "normal", "review", "doing", 0, 0),
		}, Move{}, false},
		{"high priority first", b, []cards.FlowCard{fc("n", "normal", "intake", "ready", 0, 0), fc("h", "high", "intake", "ready", 5, 0)}, Move{Start, "h"}, true},
		{"high priority never bypasses WIP", b, []cards.FlowCard{
			fc("h", "high", "intake", "published", 0, 0), fc("n", "normal", "review", "published", 0, 0), fc("x", "normal", "review", "doing", 1, 0),
		}, Move{Pull, "n"}, true},
		{"further right first", b, []cards.FlowCard{fc("l", "normal", "intake", "ready", 0, 0), fc("r", "normal", "review", "ready", 0, 0)}, Move{Start, "r"}, true},
		{"nearer the top first", b, []cards.FlowCard{fc("b", "normal", "intake", "ready", 1, 0), fc("t", "normal", "intake", "ready", 0, 0)}, Move{Start, "t"}, true},
		{"pull into a column that cannot run yet", agent, []cards.FlowCard{fc("p", "normal", "review", "published", 0, 0)}, Move{Pull, "p"}, true},
		{"never start or finish where it cannot run", agent, []cards.FlowCard{
			fc("r", "normal", "build", "ready", 0, 0), fc("d", "normal", "build", "doing", 0, 0), fc("e", "normal", "build", "done", 1, 0),
		}, Move{}, false},
		{"a card in an unknown column is stranded", b, []cards.FlowCard{fc("s", "normal", "gone", "ready", 0, 0)}, Move{Strand, "s"}, true},
	}
	running := fc("r", "high", "gone", "doing", 0, 0)
	running.Running = true
	cases = append(cases, struct {
		name  string
		b     board.Board
		flow  []cards.FlowCard
		want  Move
		found bool
	}{"a running card in an unknown column is left alone", b, []cards.FlowCard{running}, Move{}, false})
	for _, tc := range cases {
		got, found := NextMove(tc.b, tc.flow, 1, 1)
		if got != tc.want || found != tc.found {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, found, tc.want, tc.found)
		}
	}
}

func TestNextMove_StrandBeforeEverything(t *testing.T) {
	b := parse(t, twoHuman)
	flow := []cards.FlowCard{
		fc("f", "high", "intake", "doing", 0, 2),
		fc("s", "normal", "gone", "ready", 0, 0),
	}
	if got, found := NextMove(b, flow, 1, 1); got != (Move{Strand, "s"}) || !found {
		t.Errorf("got %+v %v, want strand s first", got, found)
	}
}

func TestNextMove_CardGates(t *testing.T) {
	b := parse(t, withCardGate)
	running := fc("r", "high", "intake", "doing", 0, 1)
	running.Running = true
	cases := []struct {
		name string
		flow []cards.FlowCard
		want Move
	}{
		{"check a card at a card gate", []cards.FlowCard{fc("a", "normal", "intake", "doing", 0, 1)}, Move{Check, "a"}},
		{"finish before check", []cards.FlowCard{fc("a", "high", "intake", "doing", 0, 1), fc("b", "normal", "intake", "doing", 1, 2)}, Move{Finish, "b"}},
		{"check before start", []cards.FlowCard{fc("r", "high", "intake", "ready", 0, 0), fc("a", "normal", "intake", "doing", 0, 1)}, Move{Check, "a"}},
		{"the human action waits", []cards.FlowCard{fc("a", "normal", "intake", "doing", 0, 0), running}, Move{}},
	}
	for _, tc := range cases {
		got, found := NextMove(b, tc.flow, 0, 0)
		if got != tc.want || found != (tc.want != Move{}) {
			t.Errorf("%s: got %+v %v, want %+v", tc.name, got, found, tc.want)
		}
	}
}

func TestPass_ChecksCardGates(t *testing.T) {
	f := boardFixture(t, withCardGate, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "doing", 0, 1)}
	f.loop.pass(context.Background())
	if want := []string{"check a", "finish a", "publish a", "pull a"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls = %v, want %v", f.cards.calls, want)
	}
}

func TestNextMove_Commands(t *testing.T) {
	b := parse(t, withCheck)
	failed, running := fc("f", "high", "review", "doing", 0, 0), fc("r", "high", "check", "doing", 0, 0)
	failed.Failed, running.Running = true, true
	bound := func(c cards.FlowCard) cards.FlowCard { c.Bound = true; return c }
	cases := []struct {
		name string
		flow []cards.FlowCard
		free int
		want Move
	}{
		{"dispatch a command step", []cards.FlowCard{bound(fc("a", "normal", "check", "doing", 0, 0))}, 0, Move{Dispatch, "a"}},
		{"an unbound card dispatches while a workspace is free", []cards.FlowCard{fc("a", "normal", "check", "doing", 0, 0)}, 1, Move{Dispatch, "a"}},
		{"an unbound card waits for a workspace", []cards.FlowCard{fc("a", "normal", "check", "doing", 0, 0)}, 0, Move{}},
		{"a human step in a command column waits", []cards.FlowCard{bound(fc("a", "normal", "check", "doing", 0, 1))}, 0, Move{}},
		{"finish before dispatch", []cards.FlowCard{bound(fc("a", "high", "check", "doing", 0, 0)), fc("b", "normal", "check", "doing", 1, 2)}, 0, Move{Finish, "b"}},
		{"dispatch before publish", []cards.FlowCard{fc("d", "high", "intake", "done", 0, 0), bound(fc("a", "normal", "check", "doing", 0, 0))}, 0, Move{Dispatch, "a"}},
		{"a command publish dispatches", []cards.FlowCard{bound(fc("d", "normal", "check", "done", 0, 0))}, 0, Move{Dispatch, "d"}},
		{"an unbound command publish waits for a workspace", []cards.FlowCard{fc("d", "normal", "check", "done", 0, 0)}, 0, Move{}},
		{"start needs a free workspace", []cards.FlowCard{fc("a", "normal", "check", "ready", 0, 0)}, 0, Move{}},
		{"start with a free workspace", []cards.FlowCard{fc("a", "normal", "check", "ready", 0, 0)}, 1, Move{Start, "a"}},
		{"a human column needs no workspace", []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}, 0, Move{Start, "a"}},
		{"failed and running cards are skipped", []cards.FlowCard{running, failed}, 1, Move{}},
		{"a failed card still holds WIP", []cards.FlowCard{failed, fc("p", "normal", "intake", "published", 0, 0)}, 1, Move{}},
	}
	for _, tc := range cases {
		got, found := NextMove(b, tc.flow, tc.free, 0)
		if got != tc.want || found != (tc.want != Move{}) {
			t.Errorf("%s: got %+v %v, want %+v", tc.name, got, found, tc.want)
		}
	}
}

func TestNextMove_Land(t *testing.T) {
	b := parse(t, twoHuman+"  - id: land\n    wip: 1\n    publish: { type: land }\n")
	bound := fc("d", "normal", "land", "done", 0, 0)
	bound.Bound = true
	failed := bound
	failed.Failed = true
	for _, tc := range []struct {
		name string
		c    cards.FlowCard
		want Move
	}{
		{"a land publish dispatches", bound, Move{Dispatch, "d"}},
		{"an unbound land waits for a workspace", fc("d", "normal", "land", "done", 0, 0), Move{}},
		{"a failed land waits for a restart", failed, Move{}},
	} {
		got, found := NextMove(b, []cards.FlowCard{tc.c}, 0, 0)
		if got != tc.want || found != (tc.want != Move{}) {
			t.Errorf("%s: got %+v %v, want %+v", tc.name, got, found, tc.want)
		}
	}
}

// withAgent is an agent column after intake.
const withAgent = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/implement.md }
    gates:
      - { id: sign, type: human }
`

func TestNextMove_Agents(t *testing.T) {
	b := parse(t, withAgent)
	held := func(c cards.FlowCard) cards.FlowCard { c.Bound, c.Slotted = true, true; return c }
	cases := []struct {
		name        string
		flow        []cards.FlowCard
		free, slots int
		want        Move
	}{
		{"start needs a free slot", []cards.FlowCard{fc("a", "normal", "build", "ready", 0, 0)}, 1, 0, Move{}},
		{"start needs a free workspace", []cards.FlowCard{fc("a", "normal", "build", "ready", 0, 0)}, 0, 1, Move{}},
		{"start with a slot and a workspace", []cards.FlowCard{fc("a", "normal", "build", "ready", 0, 0)}, 1, 1, Move{Start, "a"}},
		{"a card holding both dispatches", []cards.FlowCard{held(fc("a", "normal", "build", "doing", 0, 0))}, 0, 0, Move{Dispatch, "a"}},
		{"a card without a slot dispatches while one is free", []cards.FlowCard{fc("a", "normal", "build", "doing", 0, 0)}, 1, 1, Move{Dispatch, "a"}},
		{"a card without a slot waits for one", []cards.FlowCard{fc("a", "normal", "build", "doing", 0, 0)}, 1, 0, Move{}},
		{"a human gate in an agent column waits", []cards.FlowCard{held(fc("a", "normal", "build", "doing", 0, 1))}, 1, 1, Move{}},
	}
	for _, tc := range cases {
		got, found := NextMove(b, tc.flow, tc.free, tc.slots)
		if got != tc.want || found != (tc.want != Move{}) {
			t.Errorf("%s: got %+v %v, want %+v", tc.name, got, found, tc.want)
		}
	}
}

// fakeCards keeps cards in memory and applies verbs without checking rules; fail makes a verb
// return an error once.
type fakeCards struct {
	mu      sync.Mutex
	b       board.Board
	flow    map[string][]cards.FlowCard
	calls   []string
	fail    map[string]error
	flowErr error
	free    int
	freeErr error
	// slots is the free agent slots, slotsErr what FreeSlots fails with.
	slots    int
	slotsErr error
	// frozen maps projectID/boardID to the board's freeze flag; frozenErr fails every lookup.
	frozen      map[string]bool
	frozenErr   error
	frozenCalls []string
	// exhausted are the cards whose Dispatch fails them past their escalation ladder.
	exhausted map[string]bool
	// completeCtx is the context the last Complete was given.
	completeCtx context.Context
}

func (f *fakeCards) Flow(_ context.Context, projectID, boardID string) ([]cards.FlowCard, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.flowErr != nil {
		return nil, f.flowErr
	}
	if list, ok := f.flow[projectID+"/"+boardID]; ok {
		return append([]cards.FlowCard(nil), list...), nil
	}
	return append([]cards.FlowCard(nil), f.flow[projectID]...), nil
}

func (f *fakeCards) Frozen(_ context.Context, projectID, boardID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := projectID + "/" + boardID
	f.frozenCalls = append(f.frozenCalls, key)
	if f.frozenErr != nil {
		return false, f.frozenErr
	}
	return f.frozen[key], nil
}

func (f *fakeCards) verb(verb, id string, move func(*cards.FlowCard)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, verb+" "+id)
	if err := f.fail[verb]; err != nil {
		delete(f.fail, verb)
		return err
	}
	for p, list := range f.flow {
		for i := range list {
			if list[i].ID == id {
				move(&list[i])
				if list[i].Position.Column == cards.Closed || list[i].Position.Column == cards.Stranded {
					f.flow[p] = append(list[:i], list[i+1:]...)
				}
				return nil
			}
		}
	}
	return fmt.Errorf("no card %s", id)
}

func (f *fakeCards) Start(_ context.Context, id string) error {
	return f.verb(Start, id, func(c *cards.FlowCard) { c.Position.SubColumn, c.Step, c.Bound = cards.Doing, 0, true })
}

func (f *fakeCards) Strand(_ context.Context, id string) error {
	return f.verb(Strand, id, func(c *cards.FlowCard) {
		c.Position = cards.Position{Column: cards.Stranded}
		c.Step, c.Attempts, c.Failed, c.Bound, c.Slotted = 0, 0, false, false, false
	})
}

func (f *fakeCards) Finish(_ context.Context, id string) error {
	return f.verb(Finish, id, func(c *cards.FlowCard) { c.Position.SubColumn = cards.Done })
}

func (f *fakeCards) Check(_ context.Context, id string) error {
	return f.verb(Check, id, func(c *cards.FlowCard) { c.Step++ })
}

func (f *fakeCards) Publish(_ context.Context, id string) error {
	return f.verb(Publish, id, func(c *cards.FlowCard) { c.Position.SubColumn = cards.Published })
}

func (f *fakeCards) Pull(_ context.Context, id string) error {
	return f.verb(Pull, id, func(c *cards.FlowCard) {
		c.Position = cards.Position{Column: f.b.Next(c.Position.Column), SubColumn: cards.Ready}
		c.Step = 0
	})
}

func (f *fakeCards) Dispatch(_ context.Context, id string) (execute.Job, error) {
	if f.exhausted[id] {
		_ = f.verb(Dispatch, id, func(c *cards.FlowCard) { c.Failed = true })
		return execute.Job{}, fmt.Errorf("%w: card %s", cards.ErrLadderExhausted, id)
	}
	err := f.verb(Dispatch, id, func(c *cards.FlowCard) { c.Running = true })
	job := execute.Job{RunID: "run-" + id, Card: id}
	if err == nil {
		job = f.dispatchJob(id)
	}
	return job, err
}

// dispatchJob describes the kind and model of the step the card was just dispatched at.
func (f *fakeCards) dispatchJob(id string) execute.Job {
	job := execute.Job{RunID: "run-" + id, Card: id}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, list := range f.flow {
		for _, c := range list {
			if c.ID != id {
				continue
			}
			col, _, ok := f.b.Column(c.Position.Column)
			if !ok {
				return job
			}
			if c.Position.SubColumn == cards.Doing {
				steps := col.Steps()
				if c.Step < len(steps) && steps[c.Step].Kind == board.Agent {
					job.Kind, job.Model = execute.KindAgent, "litellm/fake"
				}
				return job
			}
			if c.Position.SubColumn == cards.Done {
				if step, runs := col.PublishStep(); runs {
					if step.Kind == board.Land {
						job.Kind = execute.KindLand
					} else {
						job.Kind = execute.KindCommand
					}
				}
			}
			return job
		}
	}
	return job
}

// Complete passes the step the run was for, or publishes a done card.
func (f *fakeCards) Complete(ctx context.Context, res execute.Result) error {
	f.mu.Lock()
	f.completeCtx = ctx
	f.mu.Unlock()
	return f.verb("complete", strings.TrimPrefix(res.RunID, "run-"), func(c *cards.FlowCard) {
		c.Running = false
		if res.Outcome == execute.Unavailable {
			return
		}
		if c.Position.SubColumn == cards.Done {
			c.Position.SubColumn = cards.Published
		} else {
			c.Step++
		}
	})
}

func (f *fakeCards) FreeWorkspaces(context.Context, string) (int, error) { return f.free, f.freeErr }

func (f *fakeCards) FreeSlots(context.Context) (int, error) { return f.slots, f.slotsErr }

// fakeExec holds each run until the test reports it.
type fakeExec struct {
	mu   sync.Mutex
	runs []func(execute.Result)
	jobs []execute.Job
}

func (x *fakeExec) Run(_ context.Context, job execute.Job, done func(execute.Result)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.jobs = append(x.jobs, job)
	x.runs = append(x.runs, done)
}

// finish reports the oldest run still held, ok, stuck or unavailable.
func (x *fakeExec) finish(outcome string) {
	x.finishResult(execute.Result{Outcome: outcome})
}

// finishResult reports a custom result for the oldest run still held.
func (x *fakeExec) finishResult(res execute.Result) {
	x.mu.Lock()
	done, job := x.runs[0], x.jobs[0]
	x.runs, x.jobs = x.runs[1:], x.jobs[1:]
	x.mu.Unlock()
	res.RunID = job.RunID
	done(res)
}

// answer stands in for harness answer: it advances the card's step.
func (f *fakeCards) answer(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, list := range f.flow {
		for i := range list {
			if list[i].ID == id {
				list[i].Step++
			}
		}
	}
}

type stubBoards struct {
	pbs []project.ProjectBoards
	err error
}

func (s stubBoards) Boards(context.Context) ([]project.ProjectBoards, error) { return s.pbs, s.err }

// fakeMirror records pulls and returns configured boards or an error.
type fakeMirror struct {
	calls  []string
	boards []board.Loaded
	err    error
	onPull func()
}

func (m *fakeMirror) Pull(_ context.Context, projectID string) ([]board.Loaded, error) {
	m.calls = append(m.calls, projectID)
	if m.onPull != nil {
		m.onPull()
	}
	return m.boards, m.err
}

type fixture struct {
	loop  *Loop
	exec  *fakeExec
	cards *fakeCards
	logs  *bytes.Buffer
	nowMu sync.Mutex
	now   time.Time
}

func newFixture(t *testing.T, projects ...string) *fixture {
	t.Helper()
	return boardFixture(t, twoHuman, projects...)
}

func boardFixture(t *testing.T, yaml string, projects ...string) *fixture {
	t.Helper()
	b := parse(t, yaml)
	fake := &fakeCards{b: b, flow: map[string][]cards.FlowCard{}, fail: map[string]error{}}
	var pbs []project.ProjectBoards
	for _, p := range projects {
		pbs = append(pbs, project.ProjectBoards{
			Project: project.Project{ID: p, Name: "acme/" + p},
			Boards: []board.Loaded{
				{Ref: board.BoardRef{ID: "broken"}, Errors: []string{"bad"}},
				{Ref: board.BoardRef{ID: "build"}, Board: b},
			},
		})
	}
	f := &fixture{cards: fake, exec: &fakeExec{}, logs: &bytes.Buffer{}, now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
	f.loop = New(fake, stubBoards{pbs: pbs}, f.exec, slog.New(slog.NewJSONHandler(f.logs, nil)))
	f.loop.now = f.clock
	return f
}

// clock is the loop's clock seam, reading the fixture's protected now.
func (f *fixture) clock() time.Time {
	f.nowMu.Lock()
	defer f.nowMu.Unlock()
	return f.now
}

// advance moves the fixture's clock forward by d.
func (f *fixture) advance(d time.Duration) {
	f.nowMu.Lock()
	f.now = f.now.Add(d)
	f.nowMu.Unlock()
}

// current returns the fixture's clock.
func (f *fixture) current() time.Time {
	f.nowMu.Lock()
	defer f.nowMu.Unlock()
	return f.now
}

func (f *fixture) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(f.logs.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func TestPass_AnswersThroughToClosed(t *testing.T) {
	f := newFixture(t, "p1")
	ctx := context.Background()
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}

	if wait := f.loop.pass(ctx); wait != Base {
		t.Errorf("wait after a move = %v", wait)
	}
	if !reflect.DeepEqual(f.cards.calls, []string{"start a"}) {
		t.Fatalf("calls = %v", f.cards.calls)
	}
	for range 2 {
		f.cards.answer("a")
	}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	f.cards.answer("a")
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	want := []string{"start a", "finish a", "publish a", "pull a", "start a", "finish a", "publish a", "pull a"}
	if !reflect.DeepEqual(f.cards.calls, want) || len(f.cards.flow["p1"]) != 0 {
		t.Errorf("calls = %v, flow = %v", f.cards.calls, f.cards.flow["p1"])
	}
}

func TestLoop_Strands(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("s", "normal", "gone", "ready", 0, 0)}
	f.loop.pass(ctx)
	if want := []string{"strand s"}; !reflect.DeepEqual(f.cards.calls, want) || len(f.cards.flow["p1"]) != 0 {
		t.Errorf("calls = %v, flow = %v", f.cards.calls, f.cards.flow["p1"])
	}

	f.cards.flow["p1"] = []cards.FlowCard{fc("r", "normal", "gone", "ready", 0, 0)}
	f.cards.fail[Strand] = fmt.Errorf("%w: card r moved", cards.ErrWrongPosition)
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if want := []string{"strand s", "strand r"}; !reflect.DeepEqual(f.cards.calls, want) || len(f.cards.flow["p1"]) != 1 {
		t.Errorf("a refusal ends the turn: calls = %v, flow = %v", f.cards.calls, f.cards.flow["p1"])
	}
}

func TestPass_CommandColumn(t *testing.T) {
	f := boardFixture(t, withCheck, "p1")
	ctx := context.Background()
	f.cards.free = 1
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "check", "ready", 0, 0)}

	f.loop.pass(ctx)
	if !reflect.DeepEqual(f.cards.calls, []string{"start a", "dispatch a"}) || len(f.exec.jobs) != 1 || f.exec.jobs[0].RunID != "run-a" {
		t.Fatalf("calls = %v, jobs = %v", f.cards.calls, f.exec.jobs)
	}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if len(f.cards.calls) != 2 {
		t.Errorf("a running card is left alone: %v", f.cards.calls)
	}
	f.exec.finish(execute.OK)
	f.cards.answer("a")
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	f.exec.finish(execute.OK)
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	want := []string{"start a", "dispatch a", "complete a", "finish a", "dispatch a", "complete a", "pull a"}
	if !reflect.DeepEqual(f.cards.calls, want) || len(f.cards.flow["p1"]) != 0 {
		t.Errorf("calls = %v, flow = %v", f.cards.calls, f.cards.flow["p1"])
	}

	f.cards.flow["p1"] = []cards.FlowCard{fc("b", "normal", "check", "doing", 0, 0)}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	f.cards.fail["complete"] = errors.New("store closed")
	f.exec.finish(execute.Stuck)
	if r := f.records(t, "run result refused"); len(r) != 1 || r[0]["run_id"] != "run-b" || r[0]["card"] != "b" || r[0]["level"] != "WARN" {
		t.Errorf("run result refused = %v", r)
	}
}

func TestPass_ResultRecordedAfterStop(t *testing.T) {
	f := boardFixture(t, withCheck, "p1")
	ctx, cancel := context.WithCancel(context.Background())
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "check", "doing", 0, 0)}
	f.cards.free = 1
	f.loop.pass(ctx)
	cancel()
	f.exec.finish(execute.OK)
	if f.cards.completeCtx == nil || f.cards.completeCtx.Err() != nil || f.cards.flow["p1"][0].Step != 1 {
		t.Errorf("a run that finished as the loop stopped was not recorded: %+v", f.cards.flow["p1"])
	}
}

func TestPass_BackoffAndWake(t *testing.T) {
	f := newFixture(t, "p1", "p2")
	ctx := context.Background()
	f.cards.flow["p2"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}

	if wait := f.loop.pass(ctx); wait != Base {
		t.Fatalf("first pass wait = %v", wait)
	}
	var waits []time.Duration
	for range 9 {
		f.advance(time.Hour)
		waits = append(waits, f.loop.pass(ctx))
	}
	want := []time.Duration{4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, 64 * time.Second, 128 * time.Second, 256 * time.Second, Max, Max}
	if !reflect.DeepEqual(waits, want) {
		t.Errorf("idle waits = %v, want %v", waits, want)
	}

	f.advance(time.Second)
	calls := len(f.cards.calls)
	f.cards.answer("a")
	f.cards.answer("a")
	if wait := f.loop.pass(ctx); wait != Max-time.Second || len(f.cards.calls) != calls {
		t.Errorf("a project that is not due is skipped: wait %v, calls %v", wait, f.cards.calls[calls:])
	}
	f.loop.Wake("p2")
	if wait := f.loop.pass(ctx); wait != Base || len(f.cards.calls) == calls {
		t.Errorf("a woken project is visited at once: wait %v", wait)
	}
	calls = len(f.cards.calls)
	f.cards.answer("a")
	f.cards.answer("a")
	f.loop.pass(ctx)
	if len(f.cards.calls) != calls {
		t.Fatalf("no project is due again yet: calls %v", f.cards.calls[calls:])
	}
	f.loop.WakeAll()
	if f.loop.pass(ctx); len(f.cards.calls) == calls {
		t.Errorf("every project is visited at once after WakeAll")
	}
}

func TestPass_PullsBeforeDispatchingProject(t *testing.T) {
	f := newFixture(t, "p1")
	m := &fakeMirror{boards: []board.Loaded{
		{Ref: board.BoardRef{ID: "build"}, Board: parse(t, twoHuman)},
	}}
	m.onPull = func() {
		if len(f.cards.calls) != 0 {
			t.Errorf("pull happened after moves: %v", f.cards.calls)
		}
	}
	f.loop.SetMirror(m)
	f.cards.flow["p1"] = []cards.FlowCard{
		fc("a", "normal", "intake", "ready", 0, 0),
		fc("b", "normal", "intake", "ready", 1, 0),
	}
	f.loop.pass(context.Background())
	if !reflect.DeepEqual(m.calls, []string{"p1"}) {
		t.Errorf("pull calls = %v, want one for p1", m.calls)
	}
	if want := []string{"start a", "start b"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls = %v, want %v", f.cards.calls, want)
	}
}

func TestPass_IdleProjectDoesNotPull(t *testing.T) {
	f := newFixture(t, "p1")
	m := &fakeMirror{err: errors.New("must not be called")}
	f.loop.SetMirror(m)
	ctx := context.Background()
	wait := f.loop.pass(ctx)
	if wait != 2*Base {
		t.Errorf("first idle wait = %v, want %v", wait, 2*Base)
	}
	f.advance(wait)
	if wait2 := f.loop.pass(ctx); wait2 != 4*Base {
		t.Errorf("second idle wait = %v, want %v", wait2, 4*Base)
	}
	if len(m.calls) != 0 || len(f.cards.calls) != 0 {
		t.Errorf("idle pass pulled %v or called %v", m.calls, f.cards.calls)
	}
}

func TestPass_PullFailureUsesCachedBoards(t *testing.T) {
	f := newFixture(t, "p1")
	m := &fakeMirror{err: errors.New("offline")}
	f.loop.SetMirror(m)
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	f.loop.pass(context.Background())
	if !reflect.DeepEqual(f.cards.calls, []string{"start a"}) {
		t.Errorf("calls = %v, want cached-board start", f.cards.calls)
	}
	if len(m.calls) != 1 {
		t.Errorf("pull calls = %v, want one", m.calls)
	}
	recs := f.records(t, "mirror pull failed")
	if len(recs) != 1 || recs[0]["level"] != "WARN" || recs[0]["project"] != "acme/p1" || recs[0]["err"] != "offline" {
		t.Errorf("mirror pull failed = %v", recs)
	}
}

func TestPass_PulledBoardReplacesCachedBoard(t *testing.T) {
	f := newFixture(t, "p1")
	nowBoard := parse(t, `id: build
version: 1
entry: review
columns:
  - id: review
    wip: unlimited
    action: { type: human }
`)
	m := &fakeMirror{boards: []board.Loaded{
		{Ref: board.BoardRef{ID: "build"}, Board: nowBoard},
	}}
	f.loop.SetMirror(m)
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	f.loop.pass(context.Background())
	if len(m.calls) != 1 {
		t.Errorf("pull calls = %v, want one", m.calls)
	}
	if want := []string{"strand a"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls = %v, want %v (a start would mean the stale board was used)", f.cards.calls, want)
	}
}

func TestPass_NoMirrorConfigured(t *testing.T) {
	f := newFixture(t, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	if wait := f.loop.pass(context.Background()); wait != Base {
		t.Errorf("wait after a move = %v, want %v", wait, Base)
	}
	if !reflect.DeepEqual(f.cards.calls, []string{"start a"}) {
		t.Errorf("calls = %v, want start a", f.cards.calls)
	}
}

func TestPass_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "p1")
	f.loop.boards = stubBoards{err: errors.New("store closed")}
	if wait := f.loop.pass(ctx); wait != Max {
		t.Errorf("wait = %v", wait)
	}
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["err"] != "store closed" || recs[0]["level"] != "WARN" {
		t.Errorf("records = %v", recs)
	}

	f = newFixture(t, "p1")
	f.cards.flowErr = errors.New("locked")
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["project"] != "acme/p1" || recs[0]["err"] != "locked" {
		t.Errorf("flow failure records = %v", recs)
	}

	f = newFixture(t, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	f.cards.fail[Start] = errors.New("disk full")
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["err"] != "disk full" {
		t.Errorf("verb failure records = %v", recs)
	}

	f = boardFixture(t, withCheck, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "check", "doing", 0, 0)}
	f.cards.free = 1
	f.cards.fail[Dispatch] = errors.New("disk full")
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || len(f.exec.jobs) != 0 {
		t.Errorf("dispatch failure records = %v", recs)
	}

	f = newFixture(t, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	m := &fakeMirror{boards: []board.Loaded{{Ref: board.BoardRef{ID: "build"}, Board: parse(t, twoHuman)}}}
	m.onPull = func() { f.cards.flowErr = errors.New("locked after pull") }
	f.loop.SetMirror(m)
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["err"] != "locked after pull" {
		t.Errorf("post-pull flow failure records = %v", recs)
	}

	f = newFixture(t, "p1")
	f.cards.freeErr = errors.New("locked")
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["err"] != "locked" {
		t.Errorf("free workspaces failure records = %v", recs)
	}

	f = newFixture(t, "p1")
	f.cards.slotsErr = errors.New("busy")
	f.loop.pass(ctx)
	if recs := f.records(t, "coordinator pass failed"); len(recs) != 1 || recs[0]["err"] != "busy" {
		t.Errorf("free slots failure records = %v", recs)
	}

	for _, err := range []error{cards.ErrColumnFull, cards.ErrWrongPosition, cards.ErrNoWorkspace, cards.ErrNoSlot} {
		f = newFixture(t, "p1")
		f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
		f.cards.fail[Start] = fmt.Errorf("%w: raced", err)
		f.loop.pass(ctx)
		if len(f.records(t, "coordinator pass failed")) != 0 || len(f.cards.calls) != 1 {
			t.Errorf("%v ends the board's turn quietly: %v", err, f.cards.calls)
		}
		f.loop.Wake("p1")
		f.loop.pass(ctx)
		if f.cards.flow["p1"][0].Position.SubColumn != cards.Doing {
			t.Errorf("%v: the next pass retries", err)
		}
	}
}

func TestPass_LadderExhaustedIsAMove(t *testing.T) {
	f := boardFixture(t, withAgent, "p1")
	held := func(c cards.FlowCard) cards.FlowCard { c.Bound, c.Slotted = true, true; return c }
	f.cards.flow["p1"] = []cards.FlowCard{held(fc("a", "high", "build", "doing", 0, 0)), held(fc("b", "normal", "build", "doing", 1, 0))}
	f.cards.exhausted = map[string]bool{"a": true}
	f.loop.pass(context.Background())
	if want := []string{"dispatch a", "dispatch b"}; !reflect.DeepEqual(f.cards.calls, want) || len(f.exec.jobs) != 1 {
		t.Errorf("calls = %v jobs %d", f.cards.calls, len(f.exec.jobs))
	}
	if len(f.records(t, "coordinator pass failed")) != 0 {
		t.Error("an exhausted ladder is not a pass failure")
	}
}

func agentCard(id string) cards.FlowCard {
	c := fc(id, "normal", "build", "doing", 0, 0)
	c.Bound, c.Slotted = true, true
	return c
}

func TestPass_ModelBackoff(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withAgent, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{agentCard("a")}

	if wait := f.loop.pass(ctx); wait != Base || len(f.exec.jobs) != 1 {
		t.Fatalf("first dispatch: wait %v jobs %v", wait, f.exec.jobs)
	}
	if job := f.exec.jobs[0]; job.Kind != execute.KindAgent || job.Model != "litellm/fake" {
		t.Errorf("job = %+v", job)
	}
	f.exec.finishResult(execute.Result{Outcome: execute.Unavailable, Summary: "gateway down"})
	if c := f.cards.flow["p1"][0]; c.Running || c.Step != 0 {
		t.Errorf("unavailable card = %+v; want it in place and not running", c)
	}
	p := f.loop.pace["p1"]
	if p.model != 2*ModelBase || !p.modelDue.Equal(f.current().Add(ModelBase)) {
		t.Errorf("after first unavailable: model %v due %v", p.model, p.modelDue)
	}
	recs := f.records(t, "model unavailable")
	if len(recs) != 1 {
		t.Fatalf("model unavailable records = %v", recs)
	}
	r := recs[0]
	if r["level"] != "WARN" || r["project"] != "acme/p1" || r["card"] != "a" || r["run_id"] != "run-a" ||
		r["model"] != "litellm/fake" || r["err"] != "gateway down" || r["retry_in"] != "30s" {
		t.Errorf("model unavailable record = %v", r)
	}

	// Every wait is the remaining model backoff, doubled to Max; the project keeps an agent
	// result's retry deadline through Wake/WakeAll and eventually resets on an ok run.
	wants := []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second, Max, Max, Max}
	for i, want := range wants {
		jobs := len(f.exec.jobs)
		if i == 0 {
			f.loop.WakeAll()
		} else {
			f.loop.Wake("p1")
		}
		if wait := f.loop.pass(ctx); wait != want || len(f.exec.jobs) != jobs {
			t.Fatalf("before retry %d: wait %v jobs %d, want %v and %d", i, wait, len(f.exec.jobs), want, jobs)
		}
		f.advance(want)
		if wait := f.loop.pass(ctx); wait != Base || len(f.exec.jobs) != jobs+1 {
			t.Fatalf("at retry %d: wait %v jobs %d, want %v and %d", i, wait, len(f.exec.jobs), Base, jobs+1)
		}
		if i < len(wants)-1 {
			f.exec.finishResult(execute.Result{Outcome: execute.Unavailable, Summary: "still down"})
			next := wants[i+1]
			p := f.loop.pace["p1"]
			if !p.modelDue.Equal(f.current().Add(next)) || p.model != min(2*next, Max) {
				t.Errorf("after unavailable %d: model %v due %v, want %v and %v", i, p.model, p.modelDue, min(2*next, Max), f.current().Add(next))
			}
			recs := f.records(t, "model unavailable")
			if len(recs) != i+2 || recs[len(recs)-1]["retry_in"] != next.String() {
				t.Errorf("model unavailable %d = %v", i, recs)
			}
		}
	}
	f.exec.finishResult(execute.Result{Outcome: execute.OK})
	if p := f.loop.pace["p1"]; p.model != ModelBase || !p.modelDue.IsZero() {
		t.Errorf("after ok run: model %v due %v", p.model, p.modelDue)
	}
	if recs := f.records(t, "model unavailable"); len(recs) != 7 {
		t.Errorf("an ok run logged model unavailable: %v", recs)
	}
}

func TestPass_ModelBackoffIsPerProject(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withAgent, "p1", "p2")
	f.cards.flow["p1"] = []cards.FlowCard{agentCard("a")}
	f.loop.pass(ctx)
	f.exec.finishResult(execute.Result{Outcome: execute.Unavailable, Summary: "gateway down"})

	f.cards.flow["p2"] = []cards.FlowCard{agentCard("b")}
	f.loop.Wake("p1")
	f.loop.Wake("p2")
	if wait := f.loop.pass(ctx); wait != Base || len(f.exec.jobs) != 1 || f.exec.jobs[0].Card != "b" {
		t.Fatalf("another project's work waits for p1's model: wait %v jobs %v", wait, f.exec.jobs)
	}
	if p := f.loop.pace["p1"]; !p.modelDue.Equal(f.current().Add(ModelBase)) {
		t.Errorf("p1 model due = %v", p.modelDue)
	}
	if p := f.loop.pace["p2"]; p.model != ModelBase || !p.modelDue.IsZero() {
		t.Errorf("p2 inherited p1's model backoff: %+v", p)
	}
}

func TestPass_ModelBackoffKeepsOtherMoves(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withAgent, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{agentCard("a")}
	f.loop.pass(ctx)
	f.exec.finishResult(execute.Result{Outcome: execute.Unavailable, Summary: "gateway down"})

	f.cards.flow["p1"] = append(f.cards.flow["p1"], fc("h", "normal", "intake", "ready", 1, 0))
	f.loop.Wake("p1")
	if wait := f.loop.pass(ctx); wait != Base || len(f.exec.jobs) != 0 {
		t.Fatalf("wait %v jobs %d, want %v and none", wait, len(f.exec.jobs), Base)
	}
	if got := f.cards.calls[len(f.cards.calls)-1]; got != "start h" {
		t.Errorf("last call = %q, want start h", got)
	}
	if p := f.loop.pace["p1"]; !p.modelDue.Equal(f.current().Add(ModelBase)) {
		t.Errorf("another move cleared the model backoff: due %v", p.modelDue)
	}
}

func TestModelBackoffs_ReportsActiveAndSkipsExpired(t *testing.T) {
	f := newFixture(t, "p1")
	now := f.current()
	f.loop.pace["p1"] = &pace{modelDue: now.Add(time.Minute)}
	f.loop.pace["p2"] = &pace{modelDue: now.Add(-time.Second)}
	f.loop.pace["p3"] = &pace{}
	f.loop.pace["p4"] = nil
	got := f.loop.ModelBackoffs()
	if len(got) != 1 || !got["p1"].Equal(now.Add(time.Minute)) {
		t.Errorf("backoffs = %v", got)
	}
	f.loop.pace["p1"].modelDue = now
	if got := f.loop.ModelBackoffs(); len(got) != 0 {
		t.Errorf("deadline at now must be omitted: %v", got)
	}
}

func TestModelBackoffs_EmptyWhenNoPace(t *testing.T) {
	f := newFixture(t)
	if got := f.loop.ModelBackoffs(); len(got) != 0 {
		t.Errorf("backoffs = %v", got)
	}
}

func TestNoteModelResult_NewProject(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "p1")
	f.loop.noteModelResult(ctx, "p9", "acme/p9", "c9",
		execute.Job{RunID: "run-c9", Kind: execute.KindAgent, Model: "m"}, execute.Result{Outcome: execute.OK})
	if p := f.loop.pace["p9"]; p == nil || p.model != ModelBase || !p.modelDue.IsZero() {
		t.Errorf("new project pace = %+v", p)
	}
	f.loop.noteModelResult(ctx, "p10", "acme/p10", "c10",
		execute.Job{Kind: execute.KindCommand}, execute.Result{Outcome: execute.Unavailable})
	if p := f.loop.pace["p10"]; p != nil {
		t.Errorf("a command result set model backoff: %+v", p)
	}
}

func TestRun_WakesAndStops(t *testing.T) {
	f := newFixture(t, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	timer := make(chan time.Time)
	var waits []time.Duration
	var mu sync.Mutex
	f.loop.after = func(d time.Duration) <-chan time.Time {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
		return timer
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		f.loop.Run(ctx)
		close(done)
	}()

	waitFor(t, func() bool { f.cards.mu.Lock(); defer f.cards.mu.Unlock(); return len(f.cards.calls) == 1 })
	f.cards.answer("a")
	f.cards.answer("a")
	f.loop.Wake("p1")
	waitFor(t, func() bool { f.cards.mu.Lock(); defer f.cards.mu.Unlock(); return len(f.cards.calls) >= 5 })
	f.advance(time.Hour)
	timer <- f.current()
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(waits) >= 3 })
	cancel()
	<-done

	if len(f.records(t, "coordinator started")) != 1 || len(f.records(t, "coordinator stopped")) != 1 {
		t.Errorf("logs = %s", f.logs.String())
	}
	f.loop.Wake("p1")
	f.loop.Wake("p1")
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNextMove_WaitsForDependencyPlanBeforeStart(t *testing.T) {
	b := parse(t, withStartWait)
	held := func(c cards.FlowCard) cards.FlowCard {
		c.WaitOpen, c.WaitReason = 1, "waiting on dep"
		return c
	}
	cases := []struct {
		name      string
		flow      []cards.FlowCard
		ws, slots int
		want      Move
		found     bool
	}{
		{"held ready card is skipped", []cards.FlowCard{held(fc("a", "high", "plan", "ready", 0, 0))}, 1, 1, Move{}, false},
		{"another ready card starts instead", []cards.FlowCard{
			held(fc("a", "high", "plan", "ready", 0, 0)), fc("b", "normal", "plan", "ready", 1, 0),
		}, 1, 1, Move{Start, "b"}, true},
		{"satisfied ready card starts", []cards.FlowCard{fc("a", "normal", "plan", "ready", 0, 0)}, 1, 1, Move{Start, "a"}, true},
		{"wait field only holds ready cards", []cards.FlowCard{held(fc("a", "normal", "plan", "doing", 0, 0))}, 1, 1, Move{Dispatch, "a"}, true},
		{"held card is not started without a slot", []cards.FlowCard{held(fc("a", "high", "plan", "ready", 0, 0))}, 1, 0, Move{}, false},
	}
	for _, tc := range cases {
		got, found := NextMove(b, tc.flow, tc.ws, tc.slots)
		if got != tc.want || found != tc.found {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, found, tc.want, tc.found)
		}
	}
}

func TestNextMove_WaitsOnlyAtADependencyGate(t *testing.T) {
	b := parse(t, withDepsGate)
	shape := parse(t, withCardGate)
	open := func(c cards.FlowCard) cards.FlowCard {
		c.DepsOpen, c.DepsReason = 1, "waiting on d"
		return c
	}
	cases := []struct {
		name  string
		b     board.Board
		flow  []cards.FlowCard
		want  Move
		found bool
	}{
		{"at the dependency gate with an open dependency waits", b, []cards.FlowCard{open(fc("a", "normal", "deps", "doing", 0, 0))}, Move{}, false},
		{"at the dependency gate with dependencies closed checks", b, []cards.FlowCard{fc("a", "normal", "deps", "doing", 0, 0)}, Move{Check, "a"}, true},
		{"ready with an open dependency starts", b, []cards.FlowCard{open(fc("a", "normal", "deps", "ready", 0, 0))}, Move{Start, "a"}, true},
		{"human action with an open dependency leaves a ready card reachable", b, []cards.FlowCard{
			open(fc("a", "normal", "intake", "doing", 0, 0)), fc("r", "normal", "intake", "ready", 1, 0),
		}, Move{Start, "r"}, true},
		{"human action past its steps with an open dependency finishes", b, []cards.FlowCard{open(fc("a", "normal", "intake", "doing", 0, 1))}, Move{Finish, "a"}, true},
		{"shape gate with an open dependency checks", shape, []cards.FlowCard{open(fc("a", "normal", "intake", "doing", 0, 1))}, Move{Check, "a"}, true},
		{"done card with an open dependency publishes", b, []cards.FlowCard{open(fc("a", "normal", "intake", "done", 0, 0))}, Move{Publish, "a"}, true},
		{"published card with an open dependency pulls", b, []cards.FlowCard{open(fc("a", "normal", "intake", "published", 1, 0))}, Move{Pull, "a"}, true},
	}
	for _, tc := range cases {
		got, found := NextMove(tc.b, tc.flow, 0, 0)
		if got != tc.want || found != tc.found {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, found, tc.want, tc.found)
		}
	}
}

func TestNextMove_WaitsOnlyAtAChildrenGate(t *testing.T) {
	b := parse(t, withChildrenGate)
	shape := parse(t, withCardGate)
	open := func(c cards.FlowCard) cards.FlowCard {
		c.ChildrenOpen = 2
		return c
	}
	cases := []struct {
		name  string
		b     board.Board
		flow  []cards.FlowCard
		want  Move
		found bool
	}{
		{"at the children gate with open children waits", b, []cards.FlowCard{open(fc("a", "normal", "delivering", "doing", 0, 0))}, Move{}, false},
		{"at the children gate with no open children checks", b, []cards.FlowCard{fc("a", "normal", "delivering", "doing", 0, 0)}, Move{Check, "a"}, true},
		{"ready with open children starts", b, []cards.FlowCard{open(fc("a", "normal", "delivering", "ready", 0, 0))}, Move{Start, "a"}, true},
		{"human action with open children leaves a ready card reachable", b, []cards.FlowCard{
			open(fc("a", "normal", "intake", "doing", 0, 0)), fc("r", "normal", "intake", "ready", 1, 0),
		}, Move{Start, "r"}, true},
		{"shape gate with open children checks", shape, []cards.FlowCard{open(fc("a", "normal", "intake", "doing", 0, 1))}, Move{Check, "a"}, true},
		{"done card with open children publishes", b, []cards.FlowCard{open(fc("a", "normal", "intake", "done", 0, 0))}, Move{Publish, "a"}, true},
		{"published card with open children pulls", b, []cards.FlowCard{open(fc("a", "normal", "intake", "published", 1, 0))}, Move{Pull, "a"}, true},
	}
	for _, tc := range cases {
		got, found := NextMove(tc.b, tc.flow, 0, 0)
		if got != tc.want || found != tc.found {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, found, tc.want, tc.found)
		}
	}
}

func TestNextMove_WaitingCardHoldsWIP(t *testing.T) {
	cases := []struct {
		name, yaml, column, sub string
		held                    func(cards.FlowCard) cards.FlowCard
	}{
		{
			name: "dependency gate",
			yaml: `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: deps
    wip: 1
    gates:
      - { id: dependencies, type: card, require: { closed: [depends_on] } }
`,
			column: "deps",
			held:   func(c cards.FlowCard) cards.FlowCard { c.DepsOpen = 1; return c },
		},
		{
			name: "children gate",
			yaml: `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: delivering
    wip: 1
    gates:
      - { id: children-closed, type: card, require: { children_closed: true } }
`,
			column: "delivering",
			held:   func(c cards.FlowCard) cards.FlowCard { c.ChildrenOpen = 2; return c },
		},
		{
			name: "start wait",
			yaml: `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
  - id: deps
    wip: 1
    wait: { published: [depends_on] }
    action: { type: human }
`,
			column: "deps",
			sub:    "ready",
			held:   func(c cards.FlowCard) cards.FlowCard { c.WaitOpen, c.WaitReason = 1, "waiting on d"; return c },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := parse(t, tc.yaml)
			sub := tc.sub
			if sub == "" {
				sub = "doing"
			}
			held := tc.held(fc("x", "normal", tc.column, sub, 0, 0))
			published := fc("p", "normal", "intake", "published", 1, 0)
			if got, found := NextMove(b, []cards.FlowCard{held, published}, 0, 0); found {
				t.Errorf("waiting card did not hold WIP: %+v", got)
			}
		})
	}
}

func TestNextBoardMove_LogsWaitingOnce(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withDepsGate, "p1")
	b := board.Loaded{Ref: board.BoardRef{ID: "build"}, Board: parse(t, withDepsGate)}
	card := fc("a", "normal", "deps", "doing", 0, 0)
	card.DepsOpen, card.DepsReason = 1, "waiting on dep"
	f.cards.flow["p1"] = []cards.FlowCard{card}

	for range 2 {
		if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
			t.Fatalf("waiting card moved: %+v %v %v", m, ok, err)
		}
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 {
		t.Fatalf("card waiting records = %v", recs)
	}
	r := recs[0]
	if r["level"] != "INFO" || r["card"] != "a" || r["column"] != "deps" || r["step"] != "dependencies" ||
		r["waiting"] != float64(1) || r["reason"] != "waiting on dep" {
		t.Errorf("card waiting record = %v", r)
	}
	if _, ok := r["title"]; ok {
		t.Errorf("card waiting record carries a title: %v", r)
	}
	if _, ok := r["body"]; ok {
		t.Errorf("card waiting record carries a body: %v", r)
	}
	if strings.Contains(f.logs.String(), `"title"`) || strings.Contains(f.logs.String(), `"body"`) {
		t.Errorf("log carries card content: %s", f.logs.String())
	}

	flipped := card
	flipped.DepsOpen, flipped.DepsReason = 0, ""
	f.cards.flow["p1"] = []cards.FlowCard{flipped}
	if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || !ok || m != (Move{Check, "a"}) {
		t.Fatalf("closed dependency did not reach check: %+v %v %v", m, ok, err)
	}
	f.cards.flow["p1"] = []cards.FlowCard{card}
	if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
		t.Fatalf("waiting card moved again: %+v %v %v", m, ok, err)
	}
	if recs = f.records(t, "card waiting"); len(recs) != 2 {
		t.Errorf("re-entering waiting logged %d records: %v", len(recs), recs)
	}
}

func TestNextBoardMove_LogsChildrenWaitingOnce(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withChildrenGate, "p1")
	b := board.Loaded{Ref: board.BoardRef{ID: "build"}, Board: parse(t, withChildrenGate)}
	card := fc("a", "normal", "delivering", "doing", 0, 0)
	card.ChildrenOpen = 2
	f.cards.flow["p1"] = []cards.FlowCard{card}

	for range 2 {
		if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
			t.Fatalf("waiting card moved: %+v %v %v", m, ok, err)
		}
	}
	recs := f.records(t, "card waiting")
	if len(recs) != 1 {
		t.Fatalf("card waiting records = %v", recs)
	}
	r := recs[0]
	if r["level"] != "INFO" || r["card"] != "a" || r["column"] != "delivering" || r["step"] != "children-closed" ||
		r["waiting"] != float64(2) || r["reason"] != "children open" {
		t.Errorf("card waiting record = %v", r)
	}
	if _, ok := r["title"]; ok {
		t.Errorf("card waiting record carries a title: %v", r)
	}
	if _, ok := r["body"]; ok {
		t.Errorf("card waiting record carries a body: %v", r)
	}
	if strings.Contains(f.logs.String(), `"title"`) || strings.Contains(f.logs.String(), `"body"`) {
		t.Errorf("log carries card content: %s", f.logs.String())
	}

	closed := card
	closed.ChildrenOpen = 0
	f.cards.flow["p1"] = []cards.FlowCard{closed}
	if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || !ok || m != (Move{Check, "a"}) {
		t.Fatalf("closed children did not reach check: %+v %v %v", m, ok, err)
	}
	f.cards.flow["p1"] = []cards.FlowCard{card}
	if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
		t.Fatalf("waiting card moved again: %+v %v %v", m, ok, err)
	}
	if recs = f.records(t, "card waiting"); len(recs) != 2 {
		t.Errorf("re-entering waiting logged %d records: %v", len(recs), recs)
	}
}

func TestLoop_CardWaitingBeforeStart(t *testing.T) {
	ctx := context.Background()

	// The loop logs a start wait once per entry, clears it when the card starts, and logs
	// again when the card re-enters the wait.
	t.Run("logs once and clears", func(t *testing.T) {
		f := boardFixture(t, withStartWait, "p1")
		b := board.Loaded{Ref: board.BoardRef{ID: "build"}, Board: parse(t, withStartWait)}
		card := fc("a", "normal", "plan", "ready", 0, 0)
		card.WaitOpen, card.WaitReason = 1, "waiting on dep"
		f.cards.flow["p1"] = []cards.FlowCard{card}
		f.cards.free, f.cards.slots = 1, 1
		for range 2 {
			if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
				t.Fatalf("held card moved: %+v %v %v", m, ok, err)
			}
		}
		recs := f.records(t, "card waiting")
		if len(recs) != 1 {
			t.Fatalf("card waiting records = %v", recs)
		}
		r := recs[0]
		if r["level"] != "INFO" || r["card"] != "a" || r["column"] != "plan" || r["step"] != "start" ||
			r["waiting"] != float64(1) || r["reason"] != "waiting on dep" {
			t.Errorf("card waiting record = %v", r)
		}
		if strings.Contains(f.logs.String(), `"title"`) || strings.Contains(f.logs.String(), `"body"`) {
			t.Errorf("log carries card content: %s", f.logs.String())
		}
		satisfied := card
		satisfied.WaitOpen, satisfied.WaitReason = 0, ""
		f.cards.flow["p1"] = []cards.FlowCard{satisfied}
		if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || !ok || m != (Move{Start, "a"}) {
			t.Fatalf("satisfied card did not start: %+v %v %v", m, ok, err)
		}
		f.cards.flow["p1"] = []cards.FlowCard{card}
		if m, ok, err := f.loop.nextBoardMove(ctx, "p1", b); err != nil || ok {
			t.Fatalf("re-entered wait moved: %+v %v %v", m, ok, err)
		}
		if recs = f.records(t, "card waiting"); len(recs) != 2 {
			t.Errorf("re-entering waiting logged %d records: %v", len(recs), recs)
		}
	})

	// With the real card resource the held card takes no slot or workspace while another
	// ready card starts, then starts itself once its dependency publishes.
	t.Run("holds capacity until published", func(t *testing.T) {
		st, err := store.Open(ctx, filepath.Join(t.TempDir(), "harness.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		const projectID = "p1"
		if _, err := st.DB().Exec(`INSERT INTO projects (id, name, url, position, state, created_at)
			VALUES (?, 'acme/p1', 'https://github.com/acme/p1', 0, 'serving', 't')`, projectID); err != nil {
			t.Fatal(err)
		}
		b := parse(t, withStartWait)
		tp, errs := template.Parse("story", []byte("---\nid: story\nversion: 1\nfields:\n  - { name: depends_on, type: list }\nsections:\n  - { heading: Scope }\n---\n## Scope\n\n"))
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		defs := project.Definitions{
			Project:   project.Project{ID: projectID, Name: "acme/p1"},
			Board:     board.Loaded{Ref: board.BoardRef{ID: "build"}, Board: b},
			Templates: map[string]template.Loaded{"story": {Template: tp}},
		}
		var loopLog bytes.Buffer
		svc := cards.New(st, defsStub{d: defs}, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
		svc.SetAgents(2)
		svc.SetWorkspaces(cards.Workspaces{Agents: 2, Dir: t.TempDir(), RunLogs: t.TempDir()})

		dep, err := svc.New(ctx, cards.NewRequest{Board: "build", Template: "story", Submit: true, Content: "---\ntitle: Dependency\n---\n## Scope\n\nDependency.\n"})
		if err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("---\ntitle: Held\ndepends_on: [\"%s\"]\n---\n## Scope\n\nHeld.\n", dep.ID)
		held, err := svc.New(ctx, cards.NewRequest{Board: "build", Template: "story", Submit: true, Content: body})
		if err != nil {
			t.Fatal(err)
		}
		other, err := svc.New(ctx, cards.NewRequest{Board: "build", Template: "story", Submit: true, Content: "---\ntitle: Other\n---\n## Scope\n\nOther.\n"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().Exec(`UPDATE cards SET column_id = 'plan', sub_column = 'ready' WHERE id IN (?, ?)`, held.ID, other.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().Exec(`UPDATE cards SET column_id = 'draft', sub_column = NULL WHERE id = ?`, dep.ID); err != nil {
			t.Fatal(err)
		}
		pbs := []project.ProjectBoards{{
			Project: project.Project{ID: projectID, Name: "acme/p1"},
			Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "build"}, Board: b}},
		}}
		loop := New(svc, stubBoards{pbs: pbs}, &fakeExec{}, slog.New(slog.NewJSONHandler(&loopLog, nil)))
		svc.SetNotifier(loop.Wake)

		loop.pass(ctx)
		gotHeld, err := svc.Get(ctx, held.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotHeld.Position != (cards.Position{Column: "plan", SubColumn: cards.Ready}) || gotHeld.Slot != nil ||
			gotHeld.Attempts != 0 || gotHeld.Step != 0 || gotHeld.Failed || !gotHeld.WaitingToStart {
			t.Errorf("held card after pass = %+v", gotHeld)
		}
		gotOther, err := svc.Get(ctx, other.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotOther.Position != (cards.Position{Column: "plan", SubColumn: cards.Doing}) || gotOther.Slot == nil {
			t.Errorf("other ready card was not started: %+v", gotOther)
		}
		if free, err := svc.FreeSlots(ctx); err != nil || free != 1 {
			t.Errorf("held card consumed a slot: free=%d err=%v", free, err)
		}
		if n := countRows(t, st, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, held.ID); n != 0 {
			t.Errorf("held card bound %d workspaces", n)
		}
		recs := logRecords(t, &loopLog, "card waiting")
		if len(recs) != 1 {
			t.Fatalf("card waiting records = %v", recs)
		}
		r := recs[0]
		if r["level"] != "INFO" || r["card"] != held.ID || r["column"] != "plan" || r["step"] != "start" ||
			r["waiting"] != float64(1) || r["reason"] != "waiting on "+dep.ID+" to publish" {
			t.Errorf("card waiting record = %v", r)
		}
		if _, ok := r["title"]; ok {
			t.Errorf("card waiting record carries a title: %v", r)
		}

		loop.Wake(projectID)
		loop.pass(ctx)
		if recs = logRecords(t, &loopLog, "card waiting"); len(recs) != 1 {
			t.Errorf("still held card logged again: %v", recs)
		}
		if n := countRows(t, st, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, held.ID); n != 0 {
			t.Errorf("waited card bound %d workspaces", n)
		}

		if _, err := st.DB().Exec(`UPDATE cards SET column_id = 'plan', sub_column = 'published' WHERE id = ?`, dep.ID); err != nil {
			t.Fatal(err)
		}
		loop.Wake(projectID)
		loop.pass(ctx)
		gotHeld, err = svc.Get(ctx, held.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotHeld.Position != (cards.Position{Column: "plan", SubColumn: cards.Doing}) || gotHeld.Slot == nil || gotHeld.WaitingToStart {
			t.Errorf("satisfied held card did not start: %+v", gotHeld)
		}
		if n := countRows(t, st, `SELECT COUNT(*) FROM workspaces WHERE card_id = ?`, held.ID); n != 1 {
			t.Errorf("satisfied card bound %d workspaces", n)
		}
		if loop.waiting[projectID+"/build"][held.ID] {
			t.Errorf("waiting state not cleared: %v", loop.waiting)
		}
	})
}

// logRecords parses JSON log lines and returns those with the given message.
func logRecords(t *testing.T, buf *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

// countRows runs a scalar count query against the store.
func countRows(t *testing.T, st *store.Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestProject_WaitingEndsTheTurn(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withCardGate, "p1")
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "doing", 0, 1)}
	f.cards.fail[Check] = fmt.Errorf("%w: waits", cards.ErrWaiting)
	f.loop.pass(ctx)
	if len(f.records(t, "coordinator pass failed")) != 0 || !reflect.DeepEqual(f.cards.calls, []string{"check a"}) {
		t.Errorf("waiting ended the turn: logs %s calls %v", f.logs.String(), f.cards.calls)
	}
	if f.loop.pace["p1"].delay != 2*Base {
		t.Errorf("waiting is not a move: pace %v", f.loop.pace["p1"].delay)
	}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if len(f.cards.calls) < 2 || f.cards.calls[0] != "check a" {
		t.Errorf("the next pass retries: %v", f.cards.calls)
	}
}

// defsStub serves one fixed project definition to the card service.
type defsStub struct{ d project.Definitions }

func (s defsStub) Definitions(context.Context, string, string) (project.Definitions, error) {
	return s.d, nil
}

func (s defsStub) Lookup(context.Context, string, string) (project.Definitions, error) {
	return s.d, nil
}

// TestLoop_CardLeavesDepsWhenDependencyCloses runs the loop with the real card service on a
// board with a deps column: the dependent waits while its dependency is open, then the same
// board turn closes the dependency and moves the dependent on.
func TestLoop_CardLeavesDepsWhenDependencyCloses(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	const projectID = "p1"
	if _, err := st.DB().Exec(`INSERT INTO projects (id, name, url, position, state, created_at)
		VALUES (?, 'acme/p1', 'https://github.com/acme/p1', 0, 'serving', 't')`, projectID); err != nil {
		t.Fatal(err)
	}
	const boardYAML = `id: build
version: 1
entry: release
columns:
  - id: release
    wip: unlimited
    action: { type: human }
  - id: deps
    wip: unlimited
    gates:
      - { id: dependencies, type: card, require: { closed: [depends_on] } }
    publish: { type: keep }
  - id: branch
    wip: unlimited
    action: { type: human }
`
	b := parse(t, boardYAML)
	tp, errs := template.Parse("story", []byte("---\nid: story\nversion: 1\nfields:\n  - { name: depends_on, type: list }\nsections:\n  - { heading: Scope }\n---\n## Scope\n\n"))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	defs := project.Definitions{
		Project:   project.Project{ID: projectID, Name: "acme/p1"},
		Board:     board.Loaded{Ref: board.BoardRef{ID: "build"}, Board: b},
		Templates: map[string]template.Loaded{"story": {Template: tp}},
	}
	var logs bytes.Buffer
	svc := cards.New(st, defsStub{d: defs}, slog.New(slog.NewJSONHandler(&logs, nil)))
	svc.SetAgents(1)
	svc.SetWorkspaces(cards.Workspaces{Agents: 1, Dir: t.TempDir(), RunLogs: t.TempDir()})

	dep, err := svc.New(ctx, cards.NewRequest{Board: "build", Template: "story", Submit: true, Content: "---\ntitle: Dependency\n---\n## Scope\n\nDependency.\n"})
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("---\ntitle: Dependent\ndepends_on: [\"%s\"]\n---\n## Scope\n\nDependent.\n", dep.ID)
	waiting, err := svc.New(ctx, cards.NewRequest{Board: "build", Template: "story", Submit: true, Content: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE cards SET column_id = 'branch', sub_column = 'published' WHERE id = ?`, dep.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE cards SET column_id = 'deps', sub_column = 'doing', step = 0 WHERE id = ?`, waiting.ID); err != nil {
		t.Fatal(err)
	}

	pbs := []project.ProjectBoards{{
		Project: project.Project{ID: projectID, Name: "acme/p1"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "build"}, Board: b}},
	}}
	loop := New(svc, stubBoards{pbs: pbs}, &fakeExec{}, slog.New(slog.NewJSONHandler(&logs, nil)))
	svc.SetNotifier(loop.Wake)
	loop.pass(ctx)

	got, err := svc.Get(ctx, waiting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Position != (cards.Position{Column: "branch", SubColumn: cards.Doing}) || got.Failed || got.Attempts != 0 {
		t.Errorf("dependent after dependency closed = %+v failed %v attempts %d", got.Position, got.Failed, got.Attempts)
	}
	if got.LastRun == nil || got.LastRun.Column != "deps" || got.LastRun.Step != "dependencies" || got.LastRun.Outcome != execute.OK {
		t.Errorf("dependent gate run = %+v", got.LastRun)
	}
	if loop.pace[projectID] == nil || loop.pace[projectID].delay != Base {
		t.Errorf("pace = %+v", loop.pace[projectID])
	}
	if recs := strings.Count(logs.String(), `"msg":"coordinator pass failed"`); recs != 0 {
		t.Errorf("pass failed: %s", logs.String())
	}
}

func TestNextMove_FrozenBoardWithholdsAgentMoves(t *testing.T) {
	b := parse(t, withAgent)
	held := func(c cards.FlowCard) cards.FlowCard { c.Bound, c.Slotted = true, true; return c }
	ready := fc("r", "normal", "build", "ready", 0, 0)
	doing := held(fc("d", "normal", "build", "doing", 0, 0))
	for _, tc := range []struct {
		name string
		flow []cards.FlowCard
	}{
		{"ready agent column", []cards.FlowCard{ready}},
		{"doing agent step", []cards.FlowCard{doing}},
	} {
		got, found := nextMove(b, tc.flow, 1, 1, true, true)
		if found {
			t.Errorf("%s: frozen board selected %+v", tc.name, got)
		}
	}
	if got, found := nextMove(b, []cards.FlowCard{ready}, 1, 1, true, false); !found || got != (Move{Start, "r"}) {
		t.Errorf("active board ready move = %+v %v", got, found)
	}
	if got, found := nextMove(b, []cards.FlowCard{doing}, 1, 1, true, false); !found || got != (Move{Dispatch, "d"}) {
		t.Errorf("active board doing move = %+v %v", got, found)
	}
}

const withFreezePhases = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    publish: { type: keep }
  - id: cmd
    wip: unlimited
    action: { type: command, run: make }
    gates:
      - { id: shape, type: card, require: { sections: [Scope] } }
    publish: { type: command, run: ship }
`

func TestNextMove_FrozenBoardAllowsNonAgentMoves(t *testing.T) {
	b := parse(t, withFreezePhases)
	bound := func(c cards.FlowCard) cards.FlowCard { c.Bound = true; return c }
	cases := []struct {
		name string
		flow []cards.FlowCard
		want Move
	}{
		{"start human column", []cards.FlowCard{fc("h", "normal", "intake", "ready", 0, 0)}, Move{Start, "h"}},
		{"publish keep", []cards.FlowCard{fc("h", "normal", "intake", "done", 0, 0)}, Move{Publish, "h"}},
		{"pull", []cards.FlowCard{fc("h", "normal", "intake", "published", 0, 0)}, Move{Pull, "h"}},
		{"start command column", []cards.FlowCard{fc("c", "normal", "cmd", "ready", 0, 0)}, Move{Start, "c"}},
		{"dispatch command", []cards.FlowCard{bound(fc("c", "normal", "cmd", "doing", 0, 0))}, Move{Dispatch, "c"}},
		{"check card gate", []cards.FlowCard{bound(fc("c", "normal", "cmd", "doing", 0, 1))}, Move{Check, "c"}},
		{"finish", []cards.FlowCard{bound(fc("c", "normal", "cmd", "doing", 0, 2))}, Move{Finish, "c"}},
		{"dispatch command publish", []cards.FlowCard{bound(fc("c", "normal", "cmd", "done", 0, 0))}, Move{Dispatch, "c"}},
		{"strand", []cards.FlowCard{fc("s", "normal", "gone", "ready", 0, 0)}, Move{Strand, "s"}},
	}
	for _, tc := range cases {
		got, found := nextMove(b, tc.flow, 1, 0, true, true)
		if !found || got != tc.want {
			t.Errorf("%s: frozen board got %+v %v, want %+v", tc.name, got, found, tc.want)
		}
	}
}

func TestPass_FrozenBoardWithholdsAgentWork(t *testing.T) {
	ctx := context.Background()
	b := parse(t, withFreezePhases+`  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/implement.md }
`)
	f := boardFixture(t, withFreezePhases+`  - id: build
    wip: unlimited
    action: { type: agent, prompt: prompts/implement.md }
`, "p1")
	f.cards.b = b
	f.cards.free, f.cards.slots = 1, 1
	f.cards.frozen = map[string]bool{"p1/build": true}
	held := agentCard("a")
	f.cards.flow["p1"] = []cards.FlowCard{
		held,
		fc("r", "normal", "build", "ready", 0, 0),
		fc("c", "normal", "cmd", "ready", 0, 0),
		fc("h", "normal", "intake", "ready", 0, 0),
	}
	wait := f.loop.pass(ctx)
	t.Logf("DEBUG wait=%v logs=%s flow=%+v free=%d slots=%d frozen=%v direct=%+v", wait, f.logs.String(), f.cards.flow["p1"], f.cards.free, f.cards.slots, f.cards.frozen, func() Move {
		m, _ := nextMove(b, f.cards.flow["p1"], f.cards.free, f.cards.slots, true, true)
		return m
	}())
	want := []string{"start c", "dispatch c", "start h"}
	if !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls = %v, want %v", f.cards.calls, want)
	}
	if len(f.exec.jobs) != 1 || f.exec.jobs[0].Card != "c" {
		t.Errorf("jobs = %+v, want only command c", f.exec.jobs)
	}
	if len(f.records(t, "coordinator pass failed")) != 0 {
		t.Errorf("frozen agent work failed the pass: %v", f.records(t, "coordinator pass failed"))
	}
}

func TestPass_FreezeIsPerBoard(t *testing.T) {
	ctx := context.Background()
	b := parse(t, withAgent)
	fl := boardFixture(t, withAgent, "p1")
	fl.cards.b = b
	fl.cards.free, fl.cards.slots = 1, 1
	fl.cards.frozen = map[string]bool{"p1/frozen": true}
	fl.cards.flow["p1/frozen"] = []cards.FlowCard{fc("r", "normal", "build", "ready", 0, 0)}
	fl.cards.flow["p1/active"] = []cards.FlowCard{fc("a", "normal", "build", "ready", 0, 0)}
	fl.loop.boards = stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: "p1", Name: "acme/p1"},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "frozen"}, Board: b},
			{Ref: board.BoardRef{ID: "active"}, Board: b},
		},
	}}}
	fl.loop.pass(ctx)
	if want := []string{"start a", "dispatch a"}; !reflect.DeepEqual(fl.cards.calls, want) {
		t.Errorf("calls = %v, want %v", fl.cards.calls, want)
	}
	if len(fl.exec.jobs) != 1 || fl.exec.jobs[0].Card != "a" {
		t.Errorf("jobs = %v, want dispatch of a", fl.exec.jobs)
	}
	wantFrozen := []string{"p1/frozen", "p1/active", "p1/frozen", "p1/active", "p1/active", "p1/active"}
	if !reflect.DeepEqual(fl.cards.frozenCalls, wantFrozen) {
		t.Errorf("frozen calls = %v, want %v", fl.cards.frozenCalls, wantFrozen)
	}
}

func TestPass_ErrFrozenEndsBoardTurnQuietly(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		verb string
		flow []cards.FlowCard
	}{
		{"start", Start, []cards.FlowCard{fc("r", "normal", "build", "ready", 0, 0)}},
		{"dispatch", Dispatch, []cards.FlowCard{agentCard("a")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := boardFixture(t, withAgent, "p1")
			f.cards.free, f.cards.slots = 1, 1
			f.cards.flow["p1"] = tc.flow
			f.cards.fail[tc.verb] = fmt.Errorf("raced freeze: %w", cards.ErrFrozen)
			f.loop.pass(ctx)
			want := []string{strings.ToLower(tc.verb) + " " + tc.flow[0].ID}
			if !reflect.DeepEqual(f.cards.calls, want) {
				t.Errorf("calls = %v, want %v", f.cards.calls, want)
			}
			if len(f.records(t, "coordinator pass failed")) != 0 {
				t.Errorf("ErrFrozen logged a pass failure: %v", f.records(t, "coordinator pass failed"))
			}
			if len(f.exec.jobs) != 0 || f.cards.flow["p1"][0].Position.SubColumn != tc.flow[0].Position.SubColumn {
				t.Errorf("refused move changed card or ran job: %+v jobs %v", f.cards.flow["p1"][0], f.exec.jobs)
			}
		})
	}
}

func TestPass_ErrFrozenRetriesOnWake(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withAgent, "p1")
	f.cards.free, f.cards.slots = 1, 1
	f.cards.flow["p1"] = []cards.FlowCard{fc("r", "normal", "build", "ready", 0, 0)}
	f.cards.fail[Start] = fmt.Errorf("raced freeze: %w", cards.ErrFrozen)
	f.loop.pass(ctx)
	if want := []string{"start r"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Fatalf("calls = %v, want %v", f.cards.calls, want)
	}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if want := []string{"start r", "start r", "dispatch r"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("after wake calls = %v, want %v", f.cards.calls, want)
	}
	if len(f.exec.jobs) != 1 || f.exec.jobs[0].Card != "r" {
		t.Errorf("after wake jobs = %v, want dispatch of r", f.exec.jobs)
	}
	if len(f.records(t, "coordinator pass failed")) != 0 {
		t.Errorf("ErrFrozen logged a pass failure: %v", f.records(t, "coordinator pass failed"))
	}
}

func TestPass_FrozenLookupErrorFailsPass(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withAgent, "p1")
	f.cards.free, f.cards.slots = 1, 1
	f.cards.flow["p1"] = []cards.FlowCard{fc("r", "normal", "build", "ready", 0, 0)}
	f.cards.frozenErr = errors.New("freeze unavailable")
	f.loop.pass(ctx)
	if len(f.cards.calls) != 0 {
		t.Errorf("freeze lookup failure still moved cards: %v", f.cards.calls)
	}
	if want := []string{"p1/build"}; !reflect.DeepEqual(f.cards.frozenCalls, want) {
		t.Errorf("frozen calls = %v, want %v", f.cards.frozenCalls, want)
	}
	recs := f.records(t, "coordinator pass failed")
	if len(recs) != 1 || recs[0]["err"] != "freeze unavailable" || recs[0]["project"] != "acme/p1" || recs[0]["level"] != "WARN" {
		t.Errorf("coordinator pass failed = %v", recs)
	}
}

const withLand = twoHuman + `  - id: land
    wip: unlimited
    publish: { type: land }
`

// fakeLandWait answers LandConfigWait from waits or errs and records every call.
type fakeLandWait struct {
	mu    sync.Mutex
	waits map[string]bool
	errs  map[string]error
	calls []string
}

func (w *fakeLandWait) LandConfigWait(_ context.Context, cardID string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, cardID)
	if err := w.errs[cardID]; err != nil {
		return false, err
	}
	return w.waits[cardID], nil
}

func (w *fakeLandWait) callCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.calls)
}

func landFC(id string, rank int) cards.FlowCard {
	c := fc(id, "normal", "land", "done", rank, 0)
	c.Bound = true
	return c
}

func TestCoordinatorParksLandConfigWaitAndMovesOthers(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withLand, "p1")
	w := &fakeLandWait{waits: map[string]bool{"a": true}}
	f.loop.SetLandWait(w)
	f.cards.flow["p1"] = []cards.FlowCard{landFC("a", 0), landFC("b", 1)}

	f.loop.pass(ctx)
	if want := []string{"dispatch b"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls = %v, want %v", f.cards.calls, want)
	}
	if !reflect.DeepEqual(w.calls, []string{"a", "b"}) {
		t.Errorf("LandConfigWait calls = %v, want a then b", w.calls)
	}
	if len(f.exec.jobs) != 1 || f.exec.jobs[0].Card != "b" {
		t.Errorf("jobs = %v, want dispatch of b", f.exec.jobs)
	}
	if !f.loop.parked["a"] || f.loop.parked["b"] {
		t.Errorf("parked = %v, want only a", f.loop.parked)
	}
	if recs := f.records(t, "card waiting"); len(recs) != 0 {
		t.Errorf("coordinator logged waiting for a parked land: %v", recs)
	}

	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if want := []string{"dispatch b"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("second pass calls = %v, want %v", f.cards.calls, want)
	}
	if got := w.callCount(); got != 2 {
		t.Errorf("second pass LandConfigWait calls = %d, want unchanged 2", got)
	}
	if !f.loop.parked["a"] {
		t.Errorf("parked after second pass = %v, want a", f.loop.parked)
	}
}

func TestCoordinatorPrunesParkedLandWhenCardLeavesDone(t *testing.T) {
	ctx := context.Background()
	b := parse(t, withLand)
	if !landWaitCandidate(b, landFC("ok", 0)) {
		t.Error("done land card is not a land wait candidate")
	}
	for name, c := range map[string]cards.FlowCard{
		"not done":       fc("x", "normal", "land", "doing", 0, 0),
		"unknown column": fc("x", "normal", "gone", "done", 0, 0),
		"no publish":     fc("x", "normal", "intake", "done", 0, 0),
	} {
		if landWaitCandidate(b, c) {
			t.Errorf("%s card counted as a land wait candidate", name)
		}
	}

	f := boardFixture(t, withLand, "p1")
	w := &fakeLandWait{waits: map[string]bool{"a": true}}
	f.loop.SetLandWait(w)
	f.cards.flow["p1"] = []cards.FlowCard{landFC("a", 0)}
	f.loop.pass(ctx)
	if !f.loop.parked["a"] || len(f.cards.calls) != 0 || w.callCount() != 1 {
		t.Fatalf("first pass parked %v calls %v wait calls %d", f.loop.parked, f.cards.calls, w.callCount())
	}

	// Moving out of done on the land column prunes the park and lets the card move again.
	w.waits["a"] = false
	f.cards.flow["p1"] = []cards.FlowCard{fc("a", "normal", "intake", "ready", 0, 0)}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if f.loop.parked["a"] {
		t.Errorf("parked after leaving done = %v, want pruned", f.loop.parked)
	}
	if want := []string{"start a"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls after leaving done = %v, want %v", f.cards.calls, want)
	}
	if got := w.callCount(); got != 1 {
		t.Errorf("LandConfigWait calls after leaving done = %d, want 1", got)
	}

	// Back in done on the land column, the candidate is checked again and dispatched.
	f.cards.flow["p1"] = []cards.FlowCard{landFC("a", 0)}
	f.loop.Wake("p1")
	f.loop.pass(ctx)
	if got := w.callCount(); got != 2 {
		t.Errorf("LandConfigWait calls after returning to done = %d, want 2", got)
	}
	if want := []string{"start a", "dispatch a"}; !reflect.DeepEqual(f.cards.calls, want) {
		t.Errorf("calls after returning to done = %v, want %v", f.cards.calls, want)
	}
	if len(f.exec.jobs) != 1 || f.exec.jobs[0].Card != "a" {
		t.Errorf("jobs after returning to done = %v, want dispatch of a", f.exec.jobs)
	}

	// A fresh Loop after restart has an empty parked map, so it checks and dispatches at once.
	rf := boardFixture(t, withLand, "p1")
	rw := &fakeLandWait{}
	rf.loop.SetLandWait(rw)
	rf.cards.flow["p1"] = []cards.FlowCard{landFC("a", 0)}
	rf.loop.pass(ctx)
	if !reflect.DeepEqual(rw.calls, []string{"a"}) {
		t.Errorf("restart LandConfigWait calls = %v, want a", rw.calls)
	}
	if want := []string{"dispatch a"}; !reflect.DeepEqual(rf.cards.calls, want) {
		t.Errorf("restart calls = %v, want %v", rf.cards.calls, want)
	}
	if len(rf.exec.jobs) != 1 || rf.exec.jobs[0].Card != "a" {
		t.Errorf("restart jobs = %v, want dispatch of a", rf.exec.jobs)
	}
}

func TestCoordinatorLandWaitErrorFailsPass(t *testing.T) {
	ctx := context.Background()
	f := boardFixture(t, withLand, "p1")
	w := &fakeLandWait{errs: map[string]error{"a": errors.New("config check failed")}}
	f.loop.SetLandWait(w)
	f.cards.flow["p1"] = []cards.FlowCard{landFC("a", 0)}

	f.loop.pass(ctx)
	if len(f.cards.calls) != 0 {
		t.Errorf("calls = %v, want none", f.cards.calls)
	}
	if len(f.exec.jobs) != 0 {
		t.Errorf("jobs = %v, want none", f.exec.jobs)
	}
	if len(f.loop.parked) != 0 {
		t.Errorf("parked = %v, want none", f.loop.parked)
	}
	if !reflect.DeepEqual(w.calls, []string{"a"}) {
		t.Errorf("LandConfigWait calls = %v, want a", w.calls)
	}
	recs := f.records(t, "coordinator pass failed")
	if len(recs) != 1 || recs[0]["level"] != "WARN" || recs[0]["project"] != "acme/p1" || recs[0]["err"] != "config check failed" {
		t.Errorf("coordinator pass failed = %v", recs)
	}
}
