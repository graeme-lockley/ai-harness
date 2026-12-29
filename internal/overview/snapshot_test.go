package overview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

func fixedNow() time.Time { return time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC) }

func activityBoard() board.Board {
	return board.Board{ID: "b", Columns: []board.Column{
		{ID: "review", Action: &board.Action{Type: board.Human}},
		{ID: "work", Action: &board.Action{Type: board.Agent}},
		{ID: "ready", Action: &board.Action{Type: board.Agent}},
	}}
}

func TestSnapshot_ReadsSeqFirst(t *testing.T) {
	f := newFixture(t)
	seen := false
	svc := New(f.st, &checkOrderProjects{list: boardsWith(validLoaded(activityBoard())), check: func() {
		if !seen {
			t.Error("Boards read before seq")
		}
	}}, nil, nil, nil, nil)
	svc.now = fixedNow
	svc.seq = func(context.Context) (int64, error) {
		if seen {
			t.Error("seq called twice")
		}
		seen = true
		return 42, nil
	}
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 42 {
		t.Errorf("seq = %d, want 42", got.Seq)
	}
}

type checkOrderProjects struct {
	list  []project.ProjectBoards
	check func()
}

func (c *checkOrderProjects) Boards(context.Context) ([]project.ProjectBoards, error) {
	c.check()
	return c.list, nil
}

func TestSnapshot_ProjectsAndColumnsInOrder(t *testing.T) {
	f := newFixture(t)
	f.exec(`INSERT INTO projects (id, name, url, position, state, created_at) VALUES ('p2', 'zeta/one', 'https://github.com/zeta/one', 2, 'serving', '2026-01-01T00:00:00Z')`)
	f.card(cardOpt{id: "c1", board: "first", column: "plan", sub: "ready", title: "C1"})
	f.card(cardOpt{id: "c2", board: "second", column: "hold", sub: "ready", title: "C2"})
	first := board.Board{ID: "first", Columns: []board.Column{
		{ID: "plan", WIP: &board.WIP{Limit: 1}, Action: &board.Action{Type: board.Human}},
		{ID: "hold", WIP: &board.WIP{Unlimited: true}, Action: &board.Action{Type: board.Human}},
	}}
	second := board.Board{ID: "second", Columns: []board.Column{{ID: "hold", Action: &board.Action{Type: board.Human}}}}
	list := []project.ProjectBoards{
		{Project: project.Project{ID: "p1", Name: "acme/tools", URL: "u1"}, Boards: []board.Loaded{validLoaded(first), validLoaded(second)}},
		{Project: project.Project{ID: "p2", Name: "zeta/one", URL: "u2"}, Boards: nil},
	}
	svc := New(f.st, &stubProjects{list: list}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != 2 || got.Projects[0].Name != "acme/tools" || got.Projects[1].Name != "zeta/one" {
		t.Fatalf("projects = %+v", got.Projects)
	}
	p := got.Projects[0]
	if len(p.Boards) != 2 || p.Boards[0].ID != "first" || p.Boards[1].ID != "second" {
		t.Fatalf("boards = %+v", p.Boards)
	}
	if p.Boards[0].Columns[0].ID != "plan" || p.Boards[0].Columns[1].ID != "hold" {
		t.Errorf("columns = %+v", p.Boards[0].Columns)
	}
	if p.Boards[0].Columns[0].WIP == nil || *p.Boards[0].Columns[0].WIP != 1 || !p.Boards[0].Columns[0].Full {
		t.Errorf("plan column = %+v", p.Boards[0].Columns[0])
	}
	if p.Boards[0].Columns[1].WIP != nil || p.Boards[0].Columns[1].Full {
		t.Errorf("hold column = %+v", p.Boards[0].Columns[1])
	}
}

func TestSnapshot_ActivityStates(t *testing.T) {
	now := fixedNow()
	for _, tc := range []struct {
		name      string
		setup     func(f *fixture)
		freeze    map[boardstate.Key]bool
		want      string
		wantEmpty bool
	}{
		{"empty no activity is working", func(f *fixture) {}, nil, StateWorking, true},
		{"empty old activity is silent", func(f *fixture) {
			f.card(cardOpt{id: "hold", board: "b", column: "draft", title: "Draft"})
			f.event("hold", "content", now.Add(-2*time.Hour).Format(time.RFC3339), `{}`)
		}, nil, StateSilent, true},
		{"needs you human", func(f *fixture) {
			f.card(cardOpt{id: "human", board: "b", column: "review", sub: "doing", title: "H"})
		}, nil, StateNeedsYou, false},
		{"needs you failed", func(f *fixture) {
			f.card(cardOpt{id: "failed", board: "b", column: "work", sub: "doing", title: "F", failed: true})
		}, nil, StateNeedsYou, false},
		{"working recent", func(f *fixture) {
			f.card(cardOpt{id: "recent", board: "b", column: "ready", sub: "ready", title: "R"})
			f.event("recent", "content", now.Add(-5*time.Minute).Format(time.RFC3339), `{}`)
		}, nil, StateWorking, false},
		{"working 10-15m gap", func(f *fixture) {
			f.card(cardOpt{id: "gap", board: "b", column: "work", sub: "doing", title: "G"})
			f.event("gap", "content", now.Add(-12*time.Minute).Format(time.RFC3339), `{}`)
		}, nil, StateWorking, false},
		{"stalled doing", func(f *fixture) {
			f.card(cardOpt{id: "stall", board: "b", column: "work", sub: "doing", title: "S"})
			f.event("stall", "content", now.Add(-20*time.Minute).Format(time.RFC3339), `{}`)
		}, nil, StateStalled, false},
		{"silent no doing", func(f *fixture) {
			f.card(cardOpt{id: "wait", board: "b", column: "work", sub: "ready", title: "W"})
			f.event("wait", "content", now.Add(-2*time.Hour).Format(time.RFC3339), `{}`)
		}, nil, StateSilent, false},
		{"frozen wins", func(f *fixture) {
			f.card(cardOpt{id: "human", board: "b", column: "review", sub: "doing", title: "H"})
		}, map[boardstate.Key]bool{{ProjectID: "p1", Board: "b"}: true}, StateFrozen, false},
		{"missing freeze row is frozen", func(f *fixture) {
			f.card(cardOpt{id: "recent", board: "b", column: "ready", sub: "ready", title: "R"})
			f.event("recent", "content", now.Add(-5*time.Minute).Format(time.RFC3339), `{}`)
		}, map[boardstate.Key]bool{}, StateFrozen, false},
		{"explicitly unfrozen", func(f *fixture) {
			f.card(cardOpt{id: "recent", board: "b", column: "ready", sub: "ready", title: "R"})
			f.event("recent", "content", now.Add(-5*time.Minute).Format(time.RFC3339), `{}`)
		}, map[boardstate.Key]bool{{ProjectID: "p1", Board: "b"}: false}, StateWorking, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.setup(f)
			var freezes FreezeStates
			if tc.freeze != nil {
				freezes = &stubFreezes{states: tc.freeze}
			}
			svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, freezes, nil, nil, nil)
			svc.now = func() time.Time { return now }
			got, err := svc.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b := got.Projects[0].Boards[0]
			if b.Activity != tc.want {
				t.Errorf("activity = %q, want %q", b.Activity, tc.want)
			}
			if b.Empty != tc.wantEmpty {
				t.Errorf("empty = %v, want %v", b.Empty, tc.wantEmpty)
			}
			if tc.want == StateFrozen && !b.Frozen {
				t.Error("frozen flag must be true")
			}
			// Frozen board cards remain on the attention rail.
			if tc.name == "frozen wins" && len(got.Attention) != 1 {
				t.Errorf("frozen attention = %+v", got.Attention)
			}
		})
	}
}

