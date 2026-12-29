package cards

import (
	"strings"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/depends"
)

// planWait is a card's pre-start wait on dependencies publishing their plans.
type planWait struct {
	Open   int
	Reason string
}

// planWaitFor evaluates col's declared wait for a ready card against every card on its board.
// It returns zero outside ready, for a column without a wait, or when every dependency has
// published.
func planWaitFor(b board.Board, col board.Column, pos Position, all []depends.Card, self string, fields map[string]any) planWait {
	if pos.SubColumn != Ready || len(col.Wait) == 0 {
		return planWait{}
	}
	var open []string
	for _, field := range col.Wait {
		links, _ := depends.ResolveRefs(all, self, depends.ListRefs(fields, field))
		for _, link := range links {
			if planPublished(b, link, self, field) {
				continue
			}
			id := link.ID
			if id == "" {
				id = link.Ref
			}
			open = append(open, id)
		}
	}
	if len(open) == 0 {
		return planWait{}
	}
	return planWait{Open: len(open), Reason: "waiting on " + strings.Join(open, ", ") + " to publish"}
}

// planPublished reports whether a resolved dependency has published the field's plan on b.
func planPublished(b board.Board, link depends.Link, self, field string) bool {
	if link.ID == "" || link.ID == self {
		return false
	}
	if link.Column == board.Closed {
		return true
	}
	col, _, ok := b.Column(link.Column)
	if !ok {
		return false
	}
	if col.WaitsOnPublished(field) {
		return link.Sub == Published
	}
	return link.Sub != ""
}
