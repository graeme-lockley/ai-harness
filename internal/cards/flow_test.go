package cards

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// flowBoard has a human column with a human gate, then a column with no steps.
const flowBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: 2
    action: { type: human }
    gates:
      - { id: review, type: human }
  - id: check
    wip: 1
`

// useBoard serves yaml as the fixture's build board.
func (f *fixture) useBoard(t *testing.T, yaml string) {
	t.Helper()
	b, errs := board.ParseBoard("build", []byte(yaml))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Board.Board = b
}

// submitted creates a card at the entry column's ready.
func (f *fixture) submitted(t *testing.T) string {
	t.Helper()
	c, err := f.svc.New(context.Background(), NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil || c.Position.Column == Draft {
		t.Fatalf("submit: %+v %v", c.Position, err)
	}
	return c.ID
}

func (f *fixture) position(t *testing.T, id string) Card {
	t.Helper()
	c, err := f.svc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.st.DB().Exec(sql, args...); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestFlow_HumanColumnsToClosed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	var woken []string
	f.svc.SetNotifier(func(p string) { woken = append(woken, p) })

	id := f.submitted(t)
	must(t, f.svc.Start(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"intake", Doing}) || c.Awaiting != board.ActionStep {
		t.Fatalf("after start = %+v awaiting %q", c.Position, c.Awaiting)
	}
	if err := f.svc.Finish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "awaits action") {
		t.Errorf("finish before answers: %v", err)
	}
	c, err := f.svc.Answer(ctx, id[:8], AnswerRequest{Pass: true, Note: "looks specific", Facts: map[string]string{"pr": "42"}})
	if err != nil || c.Awaiting != "review" || c.Facts["pr"] != "42" || c.Step != 1 {
		t.Fatalf("first answer: %+v %v", c, err)
	}
	if c, err = f.svc.Answer(ctx, id, AnswerRequest{Pass: true, Note: "reviewed", Facts: map[string]string{"pr": "43"}}); err != nil || c.Awaiting != "" || c.Facts["pr"] != "43" {
		t.Fatalf("second answer: %+v %v", c, err)
	}
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) {
		t.Errorf("third answer: %v", err)
	}
	must(t, f.svc.Finish(ctx, id))
	must(t, f.svc.Publish(ctx, id))
	must(t, f.svc.Pull(ctx, id))
	if c := f.position(t, id); c.Position != (Position{"check", Ready}) || c.Step != 0 {
		t.Fatalf("after pull = %+v step %d", c.Position, c.Step)
	}
	must(t, f.svc.Start(ctx, id))
	if c := f.position(t, id); c.Awaiting != "" {
		t.Errorf("a column without steps awaits nothing: %q", c.Awaiting)
	}
	must(t, f.svc.Finish(ctx, id))
	must(t, f.svc.Publish(ctx, id))
	must(t, f.svc.Pull(ctx, id))
	if c := f.position(t, id); c.Position != (Position{Column: Closed}) || c.Awaiting != "" {
		t.Fatalf("after last pull = %+v", c.Position)
	}

	ev := f.events(t, id)
	if len(ev) != 14 || !strings.HasPrefix(ev[3], `answer@3 {"column":"intake","note":"looks specific","outcome":"pass","step":"action"}`) ||
		!strings.HasPrefix(ev[4], `facts@3 {"keys":["pr"],"source":"answer"}`) ||
		!strings.HasPrefix(ev[13], `transition@11 {"from":"check","from_sub_column":"published","sub_column":null,"to":"closed"}`) {
		t.Errorf("events = %v", ev)
	}
	moved := f.records(t, "card moved")
	if len(moved) != 8 || moved[0]["from"] != "intake/ready" || moved[0]["to"] != "intake/doing" || moved[7]["to"] != "closed" || moved[0]["level"] != "INFO" {
		t.Errorf("card moved = %v", moved)
	}
	answered := f.records(t, "card answered")
	if len(answered) != 2 || answered[1]["step"] != "review" || answered[1]["column"] != "intake" || answered[1]["card"] != id {
		t.Errorf("card answered = %v", answered)
	}
	if strings.Contains(f.logs.String(), "reviewed") {
		t.Error("answer notes must not be logged")
	}
	if !reflect.DeepEqual(woken, []string{projectID, projectID, projectID, projectID}) {
		t.Errorf("notified = %v (submit, two answers and closing)", woken)
	}
}

func TestStrand_ReleasesWorkspaceAndSlot(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	id := f.at(t, "build")
	must(t, f.svc.Start(ctx, id))
	if f.free(t) != 0 || f.freeSlots(t) != 0 {
		t.Fatalf("start did not hold capacity: free %d slots %d", f.free(t), f.freeSlots(t))
	}
	var woken []string
	var wakeAll int
	f.svc.SetNotifier(func(p string) { woken = append(woken, p) })
	f.svc.SetSlotNotifier(func() { wakeAll++ })
	f.useBoard(t, "id: build\nversion: 1\nentry: intake\ncolumns:\n  - id: intake\n    wip: unlimited\n    action: { type: human }\n")
	f.exec(t, `UPDATE cards SET failed = 1, attempts = 2, step = 1 WHERE id = ?`, id)

	must(t, f.svc.Strand(ctx, id))
	c := f.position(t, id)
	if c.Position != (Position{Column: Stranded}) || c.Failed || c.Attempts != 0 || c.Step != 0 || c.Slot != nil {
		t.Errorf("stranded card = %+v", c)
	}
	if f.free(t) != 1 || f.freeSlots(t) != 1 {
		t.Errorf("stranding did not return capacity: free %d slots %d", f.free(t), f.freeSlots(t))
	}
	recs := f.records(t, "card stranded")
	if len(recs) != 1 || recs[0]["card"] != id || recs[0]["project"] != "acme/tools" || recs[0]["board"] != "build" ||
		recs[0]["column"] != "build" || recs[0]["sub_column"] != "doing" || recs[0]["level"] != "INFO" {
		t.Errorf("card stranded = %v", recs)
	}
	if r := f.records(t, "workspace released"); len(r) != 1 || r[0]["card"] != id {
		t.Errorf("workspace released = %v", r)
	}
	if r := f.records(t, "slot released"); len(r) != 1 || r[0]["card"] != id {
		t.Errorf("slot released = %v", r)
	}
	if ev := f.events(t, id); !strings.Contains(ev[len(ev)-1], `"from":"build"`) ||
		!strings.Contains(ev[len(ev)-1], `"from_sub_column":"doing"`) || !strings.Contains(ev[len(ev)-1], `"to":"stranded"`) ||
		!strings.Contains(ev[len(ev)-1], `"sub_column":null`) {
		t.Errorf("events = %v", ev)
	}
	if !reflect.DeepEqual(woken, []string{projectID}) || wakeAll != 1 {
		t.Errorf("notified %v wakeAll %d", woken, wakeAll)
	}
}

func TestStrand_Refusals(t *testing.T) {
	ctx := context.Background()
	f := agentFixture(t, 1)
	if err := f.svc.Strand(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	id := f.submitted(t)
	if err := f.svc.Strand(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "still a column") {
		t.Errorf("column still on the board: %v", err)
	}
	draft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	must(t, err)
	if err := f.svc.Strand(ctx, draft.ID); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "holding column") {
		t.Errorf("already in a holding column: %v", err)
	}

	running := f.at(t, "build")
	must(t, f.svc.Start(ctx, running))
	f.dispatch(t, running)
	f.useBoard(t, "id: build\nversion: 1\nentry: intake\ncolumns:\n  - id: intake\n    wip: unlimited\n    action: { type: human }\n")
	if err := f.svc.Strand(ctx, running); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "running") {
		t.Errorf("run in flight: %v", err)
	}

	f.defs.d.Board.Errors = []string{"broken"}
	if err := f.svc.Strand(ctx, running); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("invalid board: %v", err)
	}
	f.defs.d.Board.Errors = nil
	f.defs.err = errors.New("gone")
	if err := f.svc.Strand(ctx, running); !errors.Is(err, project.ErrUnknownBoard) {
		t.Errorf("board lookup failed: %v", err)
	}
	f.defs.err = nil

	f.exec(t, `UPDATE cards SET column_id = 'gone' WHERE id = ?`, id)
	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if err := f.svc.Strand(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("lost the race: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Strand(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update`)

	f.exec(t, `INSERT INTO workspaces (project_id, name, dir, card_id) VALUES (?, 'ws0', '/ws/ws0', ?)`, projectID, id)
	f.exec(t, `CREATE TRIGGER no_release BEFORE UPDATE ON workspaces BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Strand(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("workspace release failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_release`)
	if c := f.position(t, id); c.Position != (Position{"gone", Ready}) || f.free(t) != 0 {
		t.Errorf("refused strand changed the card: %+v free %d", c.Position, f.free(t))
	}
	f.exec(t, `CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Strand(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_events`)
}