func TestSnapshot_ColumnStates(t *testing.T) {
	f := newFixture(t)
	work := func(id string) board.Column {
		return board.Column{ID: id, Action: &board.Action{Type: board.Agent}}
	}
	b := board.Board{ID: "b", Columns: []board.Column{
		{ID: "review", Action: &board.Action{Type: board.Human}},
		work("blocked"), work("dep"), work("seat"), work("ok"), work("empty"), work("ready"), work("done"),
		{ID: "odd", Action: &board.Action{Type: "bogus"}},
	}}
	frozen := board.Board{ID: "frozen", Columns: []board.Column{work("blocked")}}
	f.card(cardOpt{id: "blocked", board: "b", column: "blocked", sub: "doing", title: "Blocked", failed: true})
	f.card(cardOpt{id: "human", board: "b", column: "review", sub: "doing", title: "Human", step: 0})
	f.card(cardOpt{id: "dep", board: "b", column: "dep", sub: "doing", title: "Dep", fields: `{"depends_on":["missing"]}`})
	f.card(cardOpt{id: "seat", board: "b", column: "seat", sub: "doing", title: "Seat"})
	f.card(cardOpt{id: "ok", board: "b", column: "ok", sub: "doing", title: "OK", runID: "run-ok"})
	f.card(cardOpt{id: "ready", board: "b", column: "ready", sub: "ready", title: "Ready"})
	f.card(cardOpt{id: "done", board: "b", column: "done", sub: "done", title: "Done"})
	f.card(cardOpt{id: "odd", board: "b", column: "odd", sub: "doing", title: "Odd"})
	f.card(cardOpt{id: "frozen-blocked", board: "frozen", column: "blocked", sub: "doing", title: "Frozen", failed: true})
	f.run("run-ok", "ok", "ok", "action", "action", "2026-03-10T11:00:00Z", "", "", "", "")
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(frozen))},
		&stubFreezes{states: map[boardstate.Key]bool{
			{ProjectID: "p1", Board: "b"}:      false,
			{ProjectID: "p1", Board: "frozen"}: true,
		}}, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"review":  ColumnStateHuman,
		"blocked": ColumnStateBlocked,
		"dep":     ColumnStateWaiting,
		"seat":    ColumnStateWaiting,
		"ok":      ColumnStateOK,
		"empty":   ColumnStateIdle,
		"ready":   ColumnStateIdle,
		"done":    ColumnStateIdle,
		"odd":     ColumnStateIdle,
	}
	cols := got.Projects[0].Boards[0].Columns
	if len(cols) != len(want) {
		t.Fatalf("columns = %+v", cols)
	}
	for _, col := range cols {
		if col.State != want[col.ID] {
			t.Errorf("%s state = %q, want %q", col.ID, col.State, want[col.ID])
		}
	}
	fb := got.Projects[0].Boards[1]
	if !fb.Frozen || len(fb.Columns) != 1 || fb.Columns[0].State != ColumnStateBlocked {
		t.Errorf("frozen board = %+v", fb)
	}
}

