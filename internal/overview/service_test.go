package overview

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/depends"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

type stubFreezes struct {
	states map[boardstate.Key]bool
	err    error
}

func (s *stubFreezes) States(context.Context) (map[boardstate.Key]bool, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.states, nil
}

type stubAgents struct {
	a   api.HealthAgents
	err error
}

func (s *stubAgents) Agents(context.Context) (api.HealthAgents, error) {
	if s.err != nil {
		return api.HealthAgents{}, s.err
	}
	return s.a, nil
}

type stubBackoffs struct{ m map[string]time.Time }

func (s *stubBackoffs) ModelBackoffs() map[string]time.Time { return s.m }

type stubProjects struct {
	list []project.ProjectBoards
	err  error
}

func (s *stubProjects) Boards(context.Context) ([]project.ProjectBoards, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.list, nil
}

type fixture struct {
	t  *testing.T
	st *store.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{t: t, st: st}
	f.exec(`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('p1', 'acme/tools', 'https://github.com/acme/tools', 1, 'serving', '2026-01-01T00:00:00Z')`)
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.st.DB().Exec(q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

type cardOpt struct {
	id, project, board, column, sub, title, fields string
	step, rank, attempts                           int
	failed                                         bool
	runID, parent, created                         string
}

func (f *fixture) card(c cardOpt) {
	f.t.Helper()
	if c.project == "" {
		c.project = "p1"
	}
	if c.fields == "" {
		c.fields = "{}"
	}
	if c.created == "" {
		c.created = "2026-01-01T00:00:00Z"
	}
	var sub any
	if c.sub != "" {
		sub = c.sub
	}
	var run any
	if c.runID != "" {
		run = c.runID
	}
	var parent any
	if c.parent != "" {
		parent = c.parent
	}
	failed := 0
	if c.failed {
		failed = 1
	}
	f.exec(`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, facts, body, column_id, sub_column, rank, revision, step, attempts, failed, run_id, parent_id)
		VALUES (?, ?, ?, 't', ?, 'normal', 'u', ?, ?, '{}', '', ?, ?, ?, 1, ?, ?, ?, ?, ?)`,
		c.id, c.project, c.board, c.title, c.created, c.fields, c.column, sub, c.rank, c.step, c.attempts, failed, run, parent)
}

func (f *fixture) event(cardID, kind, at, detail string) {
	f.t.Helper()
	f.exec(`INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES (?, 0, ?, ?, ?)`, cardID, kind, at, detail)
}

func (f *fixture) run(id, cardID, column, step, kind, started, ended, outcome, model, log string) {
	f.t.Helper()
	var end any
	if ended != "" {
		end = ended
	}
	var out any
	if outcome != "" {
		out = outcome
	}
	f.exec(`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, summary, log, model)
		VALUES (?, ?, 'p1', ?, ?, ?, 1, ?, ?, ?, '', ?, ?)`,
		id, cardID, column, step, kind, started, end, out, log, model)
}

func buildBoard() board.Board {
	return board.Board{ID: "build", Columns: []board.Column{
		{ID: "review", Action: &board.Action{Type: board.Human}},
		{ID: "plan", WIP: &board.WIP{Limit: 1}, Action: &board.Action{Type: board.Agent}},
		{ID: "build", WIP: &board.WIP{Unlimited: true}, Action: &board.Action{Type: board.Agent}, Gates: []board.Gate{{ID: "kids", Type: board.Card, Require: &board.Require{ChildrenClosed: true}}}},
		{ID: "free", Action: &board.Action{Type: board.Human}},
	}}
}

func boardsWith(boards ...board.Loaded) []project.ProjectBoards {
	return []project.ProjectBoards{{Project: project.Project{ID: "p1", Name: "acme/tools", URL: "https://github.com/acme/tools"}, Boards: boards}}
}

func validLoaded(b board.Board) board.Loaded {
	return board.Loaded{Ref: board.BoardRef{ID: b.ID}, Board: b}
}

func TestSnapshot_CardsSeamsAndOrder(t *testing.T) {
	f := newFixture(t)
	ideas := board.Board{ID: "ideas", Columns: []board.Column{{ID: "shape", Action: &board.Action{Type: board.Human}}}}
	// Parent on build has an unresolved dep, a dep on another board, a short-id dep,
	// an open child in a removed column and a closed child.
	parent := "11111111-1111-1111-1111-111111111111"
	dep := "22222222-2222-2222-2222-222222222222"
	f.card(cardOpt{id: parent, board: "build", column: "build", sub: "doing", step: 1, rank: 2, attempts: 2, title: "Parent", fields: `{"kind":"gap","depends_on":["22222222","shortid","raw-dep"]}`, runID: "run-active"})
	f.card(cardOpt{id: dep, board: "ideas", column: "old", sub: "doing", title: "Dependency"})
	f.card(cardOpt{id: "shortid", board: "build", column: "plan", sub: "ready", title: "Short"})
	f.card(cardOpt{id: "child1", board: "build", column: "removed", sub: "doing", title: "Open child", parent: parent})
	f.card(cardOpt{id: "child2", board: "build", column: "closed", title: "Closed child", parent: parent})
	f.exec(`PRAGMA foreign_keys = OFF`)
	f.card(cardOpt{id: "orphan", board: "build", column: "build", sub: "ready", title: "Orphan child", parent: "missing-parent"})
	f.exec(`PRAGMA foreign_keys = ON`)
	f.card(cardOpt{id: "reviewer", board: "build", column: "review", sub: "doing", title: "Review", step: 0})
	f.card(cardOpt{id: "fallback", board: "build", column: "plan", sub: "ready", title: "Fallback", step: 5, failed: true, rank: 1})
	f.card(cardOpt{id: "removed", board: "build", column: "old", sub: "doing", title: "Removed col"})
	f.card(cardOpt{id: "closed", board: "build", column: "closed", title: "Done"})
	f.card(cardOpt{id: "nokind", board: "build", column: "free", sub: "published", title: "No kind", fields: `{"kind":null}`})
	f.card(cardOpt{id: "tie-a", board: "build", column: "free", sub: "published", title: "Tie A"})
	f.event(parent, "created", "2026-01-01T00:00:00Z", `{}`)
	f.run("run-active", parent, "build", "publish", "publish", "2026-01-01T01:00:00Z", "", "", "m", "log")
	f.run("run-other", "fallback", "plan", "action", "action", "2026-01-01T00:00:00Z", "", "", "", "")
	// Child with parent missing from byID is ignored; parent in other project not counted.
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(buildBoard()), validLoaded(ideas), board.Loaded{Ref: board.BoardRef{ID: "bad"}, Errors: []string{"bad"}})}, nil, nil, nil, nil)
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 0 || got.Thresholds != DefaultThresholds() {
		t.Errorf("header = %+v", got)
	}
	if len(got.Projects) != 1 || len(got.Projects[0].Boards) != 2 {
		t.Fatalf("projects = %+v", got.Projects)
	}
	b := got.Projects[0].Boards[0]
	if b.ID != "build" || b.Name != "build" || b.Project != "acme/tools" {
		t.Errorf("board = %+v", b)
	}
	if len(b.Columns) != 4 {
		t.Fatalf("columns = %+v", b.Columns)
	}
	if b.Columns[1].WIP == nil || *b.Columns[1].WIP != 1 || !b.Columns[1].Full {
		t.Errorf("limited column = %+v", b.Columns[1])
	}
	if b.Columns[2].WIP != nil || b.Columns[2].Full {
		t.Errorf("unlimited column = %+v", b.Columns[2])
	}
	if b.Columns[3].WIP != nil {
		t.Errorf("unset wip column = %+v", b.Columns[3])
	}
	if b.Columns[0].Doing != 1 || b.Columns[1].Ready != 2 {
		t.Errorf("counts = %+v", b.Columns)
	}
	if len(b.Cards) != 7 {
		t.Fatalf("cards = %d %+v", len(b.Cards), b.Cards)
	}
	byID := map[string]Card{}
	for _, c := range b.Cards {
		byID[c.ID] = c
	}
	p := byID[parent]
	if p.Verb != VerbRunning || p.Step != "publish" || p.Kind != "gap" || p.Attempts != 2 || len(p.WaitingOn) != 3 || p.ChildrenOpen != 1 {
		t.Errorf("parent = %+v", p)
	}
	if p.WaitingOn[0] != (CardRef{Project: "acme/tools", Board: "ideas", ID: dep, Title: "Dependency"}) ||
		p.WaitingOn[1] != (CardRef{Project: "acme/tools", Board: "build", ID: "shortid", Title: "Short"}) ||
		p.WaitingOn[2] != (CardRef{Project: "acme/tools", ID: "raw-dep"}) {
		t.Errorf("waiting = %+v", p.WaitingOn)
	}
	if _, ok := byID["reviewer"]; !ok {
		t.Errorf("reviewer card missing")
	}
	if r := byID["reviewer"]; r.Verb != VerbAwaitingHuman || r.Step != "action" {
		t.Errorf("reviewer = %+v", r)
	}
	if fb := byID["fallback"]; fb.Verb != VerbFailed || fb.Step != "5" || fb.Kind != "" {
		t.Errorf("fallback = %+v", fb)
	}
	// Seams are in card order: parent's three dependency seams then its children seam.
	if len(b.Seams) != 4 {
		t.Fatalf("seams = %+v", b.Seams)
	}
	if b.Seams[0].Label != "waiting on ideas #22222222" || b.Seams[0].TargetCard != dep ||
		b.Seams[1].Label != "waiting on build #shortid" ||
		b.Seams[2].Label != "waiting on raw-dep" || b.Seams[2].TargetCard != "raw-dep" {
		t.Errorf("dependency seams = %+v", b.Seams)
	}
	if b.Seams[3].Kind != SeamChildrenOpen || b.Seams[3].Count != 1 || b.Seams[3].Label != "children open 1" {
		t.Errorf("children seam = %+v", b.Seams[3])
	}
	// Removed-column cards are not in the wire cards.
	for _, id := range []string{"removed", "closed"} {
		if _, ok := byID[id]; ok {
			t.Errorf("%s should be excluded", id)
		}
	}
	// Ideas board exposes only its removed-column card excluded plus dep card also removed column -> no cards.
	if len(got.Projects[0].Boards[1].Cards) != 0 {
		t.Errorf("ideas cards = %+v", got.Projects[0].Boards[1].Cards)
	}
}