func TestMove_IntoReady(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	var woken []string
	f.svc.SetNotifier(func(p string) { woken = append(woken, p) })
	first := f.submitted(t)
	id := f.submitted(t)
	f.useBoard(t, "id: build\nversion: 1\nentry: check\ncolumns:\n  - id: check\n    wip: 1\n")
	must(t, f.svc.Strand(ctx, id))
	f.useBoard(t, flowBoard)
	woken = nil

	got, err := f.svc.Move(ctx, id, "intake")
	must(t, err)
	if got.Position != (Position{"intake", Ready}) || got.Step != 0 || got.Attempts != 0 || got.Failed || got.Rank <= f.position(t, first).Rank {
		t.Errorf("moved card = %+v first rank %d", got, f.position(t, first).Rank)
	}
	if got.File == "" {
		t.Error("moved card was not decorated")
	}
	if r := f.records(t, "card moved"); len(r) != 1 || r[0]["card"] != id || r[0]["from"] != Stranded ||
		r[0]["to"] != "intake/ready" || r[0]["level"] != "INFO" {
		t.Errorf("card moved = %v", r)
	}
	if ev := f.events(t, id); !strings.Contains(ev[len(ev)-1], `"from":"stranded"`) ||
		!strings.Contains(ev[len(ev)-1], `"to":"intake"`) || !strings.Contains(ev[len(ev)-1], `"sub_column":"ready"`) {
		t.Errorf("events = %v", ev)
	}
	if !reflect.DeepEqual(woken, []string{projectID}) {
		t.Errorf("notified %v", woken)
	}
}