func TestSnapshot_EmptyAndFrozenBoards(t *testing.T) {
	f := newFixture(t)
	f.card(cardOpt{id: "a", board: "b", column: "review", sub: "doing", title: "A"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))},
		&stubFreezes{states: map[boardstate.Key]bool{{ProjectID: "p1", Board: "b"}: true}}, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b := got.Projects[0].Boards[0]
	if !b.Frozen || b.Empty || len(got.Attention) != 1 || got.Attention[0].Card != "a" {
		t.Errorf("board=%+v attention=%+v", b, got.Attention)
	}
}

func TestSnapshot_AttentionRailOrderedByAge(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	f.card(cardOpt{id: "newer", board: "b", column: "review", sub: "doing", title: "Newer"})
	f.card(cardOpt{id: "older", board: "b", column: "review", sub: "doing", title: "Older"})
	f.card(cardOpt{id: "failed", board: "b", column: "work", sub: "doing", title: "Failed", failed: true})
	f.event("newer", "content", now.Add(-10*time.Minute).Format(time.RFC3339), `{}`)
	f.event("older", "content", now.Add(-30*time.Minute).Format(time.RFC3339), `{}`)
	f.event("failed", "content", now.Add(-20*time.Minute).Format(time.RFC3339), `{}`)
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Attention) != 3 {
		t.Fatalf("attention = %+v", got.Attention)
	}
	if got.Attention[0].Card != "older" || got.Attention[1].Card != "failed" || got.Attention[2].Card != "newer" {
		t.Errorf("attention order = %+v", got.Attention)
	}
	if got.Attention[0].AgeSeconds != 1800 || got.Attention[1].Verb != VerbFailed {
		t.Errorf("attention = %+v", got.Attention)
	}
}

func TestSnapshot_HealthStrip(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	until := now.Add(2 * time.Minute)
	proj := project.ProjectBoards{
		Project: project.Project{
			ID: "p1", Name: "acme/tools", URL: "u", State: project.StateError, Error: "bad harness.yaml",
			Mirror: project.MirrorStatus{Error: "pull failed: timeout"},
		},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "bad"}, Errors: []string{"columns: missing"}},
		},
	}
	svc := New(f.st, &stubProjects{list: []project.ProjectBoards{proj}},
		&stubFreezes{states: map[boardstate.Key]bool{}},
		&stubAgents{a: api.HealthAgents{Held: 2, Slots: 3}},
		&stubBackoffs{m: map[string]time.Time{"p1": until, "missing": until}}, nil)
	svc.now = func() time.Time { return now }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Health) != 3 {
		t.Fatalf("health = %+v", got.Health)
	}
	wantKinds := []string{HealthInvalidConfig, HealthModelBackoff, HealthPullFailed}
	for i, k := range wantKinds {
		if got.Health[i].Kind != k {
			t.Errorf("health[%d].kind = %q, want %q (%+v)", i, got.Health[i].Kind, k, got.Health)
		}
	}
	if got.Health[0].Board != "bad" || got.Health[0].Message != "columns: missing" {
		t.Errorf("invalid board health = %+v", got.Health[0])
	}
	if got.Health[1].Until != until.Format(time.RFC3339) || !strings.Contains(got.Health[1].Message, "model gateway backoff") {
		t.Errorf("backoff health = %+v", got.Health[1])
	}
	if got.Health[2].Project != "acme/tools" || got.Health[2].Message != "pull failed: timeout" {
		t.Errorf("pull health = %+v", got.Health[2])
	}
}