func TestSnapshot_FullWIPAndEmptyBoards(t *testing.T) {
	f := newFixture(t)
	f.card(cardOpt{id: "a", board: "b", column: "plan", sub: "ready", title: "A"})
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", WIP: &board.WIP{Limit: 1}, Action: &board.Action{Type: board.Human}}}}
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b))}, nil, nil, nil, nil)
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	col := got.Projects[0].Boards[0].Columns[0]
	if !col.Full || col.Ready != 1 {
		t.Errorf("col = %+v", col)
	}
	if len(got.Projects[0].Boards[0].Seams) != 0 {
		t.Errorf("seams = %+v", got.Projects[0].Boards[0].Seams)
	}
}

func TestSnapshot_QueryErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("seq error", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.st, &stubProjects{}, nil, nil, nil, nil)
		svc.seq = func(context.Context) (int64, error) { return 0, errors.New("seq down") }
		if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "seq down") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("boards error", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.st, &stubProjects{err: errors.New("boards down")}, nil, nil, nil, nil)
		if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "boards down") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("freezes error", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.st, &stubProjects{}, &stubFreezes{err: errors.New("freeze down")}, nil, nil, nil)
		if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "freeze down") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("agents error", func(t *testing.T) {
		f := newFixture(t)
		svc := New(f.st, &stubProjects{}, nil, &stubAgents{err: errors.New("agents down")}, nil, nil)
		if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "agents down") {
			t.Errorf("err = %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		q    *func(context.Context, *sql.DB, string) (*sql.Rows, error)
	}{
		{"cards query", &queryCards}, {"events query", &queryEvents}, {"runs query", &queryRuns},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			old := *tc.q
			*tc.q = func(context.Context, *sql.DB, string) (*sql.Rows, error) { return nil, errors.New("query boom") }
			t.Cleanup(func() { *tc.q = old })
			svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(buildBoard()))}, nil, nil, nil, nil)
			if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "query boom") {
				t.Errorf("err = %v", err)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		q     *func(context.Context, *sql.DB, string) (*sql.Rows, error)
		query string
	}{
		{"cards scan", &queryCards, `SELECT NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL`},
		{"events scan", &queryEvents, `SELECT NULL,NULL,NULL,NULL`},
		{"runs scan", &queryRuns, `SELECT NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			old := *tc.q
			*tc.q = func(ctx context.Context, db *sql.DB, _ string) (*sql.Rows, error) {
				return db.QueryContext(ctx, tc.query)
			}
			t.Cleanup(func() { *tc.q = old })
			svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(buildBoard()))}, nil, nil, nil, nil)
			if _, err := svc.Snapshot(ctx); err == nil {
				t.Error("want scan error")
			}
		})
	}
	t.Run("bad fields", func(t *testing.T) {
		f := newFixture(t)
		f.card(cardOpt{id: "bad", board: "b", column: "plan", sub: "ready", fields: "not-json"})
		svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(buildBoard()))}, nil, nil, nil, nil)
		if _, err := svc.Snapshot(ctx); err == nil || !strings.Contains(err.Error(), "fields") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestInFlowAndShortID(t *testing.T) {
	b := buildBoard()
	if _, ok := inFlow(b, storedCard{Column: "plan", SubColumn: ""}); ok {
		t.Error("empty sub column must not be in flow")
	}
	if _, ok := inFlow(b, storedCard{Column: "removed", SubColumn: "doing"}); ok {
		t.Error("unknown column must not be in flow")
	}
	if col, ok := inFlow(b, storedCard{Column: "plan", SubColumn: "ready"}); !ok || col.ID != "plan" {
		t.Errorf("inFlow = %v %v", col, ok)
	}
	if shortID("shortid") != "shortid" || shortID("1234567890") != "12345678" {
		t.Errorf("shortID = %q %q", shortID("shortid"), shortID("1234567890"))
	}
	if _, _, ok := verbFor(b, &projectData{deps: map[string]depends.State{}, children: map[string]int{}}, storedCard{Column: "removed", SubColumn: "doing"}); ok {
		t.Error("verbFor on a removed column must report not in flow")
	}
}

func TestCardRefs_BuildsResolvedAndRaw(t *testing.T) {
	refs := cardRefs(&projectData{name: "p", byID: map[string]*storedCard{"aaa": {ID: "aaa", Board: "b", Title: "T"}}, deps: map[string]depends.State{
		"x": {WaitingOn: []string{"aaa", "raw"}},
	}}, "x")
	if !reflect.DeepEqual(refs, []CardRef{{Project: "p", Board: "b", ID: "aaa", Title: "T"}, {Project: "p", ID: "raw"}}) {
		t.Errorf("refs = %+v", refs)
	}
}
