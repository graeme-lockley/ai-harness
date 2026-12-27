package httpserver

import (
	"encoding/json"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
)

func TestToCardMapsParentAndChildren(t *testing.T) {
	in := cards.Card{
		Parent: &cards.Family{ID: "p1", Title: "Idea", Board: "ideation", Column: "refine", SubColumn: "ready"},
		Children: []cards.Family{
			{ID: "c1", Title: "Closed child", Board: "build", Column: cards.Closed},
			{ID: "c2", Title: "Doing child", Board: "build", Column: "build", SubColumn: "doing"},
		},
	}
	got := toCard(in)
	if got.Parent == nil || got.Parent.Id != "p1" || got.Parent.Board != "ideation" ||
		got.Parent.Column != "refine" || got.Parent.Position.Column != "refine" ||
		got.Parent.SubColumn == nil || *got.Parent.SubColumn != api.CardSummarySubColumnReady ||
		got.Parent.Position.SubColumn == nil || *got.Parent.Position.SubColumn != api.CardPositionSubColumnReady {
		t.Fatalf("parent = %+v", got.Parent)
	}
	if len(got.Children) != 2 {
		t.Fatalf("children = %+v", got.Children)
	}
	if got.Children[0].Id != "c1" || got.Children[0].Column != cards.Closed ||
		got.Children[0].SubColumn != nil || got.Children[0].Position.SubColumn != nil {
		t.Errorf("holding child = %+v", got.Children[0])
	}
	if got.Children[1].Id != "c2" || got.Children[1].Column != "build" ||
		got.Children[1].SubColumn == nil || *got.Children[1].SubColumn != api.CardSummarySubColumnDoing ||
		got.Children[1].Position.SubColumn == nil || *got.Children[1].Position.SubColumn != api.CardPositionSubColumnDoing {
		t.Errorf("doing child = %+v", got.Children[1])
	}

	empty, err := json.Marshal(toCard(cards.Card{}))
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(empty, &wire); err != nil {
		t.Fatal(err)
	}
	if p, ok := wire["parent"]; !ok || p != nil {
		t.Errorf("parent wire = %v (present %v), want null", p, ok)
	}
	if kids, ok := wire["children"].([]any); !ok || len(kids) != 0 {
		t.Errorf("children wire = %v, want []", wire["children"])
	}
}

func TestRefsMapParentAndChildren(t *testing.T) {
	got := refs([]cards.Ref{
		{
			ID:     "c1",
			Parent: &cards.Family{ID: "p1", Title: "Idea", Board: "ideation", Column: "refine", SubColumn: "ready"},
			Children: []cards.Family{
				{ID: "c2", Title: "Child", Board: "build", Column: "build", SubColumn: "doing"},
			},
		},
		{ID: "c3"},
	})
	if len(got) != 2 {
		t.Fatalf("refs = %+v", got)
	}
	if got[0].Parent == nil || got[0].Parent.Id != "p1" || got[0].Parent.Column != "refine" ||
		got[0].Parent.Position.Column != "refine" || got[0].Parent.SubColumn == nil ||
		*got[0].Parent.SubColumn != api.CardSummarySubColumnReady ||
		got[0].Parent.Position.SubColumn == nil || *got[0].Parent.Position.SubColumn != api.CardPositionSubColumnReady {
		t.Errorf("parent = %+v", got[0].Parent)
	}
	if len(got[0].Children) != 1 || got[0].Children[0].Id != "c2" ||
		got[0].Children[0].SubColumn == nil || *got[0].Children[0].SubColumn != api.CardSummarySubColumnDoing ||
		got[0].Children[0].Position.SubColumn == nil || *got[0].Children[0].Position.SubColumn != api.CardPositionSubColumnDoing {
		t.Errorf("children = %+v", got[0].Children)
	}
	if got[1].Parent != nil || got[1].Children == nil || len(got[1].Children) != 0 {
		t.Errorf("familyless ref = %+v", got[1])
	}
}

func TestToCardSummaryHoldingColumn(t *testing.T) {
	got := toCardSummary(cards.Family{ID: "c1", Title: "Closed", Board: "build", Column: cards.Closed})
	if got.SubColumn != nil || got.Position.SubColumn != nil || got.Column != cards.Closed {
		t.Errorf("summary = %+v", got)
	}
}
