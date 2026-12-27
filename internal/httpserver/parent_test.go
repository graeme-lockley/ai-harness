package httpserver_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

func TestHandleNewCardPassesParent(t *testing.T) {
	cs := &stubCards{card: sampleCard}
	rec := do(t, cardServer(cs), "POST", "/cards",
		`{"project":"acme/tools","board":"build","template":"story","content":"x","parent":"abc123"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if cs.req.Parent != "abc123" {
		t.Errorf("parent = %q, want abc123", cs.req.Parent)
	}
}

func TestHandleSetParentCard(t *testing.T) {
	cases := []struct {
		name, body, wantParent string
	}{
		{"set", `{"parent":"abc123"}`, "abc123"},
		{"null clears", `{"parent":null}`, ""},
		{"empty clears", `{"parent":""}`, ""},
	}
	for _, tc := range cases {
		cs := &stubCards{card: sampleCard}
		rec := do(t, cardServer(cs), "PUT", "/cards/74b3/parent", tc.body)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d: %s", tc.name, rec.Code, rec.Body.String())
			continue
		}
		want := "parent 74b3 " + tc.wantParent
		if len(cs.got) != 1 || cs.got[0] != want {
			t.Errorf("%s: calls = %q, want %q", tc.name, cs.got, want)
		}
	}
	for _, body := range []string{`{`, `{}`, `{"parent":5}`, `null`, `[]`} {
		rec := do(t, cardServer(&stubCards{}), "PUT", "/cards/74b3/parent", body)
		var e api.Error
		if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "invalid_request" {
			t.Errorf("%q: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, cardServer(nil), "PUT", "/cards/74b3/parent", `{"parent":""}`)
	var e api.Error
	if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "store_unavailable" {
		t.Errorf("store unavailable: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCardParentErrorCodes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{cards.ErrParentNotFound, http.StatusNotFound, "parent_not_found"},
		{cards.ErrAmbiguousParent, http.StatusConflict, "ambiguous_parent"},
		{cards.ErrParentProject, http.StatusConflict, "parent_other_project"},
		{cards.ErrParentSelf, http.StatusConflict, "parent_self"},
		{cards.ErrParentCycle, http.StatusConflict, "parent_cycle"},
		{cards.ErrCardNotFound, http.StatusNotFound, "card_not_found"},
		{cards.ErrAmbiguousCard, http.StatusConflict, "ambiguous_card"},
	}
	for _, tc := range cases {
		rec := do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", tc.err)}), "PUT", "/cards/a/parent", `{"parent":"p"}`)
		var e api.Error
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != tc.code {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body.String())
		}
	}
}

func TestBoardSnapshotShowsFamilyAcrossBoards(t *testing.T) {
	const (
		projectID = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
		parentID  = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		childID   = "11111111-2222-3333-4444-555555555555"
	)
	cs := &stubCards{positions: map[string]cards.Positions{
		"build": {
			{Column: cards.Closed}: {{
				ID:       childID,
				Parent:   &cards.Family{ID: parentID, Title: "Idea", Board: "ideas", Column: "refine", SubColumn: "ready"},
				Children: []cards.Family{},
			}},
		},
		"ideas": {
			{Column: cards.Draft}: {{
				ID: parentID,
				Children: []cards.Family{{
					ID: childID, Title: "Child", Board: "build", Column: cards.Closed,
				}},
			}},
		},
	}}
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: projectID, Name: "acme/tools"},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "build", Priority: 2}},
			{Ref: board.BoardRef{ID: "ideas", Priority: 1}},
		},
	}}}, cs, logging.Discard())
	rec := get(t, srv, "/boards")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	boards := snap.Projects[0].Boards
	if len(boards) != 2 || len(boards[0].Closed) != 1 || len(boards[1].Draft) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	child := boards[0].Closed[0]
	if child.Parent == nil || child.Parent.Id != parentID || child.Parent.Board != "ideas" ||
		child.Parent.Column != "refine" || child.Parent.SubColumn == nil ||
		*child.Parent.SubColumn != api.CardSummarySubColumnReady || child.Children == nil || len(child.Children) != 0 {
		t.Errorf("closed child ref = %+v", child)
	}
	parent := boards[1].Draft[0]
	if parent.Parent != nil || len(parent.Children) != 1 || parent.Children[0].Id != childID ||
		parent.Children[0].Board != "build" || parent.Children[0].Column != cards.Closed ||
		parent.Children[0].SubColumn != nil || parent.Children[0].Position.Column != cards.Closed {
		t.Errorf("parent ref = %+v", parent)
	}
}