func TestSnapshot_HealthStripStateErrorWithoutMirror(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	proj := project.ProjectBoards{
		Project: project.Project{
			ID: "p1", Name: "acme/tools", URL: "u", State: project.StateError, Error: "invalid harness.yaml: bad",
		},
		Boards: []board.Loaded{validLoaded(activityBoard())},
	}
	healthy := project.ProjectBoards{
		Project: project.Project{ID: "p2", Name: "acme/ok", URL: "u", State: project.StateServing},
		Boards:  []board.Loaded{},
	}
	svc := New(f.st, &stubProjects{list: []project.ProjectBoards{proj, healthy}}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Health) != 1 {
		t.Fatalf("health = %+v", got.Health)
	}
	if got.Health[0].Kind != HealthPullFailed || got.Health[0].Project != "acme/tools" || got.Health[0].Message != "invalid harness.yaml: bad" {
		t.Errorf("pull health = %+v", got.Health[0])
	}
}

func TestSnapshot_ModelBackoffHealth(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil,
		&stubAgents{}, &stubBackoffs{m: map[string]time.Time{"p1": now.Add(30 * time.Second), "p2": now.Add(-time.Second)}}, nil)
	svc.now = func() time.Time { return now }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Health) != 1 || got.Health[0].Kind != HealthModelBackoff || got.Health[0].Project != "acme/tools" {
		t.Errorf("health = %+v", got.Health)
	}
}