func TestMove_Refusals(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	if _, err := f.svc.Move(ctx, "abc", "intake"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	a := f.submitted(t)
	if _, err := f.svc.Move(ctx, a, "intake"); !errors.Is(err, ErrNotStranded) || !strings.Contains(err.Error(), "intake/ready") {
		t.Errorf("not stranded: %v", err)
	}
	b := f.submitted(t)
	f.exec(t, `UPDATE cards SET column_id = 'stranded', sub_column = NULL WHERE id = ?`, b)
	if _, err := f.svc.Move(ctx, b, "nope"); !errors.Is(err, ErrUnknownColumn) || !strings.Contains(err.Error(), "nope") ||
		!strings.Contains(err.Error(), `board "build"`) {
		t.Errorf("unknown column: %v", err)
	}
	f.defs.d.Board.Errors = []string{"broken"}
	if _, err := f.svc.Move(ctx, b, "intake"); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("invalid board: %v", err)
	}
	f.defs.d.Board.Errors = nil
	f.defs.err = errors.New("gone")
	if _, err := f.svc.Move(ctx, b, "intake"); !errors.Is(err, project.ErrUnknownBoard) {
		t.Errorf("board lookup failed: %v", err)
	}
	f.defs.err = nil
	f.submitted(t) // now intake holds two cards of its wip 2
	if _, err := f.svc.Move(ctx, b, "intake"); !errors.Is(err, ErrColumnFull) || !strings.Contains(err.Error(), "intake") {
		t.Errorf("full column: %v", err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, a)

	old := countColumn
	countColumn = func(context.Context, *sql.Tx, string, string, string) (int, error) {
		return 0, errors.New("count failed")
	}
	if _, err := f.svc.Move(ctx, b, "intake"); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("count failure: %v", err)
	}
	countColumn = old
	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := f.svc.Move(ctx, b, "intake"); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("lost race: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Move(ctx, b, "intake"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update; CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Move(ctx, b, "intake"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_events`)
	if c := f.position(t, b); c.Position.Column != Stranded {
		t.Errorf("a refused move changed the card: %+v", c.Position)
	}
}

func TestFlow_WIP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	a, b := f.submitted(t), f.submitted(t)

	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil || c.Position != (Position{Column: Draft}) || len(c.Notes) != 1 || !strings.HasPrefix(c.Notes[0], "column_full:") {
		t.Fatalf("new into a full entry = %+v %v", c, err)
	}
	if ev := f.events(t, c.ID); len(ev) != 1 {
		t.Errorf("a card left in draft records no transition: %v", ev)
	}
	if _, err := f.svc.Submit(ctx, c.ID); !errors.Is(err, ErrColumnFull) {
		t.Errorf("submit into a full entry: %v", err)
	}

	for _, id := range []string{a, b} {
		f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, id)
	}
	must(t, f.svc.Pull(ctx, a))
	if err := f.svc.Pull(ctx, b); !errors.Is(err, ErrColumnFull) {
		t.Errorf("pull into a full column: %v", err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); err != nil {
		t.Errorf("entry has room after the pull: %v", err)
	}
}

