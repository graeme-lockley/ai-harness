package cards

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const waitBoard = `id: build
version: 1
entry: plan
columns:
  - id: plan
    wip: unlimited
    wait: { published: [depends_on] }
    action: { type: agent, prompt: prompts/plan.md }
    publish: { type: keep }
  - id: deps
    wip: unlimited
    action: { type: human }
  - id: other
    wip: unlimited
    action: { type: human }
`

func waitFixture(t *testing.T, agents int) *fixture {
	t.Helper()
	f := newFixture(t)
	f.useBoard(t, waitBoard)
	f.defs.d.Remote = "remote"
	f.svc.SetWorkspaces(Workspaces{Agents: agents, Dir: "/ws", RunLogs: "/runs"})
	return f
}

// waitCard creates a submitted card in plan/ready, optionally depending on refs.
func (f *fixture) waitCard(t *testing.T, refs ...string) Card {
	t.Helper()
	content := defaultTitleContent
	if len(refs) > 0 {
		quoted := make([]string, len(refs))
		for i, ref := range refs {
			quoted[i] = `"` + ref + `"`
		}
		content = "---\ntitle: Card\ndepends_on: [" + strings.Join(quoted, ", ") + "]\n---\n## Scope\n\n"
	}
	c, err := f.svc.New(context.Background(), NewRequest{Board: "build", Template: "story", Submit: true, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) setDepends(t *testing.T, id string, refs ...string) {
	t.Helper()
	quoted := make([]string, len(refs))
	for i, ref := range refs {
		quoted[i] = `"` + ref + `"`
	}
	content := "---\ntitle: Card\ndepends_on: [" + strings.Join(quoted, ", ") + "]\n---\n## Scope\n\n"
	if _, err := f.svc.Edit(context.Background(), id, EditRequest{Content: content}); err != nil {
		t.Fatal(err)
	}
}

func waitFlow(t *testing.T, f *fixture) map[string]FlowCard {
	t.Helper()
	got, err := f.svc.Flow(context.Background(), projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]FlowCard{}
	for _, c := range got {
		out[c.ID] = c
	}
	return out
}

func TestFlow_ReportsStartWait(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name       string
		setup      func(t *testing.T, f *fixture) (card string, wantOpen int, wantReason string)
		boardError bool
	}{
		{"wait column published sub-column", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, dep.ID)
			return card.ID, 0, ""
		}, false},
		{"wait column ready waits", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"wait column doing waits", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id = ?`, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"wait column done waits", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"left another flow column", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET column_id = 'deps', sub_column = 'ready' WHERE id = ?`, dep.ID)
			return card.ID, 0, ""
		}, false},
		{"closed is published", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, dep.ID)
			return card.ID, 0, ""
		}, false},
		{"draft is not published", func(t *testing.T, f *fixture) (string, int, string) {
			dep, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
			if err != nil {
				t.Fatal(err)
			}
			card := f.waitCard(t, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"stranded is not published", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET column_id = 'stranded', sub_column = NULL WHERE id = ?`, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"unknown column is not published", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET column_id = 'ghost', sub_column = 'ready' WHERE id = ?`, dep.ID)
			return card.ID, 1, "waiting on " + dep.ID + " to publish"
		}, false},
		{"unresolved ref waits", func(t *testing.T, f *fixture) (string, int, string) {
			card := f.waitCard(t, "ffffffff")
			return card.ID, 1, "waiting on ffffffff to publish"
		}, false},
		{"ambiguous ref waits", func(t *testing.T, f *fixture) (string, int, string) {
			f.waitCard(t)
			f.waitCard(t)
			card := f.waitCard(t, "0000000")
			return card.ID, 1, "waiting on 0000000 to publish"
		}, false},
		{"self ref waits", func(t *testing.T, f *fixture) (string, int, string) {
			card := f.waitCard(t)
			f.setDepends(t, card.ID, card.ID)
			return card.ID, 1, "waiting on " + card.ID + " to publish"
		}, false},
		{"no wait column is not held", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.exec(t, `UPDATE cards SET column_id = 'deps', sub_column = 'ready' WHERE id = ?`, card.ID)
			return card.ID, 0, ""
		}, false},
		{"multiple unpublished refs count each", func(t *testing.T, f *fixture) (string, int, string) {
			a, b := f.waitCard(t), f.waitCard(t)
			card := f.waitCard(t, a.ID, b.ID, a.ID)
			return card.ID, 3, "waiting on " + a.ID + ", " + b.ID + ", " + a.ID + " to publish"
		}, false},
		{"cycle keeps waiting", func(t *testing.T, f *fixture) (string, int, string) {
			a, b := f.waitCard(t), f.waitCard(t)
			f.setDepends(t, a.ID, b.ID)
			f.setDepends(t, b.ID, a.ID)
			return a.ID, 1, "waiting on " + b.ID + " to publish"
		}, false},
		{"board lookup failure reports no wait", func(t *testing.T, f *fixture) (string, int, string) {
			dep := f.waitCard(t)
			card := f.waitCard(t, dep.ID)
			f.defs.err = errors.New("gone")
			return card.ID, 0, ""
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := waitFixture(t, 1)
			card, wantOpen, wantReason := tc.setup(t, f)
			got, err := f.svc.Flow(ctx, projectID, "build")
			if tc.boardError {
				if err != nil {
					t.Fatalf("Flow = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			var found bool
			for _, c := range got {
				if c.ID != card {
					continue
				}
				found = true
				if c.WaitOpen != wantOpen || c.WaitReason != wantReason {
					t.Errorf("wait = %d %q, want %d %q", c.WaitOpen, c.WaitReason, wantOpen, wantReason)
				}
				if wantOpen > 0 && c.Position.SubColumn != Ready {
					t.Errorf("held card left ready: %+v", c.Position)
				}
			}
			if !found {
				t.Errorf("card %s missing from flow %+v", card, got)
			}
		})
	}
}

func TestStart_WaitsForPublishedPlan(t *testing.T) {
	ctx := context.Background()
	f := waitFixture(t, 1)
	dep := f.waitCard(t)
	card := f.waitCard(t, dep.ID)
	events := f.events(t, card.ID)
	beforeSlots := f.freeSlots(t)
	beforeWorkspaces := f.free(t)

	err := f.svc.Start(ctx, card.ID)
	if !errors.Is(err, ErrWaiting) || !strings.Contains(err.Error(), dep.ID) {
		t.Fatalf("Start before publication = %v", err)
	}
	c := f.position(t, card.ID)
	if c.Position != (Position{"plan", Ready}) || c.Step != 0 || c.Attempts != 0 || c.Failed || c.Slot != nil || c.Running != "" {
		t.Errorf("refused Start changed card: %+v", c)
	}
	if f.freeSlots(t) != beforeSlots || f.free(t) != beforeWorkspaces ||
		f.count(t, `SELECT COUNT(*) FROM workspaces`) != 0 || f.count(t, `SELECT COUNT(*) FROM runs`) != 0 {
		t.Errorf("refused Start took capacity: slots %d free %d workspaces %d runs %d",
			f.freeSlots(t), f.free(t), f.count(t, `SELECT COUNT(*) FROM workspaces`), f.count(t, `SELECT COUNT(*) FROM runs`))
	}
	if !reflect.DeepEqual(f.events(t, card.ID), events) {
		t.Errorf("refused Start wrote events: %v", f.events(t, card.ID))
	}
	for _, msg := range []string{"card moved", "slot taken", "workspace bound"} {
		if r := f.records(t, msg); len(r) != 0 {
			t.Errorf("refused Start logged %s: %v", msg, r)
		}
	}

	p := attachFreeze(f)
	p.set(true)
	if err := f.svc.Start(ctx, card.ID); !errors.Is(err, ErrWaiting) || errors.Is(err, ErrFrozen) {
		t.Errorf("frozen Start with unpublished dependency = %v, want waiting before frozen", err)
	}
	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, dep.ID)
	if err := f.svc.Start(ctx, card.ID); !errors.Is(err, ErrFrozen) {
		t.Errorf("frozen Start after publication = %v, want ErrFrozen", err)
	}
	p.set(false)
	must(t, f.svc.Start(ctx, card.ID))
	c = f.position(t, card.ID)
	if c.Position != (Position{"plan", Doing}) || c.Slot == nil || c.Step != 0 || c.Attempts != 0 {
		t.Errorf("Start after publication = %+v", c)
	}
	if f.freeSlots(t) != beforeSlots-1 || f.free(t) != beforeWorkspaces-1 {
		t.Errorf("Start after publication capacity: slots %d free %d", f.freeSlots(t), f.free(t))
	}
}