func TestSnapshot_SeatCapacity(t *testing.T) {
	f := newFixture(t)
	list := append(boardsWith(validLoaded(activityBoard())), project.ProjectBoards{Project: project.Project{ID: "p2", Name: "other/repo"}})
	svc := New(f.st, &stubProjects{list: list}, nil, &stubAgents{a: api.HealthAgents{Held: 2, Slots: 4}}, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Seats != (Seats{Used: 2, Agents: 4, Projects: 2}) {
		t.Errorf("seats = %+v", got.Seats)
	}
}

func TestSnapshot_NoFreezesOrBackoffs(t *testing.T) {
	f := newFixture(t)
	f.card(cardOpt{id: "c", board: "b", column: "ready", sub: "ready", title: "C"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b := got.Projects[0].Boards[0]
	if b.Frozen || len(got.Health) != 0 || got.Seats.Projects != 1 {
		t.Errorf("b=%+v health=%+v seats=%+v", b, got.Health, got.Seats)
	}
}

func TestSnapshot_ThroughputHeadline(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	f.card(cardOpt{id: "c", board: "b", column: "closed", title: "C"})
	at := func(s string) string { t, _ := time.Parse("2006-01-02 15:04", s); return t.UTC().Format(time.RFC3339) }
	f.event("c", "transition", at("2026-03-04 08:00"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-10 01:00"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-10 23:00"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-03 23:59"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-11 00:01"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-10 09:00"), `{"to":"plan"}`)
	f.event("c", "content", at("2026-03-10 09:00"), `{"to":"closed"}`)
	f.event("c", "transition", at("2026-03-10 09:00"), `not-json`)
	f.event("c", "transition", at("2026-03-10 09:00"), `{"to":5}`)
	f.event("c", "transition", "not-time", `{"to":"closed"}`)
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tp := got.Projects[0].Throughput
	if len(tp.Days) != 7 || tp.ClosedToday != 2 {
		t.Fatalf("throughput = %+v", tp)
	}
	if tp.Days[0] != (ThroughputDay{Date: "2026-03-04", Closed: 1}) || tp.Days[6] != (ThroughputDay{Date: "2026-03-10", Closed: 2}) {
		t.Errorf("days = %+v", tp.Days)
	}
}

func TestSnapshot_HoverPeekRunSummary(t *testing.T) {
	f := newFixture(t)
	now := fixedNow()
	f.card(cardOpt{id: "active", board: "b", column: "work", sub: "doing", title: "Active", runID: "r-active"})
	f.card(cardOpt{id: "done", board: "b", column: "work", sub: "doing", title: "Done"})
	f.card(cardOpt{id: "badstart", board: "b", column: "work", sub: "doing", title: "Bad"})
	f.card(cardOpt{id: "badend", board: "b", column: "work", sub: "doing", title: "BadEnd"})
	f.card(cardOpt{id: "unavailable", board: "b", column: "work", sub: "doing", title: "Unavailable"})
	iso := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	f.run("r-active", "active", "work", "action", "action", iso(-90*time.Second), "", "", "model-a", "log-a")
	f.run("r-old", "done", "work", "action", "action", iso(-200*time.Second), iso(-150*time.Second), "stuck", "old", "log-old")
	f.run("r-new", "done", "work", "action", "action", iso(-60*time.Second), iso(-15*time.Second), "ok", "model-b", "log-b")
	f.run("r-badstart", "badstart", "work", "action", "action", "bad", iso(0), "stuck", "", "")
	f.run("r-badend", "badend", "work", "action", "action", iso(-5*time.Second), "bad", "", "", "")
	f.run("r-unavail", "unavailable", "work", "action", "action", iso(-10*time.Second), iso(-5*time.Second), "unavailable", "m", "")
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }
	svc.tail = func(path string) string { return "tail(" + path + ")" }
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Card{}
	for _, c := range got.Projects[0].Boards[0].Cards {
		byID[c.ID] = c
	}
	a := byID["active"].LastRun
	if a == nil || a.Step != "action" || a.Status != "running" || a.ElapsedSeconds != 90 || a.Model != "model-a" || a.LogTail != "tail(log-a)" {
		t.Errorf("active run = %+v", a)
	}
	d := byID["done"].LastRun
	if d == nil || d.Status != "ok" || d.ElapsedSeconds != 45 || d.Model != "model-b" || d.LogTail != "tail(log-b)" {
		t.Errorf("done run = %+v", d)
	}
	bs := byID["badstart"].LastRun
	if bs == nil || bs.Status != "stuck" || bs.ElapsedSeconds != 0 || bs.LogTail != "" {
		t.Errorf("badstart run = %+v", bs)
	}
	be := byID["badend"].LastRun
	if be == nil || be.Status != "running" || be.ElapsedSeconds != 0 {
		t.Errorf("badend run = %+v", be)
	}
	un := byID["unavailable"].LastRun
	if un == nil || un.Status != "unavailable" || un.ElapsedSeconds != 5 {
		t.Errorf("unavailable run = %+v", un)
	}
}

func TestSnapshot_LogTailBestEffort(t *testing.T) {
	dir := t.TempDir()
	multi := filepath.Join(dir, "multi.log")
	if err := os.WriteFile(multi, []byte("first\n   \n  last line  \n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readTail(multi); got != "last line" {
		t.Errorf("multi tail = %q", got)
	}
	long := filepath.Join(dir, "long.log")
	if err := os.WriteFile(long, []byte(strings.Repeat("é", 250)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readTail(long); len([]rune(got)) != 200 {
		t.Errorf("long tail length = %d", len([]rune(got)))
	}
	empty := filepath.Join(dir, "empty.log")
	if err := os.WriteFile(empty, []byte("  \n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readTail(empty); got != "" {
		t.Errorf("empty tail = %q", got)
	}
	if got := readTail(filepath.Join(dir, "missing.log")); got != "" {
		t.Errorf("missing tail = %q", got)
	}
	// Reading a directory fails best-effort too.
	if got := readTail(dir); got != "" {
		t.Errorf("dir tail = %q", got)
	}
}

func TestSnapshot_NeverSerialisesBodySummaryOrLogPath(t *testing.T) {
	f := newFixture(t)
	f.card(cardOpt{id: "c", board: "b", column: "work", sub: "doing", title: "C"})
	f.exec(`UPDATE cards SET body = 'BODY_SECRET' WHERE id = 'c'`)
	f.exec(`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, outcome, summary, log, model)
		VALUES ('r', 'c', 'p1', 'work', 'action', 'action', 1, '2026-03-10T11:50:00Z', 'ok', 'SUMMARY_SECRET', '/no/such/LOG_PATH_SECRET', '')`)
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(activityBoard()))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"BODY_SECRET", "SUMMARY_SECRET", "LOG_PATH_SECRET"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("snapshot leaked %s: %s", secret, data)
		}
	}
}

func TestSnapshot_CardVerbs(t *testing.T) {
	f := newFixture(t)
	deliver := board.Column{ID: "deliver", Action: &board.Action{Type: board.Agent}, Gates: []board.Gate{{ID: "kids", Type: board.Card, Require: &board.Require{ChildrenClosed: true}}}}
	b := board.Board{ID: "b", Columns: []board.Column{
		{ID: "review", Action: &board.Action{Type: board.Human}},
		{ID: "plan", Action: &board.Action{Type: board.Agent}},
		{ID: "work", Action: &board.Action{Type: board.Agent}},
		deliver,
	}}
	other := board.Board{ID: "other", Columns: []board.Column{{ID: "old", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "failed", board: "b", column: "work", sub: "doing", title: "Failed", failed: true})
	f.card(cardOpt{id: "running", board: "b", column: "work", sub: "doing", title: "Running", runID: "run-1"})
	f.card(cardOpt{id: "await", board: "b", column: "review", sub: "doing", title: "Await", step: 0})
	f.card(cardOpt{id: "delivering", board: "b", column: "deliver", sub: "doing", title: "Delivering", step: 0})
	f.card(cardOpt{id: "child", board: "other", column: "old", sub: "doing", title: "Child", parent: "delivering"})
	f.card(cardOpt{id: "dep-target", board: "other", column: "old", sub: "doing", title: "Target"})
	f.card(cardOpt{id: "blocked", board: "b", column: "plan", sub: "doing", title: "Blocked", fields: `{"depends_on":["dep-target"]}`})
	f.card(cardOpt{id: "seat", board: "b", column: "plan", sub: "doing", title: "Seat"})
	f.run("run-1", "running", "work", "action", "action", "2026-03-10T11:00:00Z", "", "", "", "")
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(other))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"failed": VerbFailed, "running": VerbRunning, "await": VerbAwaitingHuman,
		"delivering": VerbDelivering, "blocked": VerbWaitingOnDependency, "seat": VerbWaitingForSeat,
	}
	for _, card := range got.Projects[0].Boards[0].Cards {
		if want[card.ID] == "" {
			continue
		}
		if card.Verb != want[card.ID] {
			t.Errorf("%s verb = %q, want %q", card.ID, card.Verb, want[card.ID])
		}
		delete(want, card.ID)
	}
	if len(want) != 0 {
		t.Errorf("missing cards %v", want)
	}
}

func TestSnapshot_WaitingOnRefs(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", Action: &board.Action{Type: board.Agent}}}}
	other := board.Board{ID: "other", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "dependent", board: "b", column: "plan", sub: "doing", title: "Dependent", fields: `{"depends_on":["target","closed-dep","raw-missing"]}`})
	f.card(cardOpt{id: "target", board: "other", column: "work", sub: "doing", title: "Target"})
	f.card(cardOpt{id: "closed-dep", board: "other", column: "closed", title: "Closed"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(other))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := got.Projects[0].Boards[0].Cards[0]
	want := []CardRef{
		{Project: "acme/tools", Board: "other", ID: "target", Title: "Target"},
		{Project: "acme/tools", ID: "raw-missing"},
	}
	if len(c.WaitingOn) != len(want) || c.WaitingOn[0] != want[0] || c.WaitingOn[1] != want[1] {
		t.Errorf("waiting_on = %+v, want %+v", c.WaitingOn, want)
	}
	if c.Verb != VerbWaitingOnDependency {
		t.Errorf("verb = %q", c.Verb)
	}
	if c.WaitingReason != `unknown dependency "raw-missing"` {
		t.Errorf("waiting_reason = %q", c.WaitingReason)
	}
}

func TestSnapshot_WaitingReason(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", Action: &board.Action{Type: board.Agent}}}}
	other := board.Board{ID: "other", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "healthy", board: "b", column: "plan", sub: "doing", title: "Healthy", fields: `{"depends_on":["done"]}`})
	f.card(cardOpt{id: "done", board: "other", column: "closed", title: "Done"})
	f.card(cardOpt{id: "failed-dep", board: "other", column: "work", sub: "doing", title: "Failed dep", failed: true})
	f.card(cardOpt{id: "waits-failed", board: "b", column: "plan", sub: "doing", title: "Waits failed", fields: `{"depends_on":["failed-dep"]}`})
	f.card(cardOpt{id: "a", board: "b", column: "plan", sub: "doing", title: "A", fields: `{"depends_on":["bbbb2222"]}`})
	f.card(cardOpt{id: "bbbb2222", board: "b", column: "plan", sub: "doing", title: "B", fields: `{"depends_on":["a"]}`})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(other))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Card{}
	for _, c := range got.Projects[0].Boards[0].Cards {
		byID[c.ID] = c
	}
	if byID["healthy"].WaitingReason != "" {
		t.Errorf("healthy waiting_reason = %q, want empty", byID["healthy"].WaitingReason)
	}
	if byID["waits-failed"].WaitingReason != "failed dependency failed-dep" {
		t.Errorf("failed waiting_reason = %q", byID["waits-failed"].WaitingReason)
	}
	want := "dependency cycle: a → bbbb2222 → a; waiting on bbbb2222"
	if byID["a"].WaitingReason != want {
		t.Errorf("cycle waiting_reason = %q, want %q", byID["a"].WaitingReason, want)
	}
}

func TestSnapshot_ChildrenAcrossBoards(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", Action: &board.Action{Type: board.Agent}}}}
	other := board.Board{ID: "other", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	third := board.Board{ID: "third", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "parent", board: "b", column: "plan", sub: "doing", title: "Parent"})
	f.card(cardOpt{id: "child1", board: "other", column: "work", sub: "ready", title: "C1", parent: "parent"})
	f.card(cardOpt{id: "child2", board: "third", column: "work", sub: "doing", title: "C2", parent: "parent"})
	f.card(cardOpt{id: "child3", board: "b", column: "draft", title: "Draft child", parent: "parent"})
	f.card(cardOpt{id: "child4", board: "b", column: "closed", title: "Closed child", parent: "parent"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(other), validLoaded(third))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	boardRow := got.Projects[0].Boards[0]
	if len(boardRow.Cards) != 1 || boardRow.Cards[0].ChildrenOpen != 3 {
		t.Fatalf("cards = %+v", boardRow.Cards)
	}
	if len(boardRow.Seams) != 1 || boardRow.Seams[0].Kind != SeamChildrenOpen || boardRow.Seams[0].Count != 3 || boardRow.Seams[0].Label != "children open 3" {
		t.Errorf("seams = %+v", boardRow.Seams)
	}
}

func TestSnapshot_CrossBoardSeams(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", Action: &board.Action{Type: board.Agent}}}}
	other := board.Board{ID: "other", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "dependent", board: "b", column: "plan", sub: "doing", title: "Dependent", fields: `{"depends_on":["target"]}`})
	f.card(cardOpt{id: "target", board: "other", column: "work", sub: "doing", title: "Target"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b), validLoaded(other))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seams := got.Projects[0].Boards[0].Seams
	if len(seams) != 1 {
		t.Fatalf("seams = %+v", seams)
	}
	s := seams[0]
	if s.Kind != SeamWaitingOnDependency || s.Card != "dependent" || s.TargetProject != "acme/tools" ||
		s.TargetBoard != "other" || s.TargetCard != "target" || s.Count != 0 || s.Label != "waiting on other #target" {
		t.Errorf("seam = %+v", s)
	}
}

func TestSnapshot_RemovedColumnCardsStillResolve(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "plan", Action: &board.Action{Type: board.Agent}}}}
	f.card(cardOpt{id: "parent", board: "b", column: "plan", sub: "doing", title: "Parent", fields: `{"depends_on":["gone-card"]}`})
	f.card(cardOpt{id: "gone-card", board: "b", column: "removed", sub: "doing", title: "Gone"})
	f.card(cardOpt{id: "gone-child", board: "b", column: "removed2", sub: "ready", title: "Gone child", parent: "gone-card"})
	f.card(cardOpt{id: "flow-child", board: "b", column: "plan", sub: "ready", title: "Flow child", parent: "parent"})
	f.card(cardOpt{id: "gone-parent", board: "b", column: "removed3", sub: "ready", title: "Gone parent"})
	f.card(cardOpt{id: "child-of-gone", board: "b", column: "removed4", sub: "ready", title: "Child of gone", parent: "gone-parent"})
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	row := got.Projects[0].Boards[0]
	if len(row.Cards) != 2 {
		t.Fatalf("cards = %+v", row.Cards)
	}
	var parent Card
	for _, c := range row.Cards {
		if c.ID == "parent" {
			parent = c
		}
	}
	if len(parent.WaitingOn) != 1 || parent.WaitingOn[0].ID != "gone-card" || parent.WaitingOn[0].Board != "b" {
		t.Errorf("waiting_on = %+v", parent.WaitingOn)
	}
	if parent.ChildrenOpen != 1 {
		t.Errorf("children_open = %d", parent.ChildrenOpen)
	}
	if len(row.Seams) != 2 || row.Seams[0].Kind != SeamWaitingOnDependency || row.Seams[1].Kind != SeamChildrenOpen || row.Seams[1].Label != "children open 1" {
		t.Errorf("seams = %+v", row.Seams)
	}
}