func TestFlow_KeepPublishRefusedInALandColumn(t *testing.T) {
	ctx := context.Background()
	f, id := landing(t)
	if err := f.svc.Publish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "cannot publish by keeping") {
		t.Errorf("publish in a land column: %v", err)
	}
	if c := f.position(t, id); c.Position != (Position{"ship", Done}) {
		t.Errorf("card moved = %+v", c.Position)
	}
	if f.free(t) != 0 {
		t.Error("the card must keep its workspace")
	}
}

func TestFlow_WrongPositions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard+"  - id: implement\n    wip: 1\n    action: { type: human }\n    gates:\n      - { id: judge, type: llm }\n  - id: last\n    next:\n      - { column: intake, when: facts.rework }\n")

	if err := f.svc.Start(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	draft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	must(t, err)
	if err := f.svc.Start(ctx, draft.ID); !errors.Is(err, ErrWrongPosition) {
		t.Errorf("draft is not a column: %v", err)
	}
	id := f.submitted(t)
	if err := f.svc.Publish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "not done") {
		t.Errorf("publish from ready: %v", err)
	}

	f.exec(t, `UPDATE cards SET column_id = 'implement' WHERE id = ?`, id)
	if err := f.svc.Start(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "cannot be worked") {
		t.Errorf("start in an agent column: %v", err)
	}
	f.exec(t, `UPDATE cards SET sub_column = 'done' WHERE id = ?`, id)
	if err := f.svc.Publish(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "cannot publish by keeping") {
		t.Errorf("publish in an agent column: %v", err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'last', sub_column = 'published' WHERE id = ?`, id)
	if err := f.svc.Pull(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "no selected next") {
		t.Errorf("pull without a selected next: %v", err)
	}
	f.exec(t, `UPDATE cards SET sub_column = 'doing' WHERE id = ?`, id)
	if c := f.position(t, id); c.Awaiting != "" {
		t.Errorf("a column with no human steps awaits nothing: %q", c.Awaiting)
	}
	f.exec(t, `UPDATE cards SET column_id = 'gone' WHERE id = ?`, id)
	if c := f.position(t, id); c.Awaiting != "" {
		t.Errorf("an unknown column awaits nothing: %q", c.Awaiting)
	}

	f.defs.d.Board.Errors = []string{"broken"}
	if err := f.svc.Start(ctx, id); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("invalid board: %v", err)
	}
	f.defs.err = errors.New("gone")
	if err := f.svc.Start(ctx, id); !errors.Is(err, project.ErrUnknownBoard) {
		t.Errorf("board no longer served: %v", err)
	}
}

func TestFlow_WriteFailures(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	id := f.submitted(t)

	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if err := f.svc.Start(ctx, id); !errors.Is(err, ErrWrongPosition) || !strings.Contains(err.Error(), "moved") {
		t.Errorf("raced start: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Start(ctx, id); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
	f.exec(t, `DROP TRIGGER no_update`)

	failCount := func(context.Context, *sql.Tx, string, string, string) (int, error) {
		return 0, errors.New("count failed")
	}
	old := countColumn
	countColumn = failCount
	t.Cleanup(func() { countColumn = old })
	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, id)
	if err := f.svc.Pull(ctx, id); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("pull count failure: %v", err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)}); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("new count failure: %v", err)
	}
	draft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	must(t, err)
	if _, err := f.svc.Submit(ctx, draft.ID); err == nil || !strings.Contains(err.Error(), "count failed") {
		t.Errorf("submit count failure: %v", err)
	}
}

func TestAnswer_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	if _, err := f.svc.Answer(ctx, "abc", AnswerRequest{Pass: true}); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	id := f.submitted(t)
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) || !strings.Contains(err.Error(), "intake/ready") {
		t.Errorf("ready card: %v", err)
	}
	must(t, f.svc.Start(ctx, id))

	f.exec(t, `CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); !errors.Is(err, ErrNotAwaitingAnswer) {
		t.Errorf("raced answer: %v", err)
	}
	f.exec(t, `DROP TRIGGER race; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if _, err := f.svc.Answer(ctx, id, AnswerRequest{Pass: true}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
}

func TestReorder(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	var woken int
	f.svc.SetNotifier(func(string) { woken++ })
	var ids []string
	for range 3 {
		c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
		must(t, err)
		ids = append(ids, c.ID)
	}
	order := func() []string {
		pos, err := f.svc.Positions(ctx, projectID, "build")
		must(t, err)
		var ids []string
		for _, r := range pos[Position{Column: Draft}] {
			ids = append(ids, r.ID)
		}
		return ids
	}
	steps := []struct {
		id, dir string
		want    []string
		note    string
	}{
		{ids[2], Top, []string{ids[2], ids[0], ids[1]}, ""},
		{ids[2], Up, []string{ids[2], ids[0], ids[1]}, "already at the top of draft"},
		{ids[2], Top, []string{ids[2], ids[0], ids[1]}, "already at the top of draft"},
		{ids[0], Down, []string{ids[2], ids[1], ids[0]}, ""},
		{ids[0], Down, []string{ids[2], ids[1], ids[0]}, "already at the bottom of draft"},
		{ids[1], Up, []string{ids[1], ids[2], ids[0]}, ""},
	}
	for i, s := range steps {
		c, err := f.svc.Reorder(ctx, s.id, s.dir)
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if got := order(); !reflect.DeepEqual(got, s.want) {
			t.Errorf("step %d (%s): order = %v, want %v", i, s.dir, got, s.want)
		}
		if note := strings.Join(c.Notes, ""); note != s.note {
			t.Errorf("step %d: note = %q, want %q", i, note, s.note)
		}
	}
	if woken != 3 || len(f.records(t, "card reordered")) != 3 || len(f.events(t, ids[2])) != 2 {
		t.Errorf("woken %d, records %v", woken, f.records(t, "card reordered"))
	}
}

func TestReorder_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.svc.Reorder(ctx, "abc", "sideways"); err == nil || !strings.Contains(err.Error(), "unknown direction") {
		t.Errorf("direction: %v", err)
	}
	if _, err := f.svc.Reorder(ctx, "abc", Up); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	a, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	b, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})

	f.exec(t, `CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	for _, tc := range []struct{ id, dir string }{{a.ID, Down}, {b.ID, Top}} {
		if _, err := f.svc.Reorder(ctx, tc.id, tc.dir); err == nil || !strings.Contains(err.Error(), "nope") {
			t.Errorf("%s update failure: %v", tc.dir, err)
		}
	}
	f.exec(t, `DROP TRIGGER no_update`)

	f.exec(t, `UPDATE cards SET rank = 'x' WHERE id = ?`, b.ID)
	if _, err := f.svc.Reorder(ctx, a.ID, Down); err == nil {
		t.Error("a corrupt neighbour rank must fail")
	}
}

func TestFlowList(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	id := f.submitted(t)
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Flow(ctx, projectID, "build")
	if err != nil || !reflect.DeepEqual(got, []FlowCard{{ID: id, Priority: "normal", Position: Position{"intake", Ready}}}) {
		t.Fatalf("flow = %+v %v", got, err)
	}
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, id)
	if _, err := f.svc.Flow(ctx, projectID, "build"); err == nil || !strings.Contains(err.Error(), "fields") {
		t.Errorf("corrupt fields = %v", err)
	}
	f.exec(t, `UPDATE cards SET fields = '{}', step = 'x' WHERE id = ?`, id)
	if _, err := f.svc.Flow(ctx, projectID, "build"); err == nil {
		t.Error("a corrupt row must fail")
	}
	f.st.Close()
	if _, err := f.svc.Flow(ctx, projectID, "build"); err == nil {
		t.Error("a closed store must fail")
	}
}

