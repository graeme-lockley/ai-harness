package cards

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestGetCardCarriesParentAndChildren(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent := f.mustNew(t, NewRequest{Submit: true, Content: withTitle("---\ntitle: Parent title\n---\nbody\n")})
	childB := f.mustNew(t, NewRequest{Parent: parent.ID, Content: withTitle("---\ntitle: Child B\n---\nbody\n")})
	childA := f.mustNew(t, NewRequest{Parent: parent.ID, Content: withTitle("---\ntitle: Child A\n---\nbody\n")})
	// Children keep created_at, id order, not creation or id order.
	f.exec(t, `UPDATE cards SET created_at = '2026-01-01T00:00:00Z' WHERE id IN (?, ?)`, childA.ID, childB.ID)
	f.exec(t, `UPDATE cards SET created_at = '2026-01-02T00:00:00Z' WHERE id = ?`, childA.ID)

	gotParent, err := f.svc.Get(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotParent.Parent != nil {
		t.Errorf("parent card has a parent: %+v", gotParent.Parent)
	}
	wantChildren := []Family{
		{ID: childB.ID, Title: "Child B", Board: "build", Column: Draft},
		{ID: childA.ID, Title: "Child A", Board: "build", Column: Draft},
	}
	if gotParent.Children == nil || !reflect.DeepEqual(gotParent.Children, wantChildren) {
		t.Errorf("children = %+v, want %+v", gotParent.Children, wantChildren)
	}

	gotChild, err := f.svc.Get(ctx, childA.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantParent := &Family{ID: parent.ID, Title: "Parent title", Board: "build", Column: "intake", SubColumn: Ready}
	if !reflect.DeepEqual(gotChild.Parent, wantParent) {
		t.Errorf("parent = %+v, want %+v", gotChild.Parent, wantParent)
	}
	if gotChild.Children == nil || len(gotChild.Children) != 0 {
		t.Errorf("child children = %#v, want non-nil empty", gotChild.Children)
	}
	if gotChild.File == "" || !strings.Contains(gotChild.File, "\nparent: "+parent.ID+"\n") {
		t.Errorf("file = %q", gotChild.File)
	}
}

func TestPositionsCarriesFamilySummaries(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent := f.mustNew(t, NewRequest{Submit: true, Content: withTitle("---\ntitle: Parent\n---\nbody\n")})
	child := f.mustNew(t, NewRequest{Submit: true, Parent: parent.ID, Content: withTitle("---\ntitle: Child\n---\nbody\n")})
	pos, err := f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	refs := pos[Position{"intake", Ready}]
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	byID := map[string]Ref{}
	for _, r := range refs {
		byID[r.ID] = r
	}
	wantChild := Family{ID: child.ID, Title: "Child", Board: "build", Column: "intake", SubColumn: Ready}
	if got := byID[parent.ID]; got.Parent != nil || !reflect.DeepEqual(got.Children, []Family{wantChild}) {
		t.Errorf("parent ref = %+v", got)
	}
	wantParent := Family{ID: parent.ID, Title: "Parent", Board: "build", Column: "intake", SubColumn: Ready}
	if got := byID[child.ID]; !reflect.DeepEqual(got.Parent, &wantParent) || got.Children == nil || len(got.Children) != 0 {
		t.Errorf("child ref = %+v", got)
	}
}

func TestPositionsFamilyAcrossBoardsAndHolding(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent := f.mustNew(t, NewRequest{Submit: true, Content: withTitle("---\ntitle: Parent\n---\nbody\n")})
	f.exec(t, `INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
		fields, facts, body, column_id, sub_column, rank, revision, parent_id)
		VALUES ('bbbbbbbb-0000-4000-8000-000000000001', ?, 'ideas', 'story', 'Idea child', 'normal', 'human', '2026-01-01T00:00:00Z',
		'{}', '{}', '', 'closed', NULL, 0, 1, ?)`, projectID, parent.ID)
	f.exec(t, `INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
		fields, facts, body, column_id, sub_column, rank, revision, parent_id)
		VALUES ('bbbbbbbb-0000-4000-8000-000000000002', ?, 'build', 'story', 'Closed child', 'normal', 'human', '2026-01-02T00:00:00Z',
		'{}', '{}', '', 'closed', NULL, 0, 1, ?)`, projectID, parent.ID)

	pos, err := f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	refs := pos[Position{"intake", Ready}]
	if len(refs) != 1 {
		t.Fatalf("intake refs = %+v", refs)
	}
	wantChildren := []Family{
		{ID: "bbbbbbbb-0000-4000-8000-000000000001", Title: "Idea child", Board: "ideas", Column: Closed},
		{ID: "bbbbbbbb-0000-4000-8000-000000000002", Title: "Closed child", Board: "build", Column: Closed},
	}
	if !reflect.DeepEqual(refs[0].Children, wantChildren) {
		t.Errorf("children = %+v, want %+v", refs[0].Children, wantChildren)
	}
	closedRefs := pos[Position{Column: Closed}]
	if len(closedRefs) != 1 || closedRefs[0].ID != "bbbbbbbb-0000-4000-8000-000000000002" {
		t.Fatalf("closed refs = %+v", closedRefs)
	}
	wantParent := Family{ID: parent.ID, Title: "Parent", Board: "build", Column: "intake", SubColumn: Ready}
	if !reflect.DeepEqual(closedRefs[0].Parent, &wantParent) {
		t.Errorf("closed child parent = %+v, want %+v", closedRefs[0].Parent, wantParent)
	}
	got, err := f.svc.Get(ctx, "bbbbbbbb-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Parent, &wantParent) || got.Position != (Position{Column: Closed}) {
		t.Errorf("cross-board card = %+v", got)
	}
}

func TestFamilyReadFailureLeavesSummariesEmpty(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c := f.mustNew(t, NewRequest{Content: withTitle(defaultTitleContent)})
	if _, err := f.st.DB().Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB().Exec(`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, sub_column, rank, revision)
		VALUES (NULL, ?, 'other', 'story', '', 'normal', 'human', 't', '{}', '', 'draft', NULL, 0, 1)`, projectID); err != nil {
		t.Fatal(err)
	}

	// decorate ignores the read error, leaving summaries empty and still rendering the file.
	created := f.mustNew(t, NewRequest{Content: withTitle("---\ntitle: Fresh\n---\nbody\n")})
	if created.Parent != nil || created.Children == nil || len(created.Children) != 0 || created.File == "" {
		t.Errorf("decorate failure = %+v", created)
	}

	// Get and Positions propagate the read error.
	if _, err := f.svc.Get(ctx, c.ID); err == nil {
		t.Error("Get should propagate a family read error")
	}
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil {
		t.Error("Positions should propagate a family read error")
	}

	// A query failure is returned by loadFamily.
	f.st.Close()
	if _, err := loadFamily(ctx, f.st.DB(), projectID); err == nil {
		t.Error("loadFamily on a closed store should fail")
	}
}