func TestSnapshot_InFlowCardHasExactlyOneVerb(t *testing.T) {
	f := newFixture(t)
	b := board.Board{ID: "b", Columns: []board.Column{{ID: "work", Action: &board.Action{Type: board.Agent}}}}
	allowed := map[string]bool{
		VerbRunning: true, VerbWaitingOnDependency: true, VerbWaitingForSeat: true,
		VerbAwaitingHuman: true, VerbFailed: true, VerbDelivering: true,
	}
	for _, c := range []cardOpt{
		{id: "a", board: "b", column: "work", sub: "ready", title: "A"},
		{id: "b", board: "b", column: "work", sub: "doing", title: "B", failed: true},
		{id: "c", board: "b", column: "work", sub: "done", title: "C"},
		{id: "d", board: "b", column: "work", sub: "published", title: "D"},
	} {
		f.card(c)
	}
	svc := New(f.st, &stubProjects{list: boardsWith(validLoaded(b))}, nil, nil, nil, nil)
	svc.now = fixedNow
	got, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Projects[0].Boards[0].Cards {
		if !allowed[c.Verb] {
			t.Errorf("card %s verb = %q", c.ID, c.Verb)
		}
	}
}

func TestSortHelpersAndTimeHelpers(t *testing.T) {
	items := []AttentionItem{
		{Project: "p", Board: "b", Card: "z", Since: "2026-03-10T10:00:00Z"},
		{Project: "p", Board: "b", Card: "a", Since: "2026-03-10T10:00:00Z"},
		{Project: "a", Board: "z", Card: "c", Since: "2026-03-10T10:00:00Z"},
		{Project: "a", Board: "b", Card: "c", Since: "2026-03-10T10:00:00Z"},
		{Project: "p", Board: "b", Card: "old", Since: "2026-03-10T09:00:00Z"},
		{Project: "p", Board: "b", Card: "bad", Since: "not-time"},
	}
	sortAttention(items)
	if items[0].Card != "bad" || items[1].Card != "old" || items[2].Card != "c" || items[2].Board != "b" || items[3].Board != "z" || items[4].Card != "a" || items[5].Card != "z" {
		t.Errorf("sorted attention = %+v", items)
	}
	health := []HealthItem{
		{Kind: "model_backoff", Project: "p", Board: "b", Message: "m2"},
		{Kind: "model_backoff", Project: "p", Board: "b", Message: "m1"},
		{Kind: "model_backoff", Project: "p", Board: "a", Message: "m3"},
		{Kind: "model_backoff", Project: "o", Board: "z", Message: "m4"},
		{Kind: "invalid_config", Project: "p", Message: "m5"},
	}
	sortHealth(health)
	if health[0].Kind != "invalid_config" || health[1].Project != "o" || health[2].Board != "a" || health[3].Message != "m1" || health[4].Message != "m2" {
		t.Errorf("sorted health = %+v", health)
	}
	if _, ok := parseTime(""); ok {
		t.Error("empty time must fail")
	}
	if _, ok := parseTime("nope"); ok {
		t.Error("bad time must fail")
	}
	if at, ok := parseTime("2026-03-10T10:00:00Z"); !ok || at.IsZero() {
		t.Error("valid time must parse")
	}
	if formatTime(time.Time{}) != "" {
		t.Error("zero time must format empty")
	}
	if clampSeconds(-time.Second) != 0 || clampSeconds(90*time.Second) != 90 {
		t.Error("clampSeconds wrong")
	}
	if ageSeconds(fixedNow(), time.Time{}) != 0 || ageSeconds(fixedNow(), fixedNow().Add(time.Hour)) != 0 || ageSeconds(fixedNow(), fixedNow().Add(-time.Minute)) != 60 {
		t.Error("ageSeconds wrong")
	}
	if freezeFlag(nil, false, boardstate.Key{}) || !freezeFlag(map[boardstate.Key]bool{}, true, boardstate.Key{}) || freezeFlag(map[boardstate.Key]bool{{}: false}, true, boardstate.Key{}) || !freezeFlag(map[boardstate.Key]bool{{}: true}, true, boardstate.Key{}) {
		t.Error("freezeFlag wrong")
	}
}