func TestFlow_ReportsDependencyState(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	a := f.submitted(t)
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ndepends_on: [\"" + a[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Flow(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != a || got[1].ID != b.ID {
		t.Fatalf("flow = %+v", got)
	}
	if got[0].DepsOpen != 0 || got[0].DepsReason != "" {
		t.Errorf("dependency = %+v", got[0])
	}
	if got[1].DepsOpen != 1 || got[1].DepsReason != "waiting on "+a {
		t.Errorf("dependent = %+v", got[1])
	}
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, a)
	got, err = f.svc.Flow(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].DepsOpen != 1 || got[1].DepsReason != "failed dependency "+a {
		t.Errorf("failed dependent = %+v", got)
	}
	f.exec(t, `UPDATE cards SET failed = 0, column_id = 'closed', sub_column = NULL WHERE id = ?`, a)
	got, err = f.svc.Flow(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != b.ID || got[0].DepsOpen != 0 || got[0].DepsReason != "" {
		t.Fatalf("after close flow = %+v", got)
	}
}

func TestFlow_ResolvesAcrossHoldingColumns(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	closed, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, closed.ID)
	draft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	waitsOnClosed, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ndepends_on: [\"" + closed.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	waitsOnDraft, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ndepends_on: [\"" + draft.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Flow(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("flow = %+v", got)
	}
	if got[0].ID != waitsOnClosed.ID || got[0].DepsOpen != 0 || got[0].DepsReason != "" {
		t.Errorf("closed dependency = %+v", got[0])
	}
	if got[1].ID != waitsOnDraft.ID || got[1].DepsOpen != 1 || got[1].DepsReason != "waiting on "+draft.ID {
		t.Errorf("draft dependency = %+v", got[1])
	}
}

func TestFlow_ReportsOpenChildren(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	parent := f.submitted(t)
	childless := f.submitted(t)
	otherBoard := f.mustNew(t, NewRequest{Board: "build", Template: "story", Submit: true, Parent: parent, Content: withTitle(defaultTitleContent)})
	f.exec(t, `UPDATE cards SET board = 'ideas', column_id = 'refine', sub_column = 'doing' WHERE id = ?`, otherBoard.ID)
	holding := f.mustNew(t, NewRequest{Board: "build", Template: "story", Parent: parent, Content: withTitle(defaultTitleContent)})
	closed := f.mustNew(t, NewRequest{Board: "build", Template: "story", Submit: true, Parent: parent, Content: withTitle(defaultTitleContent)})
	f.exec(t, `UPDATE cards SET board = 'ideas', column_id = 'closed', sub_column = NULL WHERE id = ?`, closed.ID)

	flow := func() map[string]FlowCard {
		t.Helper()
		got, err := f.svc.Flow(ctx, projectID, "build")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]FlowCard{}
		for _, c := range got {
			out[c.ID] = c
		}
		return out
	}
	if got := flow(); got[parent].ChildrenOpen != 2 || got[childless].ChildrenOpen != 0 {
		t.Errorf("flow = %+v, want parent with 2 open children and childless with 0", got)
	}
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, otherBoard.ID)
	if got := flow(); got[parent].ChildrenOpen != 1 {
		t.Errorf("after closing a child = %+v, want 1 open child", got[parent])
	}
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, holding.ID)
	if got := flow(); got[parent].ChildrenOpen != 0 {
		t.Errorf("after closing every child = %+v, want 0 open children", got[parent])
	}
}

func TestFlow_ChildrenReadError(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	f.submitted(t)
	prev := openChildren
	openChildren = func(context.Context, *sql.DB, string, string) (map[string]int, error) {
		return nil, errors.New("children boom")
	}
	_, err := f.svc.Flow(ctx, projectID, "build")
	openChildren = prev
	if err == nil || !strings.Contains(err.Error(), "children boom") {
		t.Fatalf("flow = %v, want children boom", err)
	}

	for _, tc := range []struct {
		name, mode string
	}{
		{"query", "query"},
		{"scan", "scan"},
		{"rows", "rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := sql.Open(childrenErrorDriver, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			if _, err := countOpenChildren(ctx, db, projectID, "build"); err == nil {
				t.Errorf("countOpenChildren(%s) succeeded, want error", tc.mode)
			}
		})
	}
}