func TestStart_WaitReadFailure(t *testing.T) {
	ctx := context.Background()
	f := waitFixture(t, 1)
	dep := f.waitCard(t)
	card := f.waitCard(t, dep.ID)
	events := f.events(t, card.ID)
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, dep.ID)
	if err := f.svc.Start(ctx, card.ID); err == nil || errors.Is(err, ErrWaiting) || !strings.Contains(err.Error(), "fields") {
		t.Fatalf("Start with unreadable board fields = %v", err)
	}
	if f.freeSlots(t) != 1 || f.free(t) != 1 || f.count(t, `SELECT COUNT(*) FROM workspaces`) != 0 {
		t.Errorf("failed Start took capacity")
	}
	if !reflect.DeepEqual(f.events(t, card.ID), events) {
		t.Errorf("failed Start wrote events: %v", f.events(t, card.ID))
	}
}

func TestGet_WaitingToStart(t *testing.T) {
	ctx := context.Background()
	f := waitFixture(t, 1)
	dep := f.waitCard(t)
	card := f.waitCard(t, dep.ID)
	depCard := f.position(t, dep.ID)
	if depCard.WaitingToStart {
		t.Error("dependency with no depends_on is held")
	}
	held := f.position(t, card.ID)
	if !held.WaitingToStart {
		t.Errorf("held ready card WaitingToStart = false: %+v", held)
	}

	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, dep.ID)
	if c := f.position(t, card.ID); c.WaitingToStart {
		t.Error("card stayed held after dependency published")
	}

	f.exec(t, `UPDATE cards SET sub_column = 'ready' WHERE id = ?`, dep.ID)
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id = ?`, card.ID)
	if c := f.position(t, card.ID); c.WaitingToStart {
		t.Error("a doing card is not waiting to start")
	}
	f.exec(t, `UPDATE cards SET sub_column = 'ready', column_id = 'deps' WHERE id = ?`, card.ID)
	if c := f.position(t, card.ID); c.WaitingToStart {
		t.Error("a ready card in a column without wait is held")
	}

	f.exec(t, `UPDATE cards SET column_id = 'plan', sub_column = 'ready' WHERE id = ?`, card.ID)
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, dep.ID)
	if c := f.position(t, card.ID); c.WaitingToStart {
		t.Error("a board read failure reported a wait")
	}
	f.exec(t, `UPDATE cards SET fields = '{}' WHERE id = ?`, dep.ID)
	f.defs.err = errors.New("gone")
	if c, err := f.svc.Get(ctx, card.ID); err != nil || c.WaitingToStart {
		t.Errorf("unserved board wait = %+v %v", c, err)
	}
}

func TestPositions_WaitingToStart(t *testing.T) {
	ctx := context.Background()
	f := waitFixture(t, 1)
	dep := f.waitCard(t)
	card := f.waitCard(t, dep.ID)
	refs := func() map[string]Ref {
		t.Helper()
		pos, err := f.svc.Positions(ctx, projectID, "build")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Ref{}
		for _, r := range pos[Position{"plan", Ready}] {
			out[r.ID] = r
		}
		return out
	}
	got := refs()
	if !got[card.ID].WaitingToStart || got[dep.ID].WaitingToStart {
		t.Errorf("positions waits = card %+v dep %+v", got[card.ID], got[dep.ID])
	}
	f.exec(t, `UPDATE cards SET column_id = 'deps', sub_column = 'ready' WHERE id = ?`, dep.ID)
	if got := refs(); got[card.ID].WaitingToStart {
		t.Error("card stayed held after dependency left the wait column")
	}
	f.exec(t, `UPDATE cards SET column_id = 'plan', sub_column = 'done' WHERE id = ?`, dep.ID)
	if got := refs(); !got[card.ID].WaitingToStart {
		t.Error("card not held while dependency is in the wait column before published")
	}
	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, dep.ID)
	if got := refs(); got[card.ID].WaitingToStart {
		t.Error("card stayed held after dependency published")
	}
}