func TestBoardActivityAndCardSinceDefensive(t *testing.T) {
	now := fixedNow()
	d := &projectData{
		name: "p",
		cards: []storedCard{
			{ID: "c1", Board: "b", CreatedAt: "2026-03-10T08:00:00Z"},
			{ID: "c2", Board: "b", CreatedAt: "bad"},
		},
		byID: map[string]*storedCard{},
		events: []storedEvent{
			{CardID: "c1", Kind: "content", At: "2026-03-10T09:00:00Z"},
			{CardID: "c1", Kind: "content", At: "2026-03-10T10:00:00Z"},
			{CardID: "c1", Kind: "content", At: "bad"},
			{CardID: "missing", Kind: "content", At: "2026-03-10T11:00:00Z"},
		},
		runs: []storedRun{
			{ID: "r1", CardID: "c1", StartedAt: "2026-03-10T07:00:00Z", EndedAt: "2026-03-10T07:30:00Z"},
			{ID: "r2", CardID: "missing", StartedAt: "2026-03-10T11:30:00Z"},
			{ID: "r3", CardID: "c2", StartedAt: "bad", EndedAt: "bad"},
		},
	}
	for i := range d.cards {
		d.byID[d.cards[i].ID] = &d.cards[i]
	}
	since := cardSinceTimes(d)
	if !since["c1"].Equal(time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("c1 since = %v", since["c1"])
	}
	if !since["c2"].IsZero() {
		// c2 has a valid run end? no, so absent from map.
	}
	if _, ok := since["c2"]; ok {
		t.Errorf("c2 since should be absent: %v", since["c2"])
	}
	last, has := boardActivity(d)
	if !has["b"] || last["b"].Format(time.RFC3339) != "2026-03-10T10:00:00Z" {
		t.Errorf("board activity = %v %v", last, has)
	}
	if latest := latestRuns(d); latest["c1"].ID != "r1" {
		t.Errorf("latest = %+v", latest)
	}
	_ = now
}