const childrenErrorDriver = "cards-children-error"

type fakeChildrenDriver struct{}

func (fakeChildrenDriver) Open(mode string) (driver.Conn, error) {
	return fakeChildrenConn{mode: mode}, nil
}

type fakeChildrenConn struct{ mode string }

func (fakeChildrenConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (fakeChildrenConn) Close() error                        { return nil }
func (fakeChildrenConn) Begin() (driver.Tx, error)           { return nil, errors.New("no begin") }

func (c fakeChildrenConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	if c.mode == "query" {
		return nil, errors.New("query boom")
	}
	return &fakeChildrenRows{mode: c.mode}, nil
}

type fakeChildrenRows struct {
	mode string
	done bool
}

func (*fakeChildrenRows) Columns() []string { return []string{"parent_id", "count"} }
func (*fakeChildrenRows) Close() error      { return nil }

func (r *fakeChildrenRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	if r.mode == "rows" {
		dest[0], dest[1] = "parent", int64(1)
		return errors.New("rows boom")
	}
	dest[0], dest[1] = nil, int64(1)
	return nil
}

func init() { sql.Register(childrenErrorDriver, fakeChildrenDriver{}) }

func TestPull_NotifiesOnClose(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.useBoard(t, flowBoard)
	id := f.submitted(t)
	var woken []string
	f.svc.SetNotifier(func(p string) { woken = append(woken, p) })
	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, id)
	must(t, f.svc.Pull(ctx, id))
	if len(woken) != 0 {
		t.Errorf("pull into an open column notified %v", woken)
	}
	f.exec(t, `UPDATE cards SET sub_column = 'published' WHERE id = ?`, id)
	must(t, f.svc.Pull(ctx, id))
	if !reflect.DeepEqual(woken, []string{projectID}) {
		t.Errorf("pull into closed notified %v", woken)
	}
}
