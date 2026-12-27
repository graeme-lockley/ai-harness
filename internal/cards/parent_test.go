package cards

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

const otherProjectID = "11111111-2222-4333-8444-555555555555"

func (f *fixture) otherProjectCard(t *testing.T, id string) {
	t.Helper()
	f.exec(t, `INSERT OR IGNORE INTO projects (id, name, url, position, state, created_at)
		VALUES (?, 'other/repo', 'https://github.com/other/repo', 1, 'serving', 't')`, otherProjectID)
	f.exec(t, `INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
		fields, facts, body, column_id, rank, revision)
		VALUES (?, ?, 'build', 'story', 'Other', 'normal', 'human', 't', '{}', '{}', '', 'draft', 0, 1)`, id, otherProjectID)
}

func (f *fixture) mustNew(t *testing.T, req NewRequest) Card {
	t.Helper()
	if req.Board == "" {
		req.Board = "build"
	}
	if req.Template == "" {
		req.Template = "story"
	}
	c, err := f.svc.New(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) parentID(t *testing.T, id string) sql.NullString {
	t.Helper()
	var p sql.NullString
	if err := f.st.DB().QueryRow(`SELECT parent_id FROM cards WHERE id = ?`, id).Scan(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fixture) cardCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.st.DB().QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNewCardWithParent(t *testing.T) {
	f := newFixture(t)
	parent := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	child := f.mustNew(t, NewRequest{Parent: parent.ID[:8], Content: withTitle("---\nparent: \"99999999-0000-4000-8000-000000000000\"\n---\nbody\n")})
	if child.ParentID != parent.ID {
		t.Errorf("ParentID = %q, want %q", child.ParentID, parent.ID)
	}
	if !strings.Contains(child.File, "\nparent: "+parent.ID+"\n") {
		t.Errorf("file does not show parent:\n%s", child.File)
	}
	if len(child.Notes) != 1 || !strings.Contains(child.Notes[0], "`parent` is set by the harness; kept \""+parent.ID+"\"") {
		t.Errorf("notes = %q", child.Notes)
	}
	if got := f.parentID(t, child.ID); !got.Valid || got.String != parent.ID {
		t.Errorf("stored parent_id = %+v, want %q", got, parent.ID)
	}
	recs := f.records(t, "card created")
	if len(recs) != 2 || recs[1]["parent"] != parent.ID || recs[1]["card"] != child.ID {
		t.Errorf("card created records = %v", recs)
	}

	plain := f.mustNew(t, NewRequest{Content: withTitle("---\nparent: " + parent.ID + "\n---\nbody\n")})
	if plain.ParentID != "" {
		t.Errorf("content supplied parent was stored: %q", plain.ParentID)
	}
	if len(plain.Notes) != 1 || !strings.Contains(plain.Notes[0], `kept ""`) {
		t.Errorf("plain notes = %q", plain.Notes)
	}
	if strings.Contains(plain.File, "\nparent:") {
		t.Errorf("plain file shows parent:\n%s", plain.File)
	}
	recs = f.records(t, "card created")
	if recs[len(recs)-1]["parent"] != "" {
		t.Errorf("plain log parent = %v, want empty", recs[len(recs)-1]["parent"])
	}
}

func TestNewCardRejectsInvalidParent(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fixture) (NewRequest, error)
	}{
		{"unknown", func(t *testing.T, f *fixture) (NewRequest, error) {
			return NewRequest{Parent: "deadbeef", Content: withTitle(defaultTitleContent)}, ErrParentNotFound
		}},
		{"bad syntax", func(t *testing.T, f *fixture) (NewRequest, error) {
			return NewRequest{Parent: "not-a-ref!", Content: withTitle(defaultTitleContent)}, ErrParentNotFound
		}},
		{"ambiguous", func(t *testing.T, f *fixture) (NewRequest, error) {
			f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			return NewRequest{Parent: "0000000", Content: withTitle(defaultTitleContent)}, ErrAmbiguousParent
		}},
		{"other project", func(t *testing.T, f *fixture) (NewRequest, error) {
			f.otherProjectCard(t, "22222222-0000-4000-8000-000000000001")
			return NewRequest{Parent: "22222222", Content: withTitle(defaultTitleContent)}, ErrParentProject
		}},
		{"self", func(t *testing.T, f *fixture) (NewRequest, error) {
			f.mustNew(t, NewRequest{Content: withTitle("---\nid: " + seedID + "\n---\nbody\n")})
			return NewRequest{Parent: seedID[:8], Content: withTitle("---\nid: " + seedID + "\n---\nbody\n")}, ErrParentSelf
		}},
		{"cycle", func(t *testing.T, f *fixture) (NewRequest, error) {
			a := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			b := f.mustNew(t, NewRequest{Parent: a.ID, Content: withTitle(defaultTitleContent)})
			return NewRequest{Parent: b.ID[:8], Content: withTitle("---\nid: " + a.ID + "\n---\nbody\n")}, ErrParentCycle
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			req, want := tc.setup(t, f)
			if req.Board == "" {
				req.Board = "build"
			}
			if req.Template == "" {
				req.Template = "story"
			}
			before := f.cardCount(t)
			seq, _ := f.st.Seq(ctx)
			events := len(f.events(t, seedID))
			if _, err := f.svc.New(ctx, req); !errors.Is(err, want) {
				t.Fatalf("New = %v, want %v", err, want)
			}
			if f.cardCount(t) != before {
				t.Errorf("card count changed from %d to %d", before, f.cardCount(t))
			}
			if after, _ := f.st.Seq(ctx); after != seq {
				t.Errorf("seq changed from %d to %d", seq, after)
			}
			if len(f.events(t, seedID)) != events {
				t.Error("refused New wrote events")
			}
		})
	}
}

