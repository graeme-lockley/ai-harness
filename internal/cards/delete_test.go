package cards

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDeleteRemovesDraftAndItsEvents(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 1 {
		t.Fatalf("events before delete = %d", n)
	}
	if err := f.svc.Delete(ctx, c.ID[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, c.ID); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("Get after delete = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM card_events WHERE card_id = ?`, c.ID); n != 0 {
		t.Errorf("events after delete = %d", n)
	}
}

func TestDeleteAdvancesSeqAndNotifies(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var notified []string
	f.svc.SetNotifier(func(projectID string) { notified = append(notified, projectID) })
	if err := f.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	after, err := f.svc.Seq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Errorf("seq = %d, want > %d", after, before)
	}
	if len(notified) != 1 || notified[0] != projectID {
		t.Errorf("notified = %v", notified)
	}
}

func TestDeleteLogsCardDeleted(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ntitle: Secret draft\n---\nBody that must not be logged\n")})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	recs := f.records(t, "card deleted")
	if len(recs) != 1 || recs[0]["level"] != "INFO" || recs[0]["project"] != "acme/tools" ||
		recs[0]["board"] != "build" || recs[0]["card"] != c.ID || recs[0]["column"] != "draft" {
		t.Errorf("card deleted = %v", recs)
	}
	if len(recs) == 1 {
		for k := range recs[0] {
			switch k {
			case "time", "level", "msg", "project", "board", "card", "column":
			default:
				t.Errorf("unexpected field %q in %v", k, recs[0])
			}
		}
	}
	if strings.Contains(f.logs.String(), "Secret draft") || strings.Contains(f.logs.String(), "must not be logged") {
		t.Error("card content must not be logged")
	}
}

func TestDeleteRefusesCardInFlow(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, c.ID); !errors.Is(err, ErrNotDraft) {
		t.Fatalf("Delete in flow = %v, want ErrNotDraft", err)
	}
	if got, err := f.svc.Get(ctx, c.ID); err != nil || got.Position.Column != "intake" {
		t.Errorf("card after refused delete = %+v %v", got.Position, err)
	}
}

func TestDeleteRefusesWhenAnOpenCardDependsOnIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ndepends_on: [\"" + a.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	err = f.svc.Delete(ctx, a.ID)
	if !errors.Is(err, ErrDependedOn) || !strings.Contains(err.Error(), b.ID) {
		t.Fatalf("Delete with dependant = %v, want ErrDependedOn naming %s", err, b.ID)
	}
	if _, err := f.svc.Get(ctx, a.ID); err != nil {
		t.Errorf("card after refused delete = %v", err)
	}
}

func TestDeleteAllowsWhenOnlyClosedCardsDependOnIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\ndepends_on: [\"" + a.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	// Close the dependant directly: the fixture has no verb for a holding column.
	f.exec(t, `UPDATE cards SET column_id = 'closed', sub_column = NULL WHERE id = ?`, b.ID)
	if err := f.svc.Delete(ctx, a.ID); err != nil {
		t.Fatalf("Delete with only a closed dependant = %v", err)
	}
	if _, err := f.svc.Get(ctx, a.ID); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("card after delete = %v", err)
	}
}

func TestDeleteRefusesAmbiguousAndUnknownRef(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, "0000000"); !errors.Is(err, ErrAmbiguousCard) {
		t.Errorf("ambiguous = %v", err)
	}
	if err := f.svc.Delete(ctx, "ffff"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("unknown = %v", err)
	}
}

func TestDeleteRefusesWhenTheDraftHasRunHistory(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		VALUES ('r1', ?, ?, 'draft', 'step', 'action', 1, 't', '')`, c.ID, projectID)
	if err := f.svc.Delete(ctx, c.ID); !errors.Is(err, ErrNotDraft) || !strings.Contains(err.Error(), "has run history") {
		t.Fatalf("Delete with runs = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
}

func TestDeleteRefusesWhenTheDraftHasAWorkspace(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO workspaces (project_id, name, dir, card_id) VALUES (?, 'w1', '/tmp/w1', ?)`, projectID, c.ID)
	if err := f.svc.Delete(ctx, c.ID); !errors.Is(err, ErrNotDraft) || !strings.Contains(err.Error(), "has run history") {
		t.Fatalf("Delete with workspace = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
}

func TestDeleteRefusesWhenTheCardLeavesDraftUnderTheLock(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TRIGGER race BEFORE DELETE ON cards BEGIN SELECT RAISE(IGNORE); END`)
	if err := f.svc.Delete(ctx, c.ID); !errors.Is(err, ErrNotDraft) {
		t.Fatalf("raced delete = %v, want ErrNotDraft", err)
	}
}

func TestDeleteSurfacesDependantLookupFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	// A second row whose fields are not JSON cannot be resolved by the dependant scan.
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, a.ID)
	if err := f.svc.Delete(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "card "+a.ID+" fields") {
		t.Fatalf("Delete with unparsable board row = %v", err)
	}
}

func TestDeleteSurfacesCountFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DROP TABLE workspaces`)
	if err := f.svc.Delete(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "workspaces") {
		t.Fatalf("Delete with the count query failing = %v", err)
	}
}

func TestDeleteSurfacesEventDeleteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TRIGGER no_delete_events BEFORE DELETE ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`)
	if err := f.svc.Delete(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("Delete with the event delete failing = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM cards WHERE id = ?`, c.ID); n != 1 {
		t.Errorf("card row after refusal = %d", n)
	}
}