func TestSetParentChangesAndClears(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	p1 := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	p2 := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	child := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	beforeEvents := f.events(t, child.ID)

	got, err := f.svc.SetParent(ctx, child.ID[:8], p1.ID[:8])
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != p1.ID || got.Revision != child.Revision || !strings.Contains(got.File, "\nparent: "+p1.ID+"\n") {
		t.Errorf("SetParent = %+v", got)
	}
	if got := f.parentID(t, child.ID); !got.Valid || got.String != p1.ID {
		t.Errorf("stored parent = %+v", got)
	}
	if after := f.events(t, child.ID); !equalStrings(after, beforeEvents) {
		t.Errorf("events changed: %v -> %v", beforeEvents, after)
	}
	if child.Position != (Position{Column: Draft}) {
		t.Errorf("position changed: %+v", got.Position)
	}

	got, err = f.svc.SetParent(ctx, child.ID, p2.ID)
	if err != nil || got.ParentID != p2.ID {
		t.Fatalf("reparent = %+v, %v", got, err)
	}
	got, err = f.svc.SetParent(ctx, child.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != "" || got.Revision != child.Revision || strings.Contains(got.File, "\nparent:") {
		t.Errorf("cleared = %+v", got)
	}
	if got := f.parentID(t, child.ID); got.Valid {
		t.Errorf("stored parent after clear = %+v, want NULL", got)
	}
	if after := f.events(t, child.ID); !equalStrings(after, beforeEvents) {
		t.Errorf("events changed after clear: %v", after)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSetParentRejectsInvalidParent(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		setup func(t *testing.T, f *fixture, child Card) (string, error)
	}{
		{"unknown", func(t *testing.T, f *fixture, child Card) (string, error) {
			return "deadbeef", ErrParentNotFound
		}},
		{"bad syntax", func(t *testing.T, f *fixture, child Card) (string, error) {
			return "not-a-ref!", ErrParentNotFound
		}},
		{"ambiguous", func(t *testing.T, f *fixture, child Card) (string, error) {
			f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			return "0000000", ErrAmbiguousParent
		}},
		{"other project", func(t *testing.T, f *fixture, child Card) (string, error) {
			f.otherProjectCard(t, "22222222-0000-4000-8000-000000000001")
			return "22222222", ErrParentProject
		}},
		{"self", func(t *testing.T, f *fixture, child Card) (string, error) {
			return child.ID[:8], ErrParentSelf
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			child := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
			parent, want := tc.setup(t, f, child)
			beforeEvents := f.events(t, child.ID)
			if _, err := f.svc.SetParent(ctx, child.ID, parent); !errors.Is(err, want) {
				t.Fatalf("SetParent = %v, want %v", err, want)
			}
			if got := f.parentID(t, child.ID); got.Valid {
				t.Errorf("parent changed on refusal: %+v", got)
			}
			if recs := f.records(t, "card parent set"); len(recs) != 0 {
				t.Errorf("refused SetParent logged: %v", recs)
			}
			if after := f.events(t, child.ID); !equalStrings(after, beforeEvents) {
				t.Errorf("events changed: %v", after)
			}
		})
	}
}

func TestSetParentDetectsIndirectCycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	b := f.mustNew(t, NewRequest{Parent: a.ID, Content: withTitle(defaultTitleContent)})
	c := f.mustNew(t, NewRequest{Parent: b.ID, Content: withTitle(defaultTitleContent)})
	if _, err := f.svc.SetParent(ctx, a.ID, c.ID); !errors.Is(err, ErrParentCycle) {
		t.Fatalf("SetParent(a, c) = %v, want ErrParentCycle", err)
	}
	if got := f.parentID(t, a.ID); got.Valid {
		t.Errorf("cycle stored: %+v", got)
	}

	// A pre-existing corrupt loop is stopped by the visited set rather than hanging.
	f.exec(t, `UPDATE cards SET parent_id = ? WHERE id = ?`, c.ID, a.ID)
	d := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	got, err := f.svc.SetParent(ctx, d.ID, a.ID)
	if err != nil || got.ParentID != a.ID {
		t.Fatalf("SetParent over corrupt loop = %+v, %v", got, err)
	}
}

func TestSetParentLogsAndDoesNotWake(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	wakes := 0
	f.svc.SetNotifier(func(string) { wakes++ })
	p := f.mustNew(t, NewRequest{Content: withTitle("---\ntitle: Secret parent title\n---\nsecret body\n")})
	child := f.mustNew(t, NewRequest{Content: withTitle("---\ntitle: Secret child title\n---\nchild secret\n")})
	beforeRev := child.Revision
	beforeEvents := f.events(t, child.ID)
	beforeSeq, _ := f.st.Seq(ctx)

	got, err := f.svc.SetParent(ctx, child.ID, p.ID)
	if err != nil || got.ParentID != p.ID || got.Revision != beforeRev {
		t.Fatalf("SetParent = %+v, %v", got, err)
	}
	recs := f.records(t, "card parent set")
	if len(recs) != 1 {
		t.Fatalf("card parent set records = %v", recs)
	}
	rec := recs[0]
	if rec["level"] != "INFO" || rec["card"] != child.ID || rec["project"] != "acme/tools" || rec["parent"] != p.ID {
		t.Errorf("record = %v", rec)
	}
	line := f.logs.String()
	for _, secret := range []string{"Secret parent title", "Secret child title", "secret body", "child secret"} {
		if strings.Contains(line, secret) {
			t.Errorf("log leaked %q:\n%s", secret, line)
		}
	}
	if wakes != 0 {
		t.Errorf("notifier called %d times, want 0", wakes)
	}
	if afterSeq, _ := f.st.Seq(ctx); afterSeq <= beforeSeq {
		t.Errorf("seq did not advance: %d -> %d", beforeSeq, afterSeq)
	}
	if after := f.events(t, child.ID); !equalStrings(after, beforeEvents) {
		t.Errorf("events changed: %v", after)
	}

	if _, err := f.svc.SetParent(ctx, child.ID, ""); err != nil {
		t.Fatal(err)
	}
	recs = f.records(t, "card parent set")
	if len(recs) != 2 || recs[1]["parent"] != "" || recs[1]["card"] != child.ID {
		t.Errorf("clear records = %v", recs)
	}
	if wakes != 0 {
		t.Errorf("notifier called after clear: %d", wakes)
	}
}

func TestEditDiscardsParentChangeWithNote(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	p1 := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	p2 := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	child := f.mustNew(t, NewRequest{Parent: p1.ID, Content: withTitle(defaultTitleContent)})

	got, err := f.svc.Edit(ctx, child.ID, EditRequest{Content: "---\nparent: " + p2.ID + "\nestimate: m\n---\nnew\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != p1.ID || got.Revision != child.Revision+1 {
		t.Errorf("Edit = %+v", got)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "`parent` is set by the harness; kept \""+p1.ID+"\"") {
		t.Errorf("notes = %q", got.Notes)
	}
	if stored := f.parentID(t, child.ID); !stored.Valid || stored.String != p1.ID {
		t.Errorf("stored parent = %+v", stored)
	}
	if !strings.Contains(got.File, "\nparent: "+p1.ID+"\n") {
		t.Errorf("file lost parent:\n%s", got.File)
	}

	got, err = f.svc.Edit(ctx, child.ID, EditRequest{Content: "---\nparent: \"\"\n---\nclear\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != p1.ID || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], `kept "`+p1.ID+`"`) {
		t.Errorf("clear attempt = %+v", got)
	}
	if stored := f.parentID(t, child.ID); !stored.Valid || stored.String != p1.ID {
		t.Errorf("stored parent after clear attempt = %+v", stored)
	}

	got, err = f.svc.Edit(ctx, child.ID, EditRequest{Content: "---\nparent: " + p1.ID + "\n---\nsame\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != p1.ID || len(got.Notes) != 0 {
		t.Errorf("same parent = %+v", got)
	}
}

func TestDeleteParentClearsChildren(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	child := f.mustNew(t, NewRequest{Parent: parent.ID, Content: withTitle(defaultTitleContent)})
	if err := f.svc.Delete(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.parentID(t, child.ID); got.Valid {
		t.Errorf("child parent = %+v, want NULL after parent delete", got)
	}
	got, err := f.svc.Get(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != "" || strings.Contains(got.File, "\nparent:") {
		t.Errorf("child after parent delete = %+v", got)
	}
}

func TestSetParentErrorPaths(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	child := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	parent := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})

	// resolveParent query failure.
	tx, err := f.st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE cards RENAME TO cards_moved`); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveParent(ctx, tx, parent.ID); err == nil {
		t.Error("resolveParent on missing table should fail")
	}
	if err := checkParentCycle(ctx, tx, child.ID, parent.ID); err == nil {
		t.Error("checkParentCycle on missing table should fail")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	// checkParentCycle stops when the parent row is gone.
	tx, err = f.st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkParentCycle(ctx, tx, child.ID, "ffffffff-0000-4000-8000-000000000000"); err != nil {
		t.Errorf("missing parent row should stop the walk: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.SetParent(ctx, "ffffffff", ""); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("SetParent unknown card = %v, want ErrCardNotFound", err)
	}

	// A write failure inside Mutate rolls back and logs nothing.
	f.exec(t, `CREATE TRIGGER parent_write_refused BEFORE UPDATE OF parent_id ON cards
		BEGIN SELECT RAISE(ABORT, 'update boom'); END`)
	if _, err := f.svc.SetParent(ctx, child.ID, parent.ID); err == nil || !strings.Contains(err.Error(), "update boom") {
		t.Errorf("SetParent update failure = %v", err)
	}
	if got := f.parentID(t, child.ID); got.Valid {
		t.Errorf("failed SetParent stored parent: %+v", got)
	}
	if recs := f.records(t, "card parent set"); len(recs) != 0 {
		t.Errorf("failed SetParent logged: %v", recs)
	}
}
